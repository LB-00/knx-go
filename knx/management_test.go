package knx

import (
	"fmt"
	"testing"
	"time"

	"github.com/LB-00/knx-go/knx/cemi"
	"github.com/LB-00/knx-go/knx/knxnet"
	"github.com/stretchr/testify/assert"
)

func TestP2PConnection_requestConn(t *testing.T) {
	// Socket was closed before a connect request could be sent.
	t.Run("SendFails - socket was closed", func(t *testing.T) {
		client, gateway := newDummySockets()
		defer gateway.Close()

		tunnel := newDummyTunnel(client)
		defer tunnel.Close()

		client.Close()

		conn := makeP2PConn(tunnel)
		defer close(conn.done)

		err := conn.requestConn()
		if err == nil {
			t.Fatal("Should not succeed when socket is closed")
		}
	})

	// Tunnel was closed before a connect request could be sent.
	t.Run("SendFails - tunnel was closed", func(t *testing.T) {
		client, gateway := newDummySockets()
		defer client.Close()
		defer gateway.Close()

		tunnel := newDummyTunnel(client)

		tunnel.Close()

		conn := makeP2PConn(tunnel)
		defer close(conn.done)

		err := conn.requestConn()
		if err == nil {
			t.Fatal("Should not succeed when tunnel is closed")
		}
	})

	// Response timeout.
	t.Run("Timeout", func(t *testing.T) {
		client, gateway := newDummySockets()
		defer client.Close()
		defer gateway.Close()

		// Create a tunnel with very short response timeout
		tunnel := newDummyTunnel(client)
		defer tunnel.Close()

		tunnel.config.ResponseTimeout = 1 * time.Millisecond

		conn := makeP2PConn(tunnel)
		defer close(conn.done)

		err := conn.requestConn()
		if err != errResponseTimeout {
			t.Fatalf("Expected error %v, got %v", errResponseTimeout, err)
		}
	})

	// Tunnels inbound channel is closed.
	t.Run("TunnelClosed", func(t *testing.T) {
		client, gateway := newDummySockets()
		defer gateway.Close()

		tunnel := newDummyTunnel(client)

		tunnel.config.ResponseTimeout = 100 * time.Millisecond

		close(tunnel.inbound)

		conn := makeP2PConn(tunnel)
		defer close(conn.done)

		err := conn.requestConn()
		if err == nil {
			t.Fatal("Should not succeed when the tunnels inbound channel is closed")
		}
	})

	// Wrong response type to T_CONNECT.
	t.Run("WrongResponseType", func(t *testing.T) {
		client, gateway := newDummySockets()

		t.Run("Gateway", func(t *testing.T) {
			t.Parallel()

			defer gateway.Close()

			// Wait for the T_CONNECT request from the client.
			msg := <-gateway.Inbound()

			req, ok := msg.(*knxnet.TunnelReq)
			if !ok {
				t.Fatal("Expected *knxnet.TunnelReq")
			}
			pld, ok := req.Payload.(*cemi.LDataReq)
			if !ok {
				t.Fatal("Expected *cemi.LDataReq")
			}
			_, ok = pld.LData.Data.(*cemi.ControlConn)
			if !ok {
				t.Fatal("Expected *cemi.ControlConn")
			}

			// First, send back a tunnelling acknowledgement.
			tunAck := &knxnet.TunnelRes{
				Channel:   req.Channel,
				SeqNumber: req.SeqNumber,
				Status:    0,
			}
			gateway.sendAny(tunAck)

			// Then, respond with a T_CONNECT wrapped in the wrong message type.
			wrongRes := &knxnet.TunnelReq{
				Channel:   req.Channel,
				SeqNumber: 0,
				Payload: &cemi.LDataInd{ // Should be L_Data.con.
					LData: cemi.LData{
						Data: &cemi.ControlConn{},
					},
				},
			}
			gateway.sendAny(wrongRes)
		})

		t.Run("Client", func(t *testing.T) {
			t.Parallel()

			defer client.Close()

			tunnel := newDummyTunnel(client)
			defer tunnel.Close()

			tunnel.config.ResponseTimeout = 1000 * time.Millisecond

			conn := makeP2PConn(tunnel)
			defer close(conn.done)

			err := conn.requestConn()
			if err != errResponseTimeout {
				t.Fatalf("Expected timeout error, got %v", err)
			}
		})
	})

	// Successful connection.
	t.Run("Ok", func(t *testing.T) {
		client, gateway := newDummySockets()

		t.Run("Gateway", func(t *testing.T) {
			t.Parallel()

			defer gateway.Close()

			// Wait for the T_CONNECT request from the client.
			msg := <-gateway.Inbound()

			req, ok := msg.(*knxnet.TunnelReq)
			if !ok {
				t.Fatal("Expected *knxnet.TunnelReq")
			}
			pld, ok := req.Payload.(*cemi.LDataReq)
			if !ok {
				t.Fatal("Expected *cemi.LDataReq")
			}
			_, ok = pld.LData.Data.(*cemi.ControlConn)
			if !ok {
				t.Fatal("Expected *cemi.ControlConn")
			}

			// First, send back a tunnelling acknowledgement.
			tunAck := &knxnet.TunnelRes{
				Channel:   req.Channel,
				SeqNumber: req.SeqNumber,
				Status:    0,
			}
			gateway.sendAny(tunAck)

			// Respond with a correctly wrapped T_CONNECT.
			rightRes := &knxnet.TunnelReq{
				Channel:   req.Channel,
				SeqNumber: 0,
				Payload: &cemi.LDataCon{
					LData: cemi.LData{
						Data: &cemi.ControlConn{},
					},
				},
			}
			gateway.sendAny(rightRes)
		})

		t.Run("Client", func(t *testing.T) {
			t.Parallel()

			defer client.Close()

			tunnel := newDummyTunnel(client)
			defer tunnel.Close()

			tunnel.config.ResponseTimeout = 1000 * time.Millisecond

			conn := makeP2PConn(tunnel)
			defer close(conn.done)

			err := conn.requestConn()
			if err != nil {
				t.Fatalf("Expected no error, got %v", err)
			}
		})
	})
}

func TestP2PConnection_verifyOrigin(t *testing.T) {
	tunnel := &Tunnel{
		// Source address
		addr: cemi.NewIndividualAddr3(9, 8, 7),
	}

	conn := &P2PConnection{
		// Target address
		targetAddr: cemi.NewIndividualAddr3(1, 2, 3),
		tunnel:     tunnel,
	}

	tests := []struct {
		name     string
		message  cemi.Message
		expected bool
	}{
		{
			name: "Valid LDataInd",
			message: &cemi.LDataInd{
				LData: cemi.LData{
					Source:      cemi.NewIndividualAddr3(1, 2, 3),
					Destination: uint16(cemi.NewIndividualAddr3(9, 8, 7)),
					Data:        &cemi.AppData{},
				},
			},
			expected: true,
		},
		{
			name: "Valid LDataCon",
			message: &cemi.LDataCon{
				LData: cemi.LData{
					Source:      cemi.NewIndividualAddr3(1, 2, 3),
					Destination: uint16(cemi.NewIndividualAddr3(9, 8, 7)),
					Data:        &cemi.AppData{},
				},
			},
			expected: true,
		},
		{
			name: "Valid LDataReq",
			message: &cemi.LDataReq{
				LData: cemi.LData{
					Source:      cemi.NewIndividualAddr3(1, 2, 3),
					Destination: uint16(cemi.NewIndividualAddr3(9, 8, 7)),
					Data:        &cemi.AppData{},
				},
			},
			expected: true,
		},
		{
			name: "Wrong source",
			message: &cemi.LDataInd{
				LData: cemi.LData{
					Source:      cemi.NewIndividualAddr3(6, 6, 6),
					Destination: uint16(cemi.NewIndividualAddr3(9, 8, 7)),
					Data:        &cemi.AppData{},
				},
			},
			expected: false,
		},
		{
			name: "Wrong destination",
			message: &cemi.LDataCon{
				LData: cemi.LData{
					Source:      cemi.NewIndividualAddr3(1, 2, 3),
					Destination: uint16(cemi.NewIndividualAddr3(7, 7, 7)),
					Data:        &cemi.AppData{},
				},
			},
			expected: false,
		},
		{
			name:     "Unsupported message type",
			message:  &cemi.UnsupportedMessage{},
			expected: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := conn.verifyOrigin(tc.message)
			if result != tc.expected {
				t.Errorf("Expected verifyOrigin() to return %v for %s, got %v",
					tc.expected, tc.name, result)
			}
		})
	}
}

func TestP2PConnection_serve(t *testing.T) {
	// Connection was closed through the done channel.
	t.Run("ConnectionClosed", func(t *testing.T) {
		client, _ := newDummySockets()
		defer client.Close()

		tunnel := newDummyTunnel(client)
		defer tunnel.Close()

		conn := makeP2PConn(tunnel)
		defer conn.Disconnect()

		// Start serving.
		conn.wait.Add(1)
		go conn.serve()

		// Signal closure.
		close(conn.done)

		done := make(chan struct{})
		go func() {
			conn.wait.Wait()
			close(done)
		}()

		select {
		case <-done:
			// Exited as expected.
		case <-time.After(100 * time.Millisecond):
			t.Fatal("Expected serve goroutine to exit")
		}

		// Verify the inbound channel was closed.
		select {
		case _, open := <-conn.inbound:
			if open {
				t.Fatal("Expected inbound channel to be closed")
			}
		default:
			t.Fatal("Expected inbound channel to be closed, not empty")
		}

		assert.False(t, conn.connected, "Connection should be marked as disconnected")
	})

	// Connection was closed through tunnel closure.
	t.Run("TunnelClosed", func(t *testing.T) {
		client, _ := newDummySockets()
		defer client.Close()

		tunnel := newDummyTunnel(client)

		conn := makeP2PConn(tunnel)
		conn.connected = true

		// Start serving.
		conn.wait.Add(1)
		go conn.serve()

		// Close the underlying tunnel.
		tunnel.Close()

		done := make(chan struct{})
		go func() {
			conn.wait.Wait()
			close(done)
		}()

		select {
		case <-done:
			// Exited as expected.
		case <-time.After(100 * time.Millisecond):
			t.Fatal("Expected serve goroutine to exit")
		}

		// Verify the inbound channel was closed.
		select {
		case _, open := <-conn.inbound:
			if open {
				t.Fatal("Expected inbound channel to be closed")
			}
		default:
			t.Fatal("Expected inbound channel to be closed, not empty")
		}

		assert.False(t, conn.connected, "Connection should be marked as disconnected")
	})

	// Message not meant for this connection are filtered.
	t.Run("FilterMessage", func(t *testing.T) {
		client, gateway := newDummySockets()

		targetAddr := cemi.NewIndividualAddr3(1, 2, 3)
		sourceAddr := cemi.NewIndividualAddr3(9, 8, 7)

		t.Run("Gateway", func(t *testing.T) {
			t.Parallel()

			defer gateway.Close()

			valid := &knxnet.TunnelReq{
				Channel: 1,
				Payload: &cemi.LDataInd{
					LData: cemi.LData{
						Source:      targetAddr,
						Destination: uint16(sourceAddr),
						Data:        &cemi.AppData{},
					},
				},
			}
			gateway.sendAny(valid)

			invalid := &knxnet.TunnelReq{
				Channel: 1,
				Payload: &cemi.LDataInd{
					LData: cemi.LData{
						Source:      cemi.NewIndividualAddr3(7, 7, 7),
						Destination: uint16(sourceAddr),
						Data:        &cemi.AppData{},
					},
				},
			}
			gateway.sendAny(invalid)

			time.Sleep(50 * time.Millisecond)
		})

		t.Run("Client", func(t *testing.T) {
			t.Parallel()

			defer client.Close()

			tunnel := newDummyTunnel(client)
			tunnel.addr = sourceAddr

			conn := makeP2PConn(tunnel)
			conn.connected = true

			// Start serving.
			conn.wait.Add(1)
			go conn.serve()

			done := make(chan struct{})
			go func() {
				conn.wait.Wait()
				close(done)
			}()

			// Ensure the valid message was forwarded.
			select {
			case msg := <-conn.inbound:
				m, ok := msg.(*cemi.LDataInd)
				if !ok {
					t.Fatalf("Expected L_Data.ind, got %T", msg)
				}

				if m.Source != targetAddr {
					t.Errorf("Expected source %s, got %s", targetAddr, m.Source)
				}

				destination := cemi.IndividualAddr(m.Destination)
				if destination != sourceAddr {
					t.Errorf("Expected destination %s, got %s", sourceAddr, destination)
				}

			case <-time.After(100 * time.Millisecond):
				t.Fatal("Timed out waiting for message")
			}

			// Ensure the invalid message was discarded.
			select {
			case msg := <-conn.inbound:
				t.Fatalf("Unexpected message received: %T", msg)
			case <-time.After(50 * time.Millisecond):
				// No further messages were received.
			}

			tunnel.Close()

			select {
			case <-done:
				// Expected behavior.
			case <-time.After(100 * time.Millisecond):
				t.Fatal("Expected serve to exit after Disconnect()")
			}

			select {
			case <-conn.done:
				// Expected behavior.
			default:
				t.Fatal("Expected done channel to be closed after Disconnect()")
			}
		})
	})

	// Connection closed through T_DISCONNECT.
	t.Run("HandleDisconnect", func(t *testing.T) {
		client, gateway := newDummySockets()

		targetAddr := cemi.NewIndividualAddr3(1, 2, 3)
		sourceAddr := cemi.NewIndividualAddr3(9, 8, 7)

		t.Run("Gateway", func(t *testing.T) {
			t.Parallel()

			defer gateway.Close()

			// Simulate a disconnect request.
			disc := &knxnet.TunnelReq{
				Channel: 1,
				Payload: &cemi.LDataInd{
					LData: cemi.LData{
						Source:      targetAddr,
						Destination: uint16(sourceAddr),
						Data:        &cemi.ControlDisc{},
					},
				},
			}
			gateway.sendAny(disc)
		})

		t.Run("Client", func(t *testing.T) {
			t.Parallel()

			defer client.Close()

			tunnel := newDummyTunnel(client)
			tunnel.addr = sourceAddr
			defer tunnel.Close()

			conn := makeP2PConn(tunnel)
			conn.connected = true

			// Start serving.
			conn.wait.Add(1)
			go conn.serve()

			done := make(chan struct{})
			go func() {
				conn.wait.Wait()
				close(done)
			}()

			select {
			case <-done:
				// Expected behavior.
			case <-time.After(100 * time.Millisecond):
				t.Fatal("Expected serve to exit after receiving disconnect request")
			}

			select {
			case <-conn.done:
				// Expected behavior.
			default:
				t.Fatal("Expected done channel to be closed after receiving disconnect request")
			}
		})
	})
}

func TestP2PConnection_awaitAck(t *testing.T) {
	// Timeout was reached while waiting for T_ACK.
	t.Run("Timeout", func(t *testing.T) {
		client, _ := newDummySockets()
		defer client.Close()

		tunnel := newDummyTunnel(client)
		tunnel.config.ResponseTimeout = 10 * time.Millisecond
		defer tunnel.Close()

		conn := makeP2PConn(tunnel)
		defer close(conn.done)

		err := conn.awaitAck()
		assert.ErrorIs(t, err, errAckTimeout, "Expected error to be errAckTimeout")
	})

	// Connection was closed while awaiting T_ACK.
	t.Run("ConnectionClosed", func(t *testing.T) {
		client, _ := newDummySockets()
		defer client.Close()

		tunnel := newDummyTunnel(client)
		tunnel.config.ResponseTimeout = 100 * time.Millisecond
		defer tunnel.Close()

		conn := makeP2PConn(tunnel)

		go func() {
			time.Sleep(50 * time.Millisecond)
			close(conn.done)
		}()

		err := conn.awaitAck()
		assert.ErrorIs(t, err, errConnClosed, "Expected connection closed error")
	})

	// Inbound channel was closed while awaiting T_ACK.
	t.Run("InboundChannelClosed", func(t *testing.T) {
		client, _ := newDummySockets()
		defer client.Close()

		tunnel := newDummyTunnel(client)
		tunnel.config.ResponseTimeout = 100 * time.Millisecond
		defer tunnel.Close()

		conn := makeP2PConn(tunnel)
		defer close(conn.done)

		go func() {
			time.Sleep(50 * time.Millisecond)
			close(conn.inbound)
		}()

		err := conn.awaitAck()
		if err == nil || err.Error() != "connection's inbound channel is closed" {
			t.Fatalf("Expected inbound channel closed error, got %v", err)
		}
	})

	// Only T_ACKs within L_Data.ind frames are processed.
	t.Run("WrongMessageType", func(t *testing.T) {
		client, _ := newDummySockets()
		defer client.Close()

		tunnel := newDummyTunnel(client)
		tunnel.config.ResponseTimeout = 1000 * time.Millisecond
		defer tunnel.Close()

		conn := makeP2PConn(tunnel)
		conn.seqNumber = 10
		defer close(conn.done)

		// Not a T_ACK at all.
		nonAck := &cemi.LDataInd{
			LData: cemi.LData{
				Data: &cemi.AppData{},
			},
		}
		conn.inbound <- nonAck

		// T_ACK but wrong primitive.
		wrongPrim := &cemi.LDataReq{
			LData: cemi.LData{
				Data: &cemi.ControlAck{},
			},
		}
		conn.inbound <- wrongPrim

		// T_ACK but wrong sequence number.
		wrongSeq := &cemi.LDataInd{
			LData: cemi.LData{
				Data: cemi.TAck(9),
			},
		}
		conn.inbound <- wrongSeq

		err := conn.awaitAck()
		assert.ErrorIs(t, err, errAckTimeout, "Expected error to be errAckTimeout")
	})

	// A valid T_ACK was received.
	t.Run("Ok", func(t *testing.T) {
		client, _ := newDummySockets()
		defer client.Close()

		tunnel := newDummyTunnel(client)
		tunnel.config.ResponseTimeout = 1000 * time.Millisecond
		defer tunnel.Close()

		conn := makeP2PConn(tunnel)
		conn.seqNumber = 11
		defer close(conn.done)

		// Send a valid T_ACK.
		ack := &cemi.LDataInd{
			LData: cemi.LData{
				Data: cemi.TAck(11),
			},
		}
		conn.inbound <- ack

		err := conn.awaitAck()
		assert.NoError(t, err, "Expected no error when receiving valid ACK")
	})
}

func TestP2PConnection_setSeqNum(t *testing.T) {
	t.Run("WrongMessageType", func(t *testing.T) {
		client, _ := newDummySockets()
		defer client.Close()

		tunnel := newDummyTunnel(client)
		defer tunnel.Close()

		conn := makeP2PConn(tunnel)
		defer close(conn.done)

		req := &cemi.LDataInd{
			LData: cemi.LData{
				Data: &cemi.AppData{},
			},
		}

		err := conn.setSeqNum(req, 5)
		assert.NotNil(t, err)
	})

	t.Run("WrongPayloadType", func(t *testing.T) {
		client, _ := newDummySockets()
		defer client.Close()

		tunnel := newDummyTunnel(client)
		defer tunnel.Close()

		conn := makeP2PConn(tunnel)
		defer close(conn.done)

		req := &cemi.LDataReq{
			LData: cemi.LData{
				Data: &cemi.ControlData{},
			},
		}

		err := conn.setSeqNum(req, 7)
		assert.NotNil(t, err)
	})

	t.Run("ValidPayloadType", func(t *testing.T) {
		client, _ := newDummySockets()
		defer client.Close()

		tunnel := newDummyTunnel(client)
		defer tunnel.Close()

		conn := makeP2PConn(tunnel)
		defer close(conn.done)

		req := &cemi.LDataReq{
			LData: cemi.LData{
				Data: &cemi.AppData{},
			},
		}

		seq := uint8(11)
		err := conn.setSeqNum(req, seq)
		assert.Nil(t, err)
		assert.Equal(t, seq, req.LData.Data.(*cemi.AppData).SeqNumber)
		assert.True(t, req.LData.Data.(*cemi.AppData).Numbered)
	})
}

func TestP2PConnection_nextSeqNum(t *testing.T) {
	tests := []struct {
		curr uint8
		next uint8
	}{
		{curr: 0, next: 1},
		{curr: 1, next: 2},
		{curr: 5, next: 6},
		{curr: 14, next: 15},
		{curr: 15, next: 0},
	}

	conn := P2PConnection{}

	for _, tc := range tests {
		t.Run(fmt.Sprintf("curr=%d, next=%d", tc.curr, tc.next), func(t *testing.T) {
			conn.seqNumber = tc.curr
			next := conn.nextSeqNum()
			assert.Equal(t, tc.next, next)
		})
	}
}

func setupSendTest(t *testing.T) (*P2PConnection, *dummySocket, *dummySocket) {
	t.Helper()

	client, gateway := newDummySockets()

	tunnel := newDummyTunnel(client)
	tunnel.addr = cemi.NewIndividualAddr3(1, 2, 3)

	conn := makeP2PConn(tunnel)
	conn.connected = true

	return conn, client, gateway
}

func TestP2PConnection_Send(t *testing.T) {
	t.Run("NotConnected", func(t *testing.T) {
		conn, client, gateway := setupSendTest(t)
		defer client.Close()
		defer gateway.Close()
		defer close(conn.done)

		conn.connected = false

		req := &cemi.LDataReq{
			LData: cemi.LData{
				Data: &cemi.AppData{},
			},
		}

		_, err := conn.Send(req, 0, 0*time.Second)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "not connected")
	})

	t.Run("InvalidRequestType", func(t *testing.T) {
		conn, client, gateway := setupSendTest(t)
		defer client.Close()
		defer gateway.Close()
		defer close(conn.done)

		req := &cemi.LDataInd{}

		_, err := conn.Send(req, 0, 0*time.Second)
		assert.Error(t, err)
	})

	// The underlying Tunnel fails.
	t.Run("TunnelSendFails", func(t *testing.T) {
		conn, client, gateway := setupSendTest(t)
		defer gateway.Close()
		defer close(conn.done)

		req := &cemi.LDataReq{
			LData: cemi.LData{
				Data: &cemi.AppData{},
			},
		}

		client.Close()

		_, err := conn.Send(req, 0, 0*time.Second)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "failed to send request")
	})

	// Timeout was reached while waiting for T_ACK.
	t.Run("AckTimeout", func(t *testing.T) {
		conn, client, gateway := setupSendTest(t)

		t.Run("Gateway", func(t *testing.T) {
			t.Parallel()

			defer gateway.Close()

			msg := <-gateway.Inbound()
			req, ok := msg.(*knxnet.TunnelReq)
			assert.True(t, ok, "Expected TunnelReq")

			// Simulate a tunnel acknowledgement.
			tunnelAck := &knxnet.TunnelRes{
				Channel:   req.Channel,
				SeqNumber: req.SeqNumber,
				Status:    0,
			}
			gateway.sendAny(tunnelAck)

			// Do not send a T_ACK.
		})

		t.Run("Client", func(t *testing.T) {
			t.Parallel()

			defer client.Close()
			defer close(conn.done)

			conn.wait.Add(1)
			go conn.serve()

			conn.tunnel.config.ResponseTimeout = 100 * time.Millisecond

			req := &cemi.LDataReq{
				LData: cemi.LData{
					Data: &cemi.AppData{},
				},
			}

			_, err := conn.Send(req, 0, 0*time.Second)
			assert.ErrorIs(t, err, errAckTimeout)
		})
	})

	// Timeout was reached while waiting for a response.
	t.Run("ResponseTimeout", func(t *testing.T) {
		conn, client, gateway := setupSendTest(t)

		t.Run("Gateway", func(t *testing.T) {
			t.Parallel()

			defer gateway.Close()

			// Wait for the request.
			msg := <-gateway.Inbound()
			req, ok := msg.(*knxnet.TunnelReq)
			assert.True(t, ok, "Expected TunnelReq")

			// Simulate a tunnel acknowledgement.
			tunnelAck := &knxnet.TunnelRes{
				Channel:   req.Channel,
				SeqNumber: req.SeqNumber,
				Status:    0,
			}
			gateway.sendAny(tunnelAck)

			// Simulate a T_ACK.
			tAck := &cemi.LDataInd{
				LData: cemi.LData{
					Source:      conn.targetAddr,
					Destination: uint16(conn.tunnel.addr),
					Data:        cemi.TAck(0),
				},
			}
			tAckReq := &knxnet.TunnelReq{
				Channel:   1,
				SeqNumber: 0,
				Payload:   tAck,
			}
			gateway.sendAny(tAckReq)
		})

		t.Run("Client", func(t *testing.T) {
			t.Parallel()

			defer client.Close()
			defer close(conn.done)

			conn.wait.Add(1)
			go conn.serve()

			conn.tunnel.config.ResponseTimeout = 100 * time.Millisecond

			req := &cemi.LDataReq{
				LData: cemi.LData{
					Data: &cemi.AppData{},
				},
			}

			_, err := conn.Send(req, 0, 100*time.Millisecond)
			assert.ErrorIs(t, err, errResponseTimeout)
		})
	})

	// Connection was closed while sending.
	t.Run("ConnectionClosed", func(t *testing.T) {
		conn, client, gateway := setupSendTest(t)

		t.Run("Gateway", func(t *testing.T) {
			t.Parallel()

			defer gateway.Close()

			// Wait for the request.
			msg := <-gateway.Inbound()
			req, ok := msg.(*knxnet.TunnelReq)
			assert.True(t, ok, "Expected TunnelReq")

			// Simulate a tunnel acknowledgement.
			tunnelAck := &knxnet.TunnelRes{
				Channel:   req.Channel,
				SeqNumber: req.SeqNumber,
				Status:    0,
			}
			gateway.sendAny(tunnelAck)

			// Simulate a T_ACK.
			tAck := &cemi.LDataInd{
				LData: cemi.LData{
					Source:      conn.targetAddr,
					Destination: uint16(conn.tunnel.addr),
					Data:        cemi.TAck(0),
				},
			}
			tAckReq := &knxnet.TunnelReq{
				Channel:   1,
				SeqNumber: 0,
				Payload:   tAck,
			}
			gateway.sendAny(tAckReq)
		})

		t.Run("Client", func(t *testing.T) {
			t.Parallel()

			defer client.Close()

			conn.wait.Add(1)
			go conn.serve()

			conn.tunnel.config.ResponseTimeout = 200 * time.Millisecond

			req := &cemi.LDataReq{
				LData: cemi.LData{
					Data: &cemi.AppData{},
				},
			}

			go func() {
				// Delay closing the connection until after a
				// T_ACK was received by the client.
				time.After(100 * time.Millisecond)
				close(conn.done)
			}()

			_, err := conn.Send(req, 0, 200*time.Millisecond)
			assert.Error(t, err)
		})
	})

	// Successful send.
	t.Run("Ok", func(t *testing.T) {
		conn, client, gateway := setupSendTest(t)

		expectedCommand := cemi.AuthorizeResponse

		t.Run("Gateway", func(t *testing.T) {
			t.Parallel()

			defer gateway.Close()

			// Wait for the request.
			msg := <-gateway.Inbound()
			req, ok := msg.(*knxnet.TunnelReq)
			assert.True(t, ok, "Expected TunnelReq")

			data, ok := req.Payload.(*cemi.LDataReq)
			assert.True(t, ok, "Expected LDataReq")
			assert.Equal(t, conn.tunnel.addr, data.LData.Source, "Expected source to match")
			assert.Equal(t, uint16(conn.targetAddr), data.Destination, "Expected destination to match")

			app, ok := data.LData.Data.(*cemi.AppData)
			assert.True(t, ok, "Expected AppData")
			assert.Equal(t, cemi.AuthorizeRequest, app.Command, "Expected AuthorizeRequest command")

			// Simulate a tunnel acknowledgement expected
			// by the underlying Tunnel.
			tunnelAck := &knxnet.TunnelRes{
				Channel:   req.Channel,
				SeqNumber: req.SeqNumber,
				Status:    0,
			}
			gateway.sendAny(tunnelAck)

			// Simulate a T_ACK expected by the P2PConn.
			tAck := &cemi.LDataInd{
				LData: cemi.LData{
					Source:      conn.targetAddr,
					Destination: uint16(conn.tunnel.addr),
					Data:        cemi.TAck(0),
				},
			}
			tAckReq := &knxnet.TunnelReq{
				Channel:   1,
				SeqNumber: 0,
				Payload:   tAck,
			}
			gateway.sendAny(tAckReq)

			// Send the actual response expected by the Send method.
			authData := &cemi.AppData{
				Command:   expectedCommand,
				SeqNumber: 0,
				Numbered:  true,
			}
			authInd := &cemi.LDataInd{
				LData: cemi.LData{
					Source:      conn.targetAddr,
					Destination: uint16(conn.tunnel.addr),
					Data:        authData,
				},
			}
			tunnelReq := &knxnet.TunnelReq{
				Channel:   req.Channel,
				SeqNumber: 1,
				Payload:   authInd,
			}
			gateway.sendAny(tunnelReq)

			// Wait for a T_ACK from the client.
			<-gateway.Inbound()

			// Simulate the acknowledgement expected
			// by the tunnel for the T_ACK.
			anotherTunnelAck := &knxnet.TunnelRes{
				Channel:   req.Channel,
				SeqNumber: 1,
				Status:    0,
			}
			gateway.sendAny(anotherTunnelAck)
		})

		t.Run("Client", func(t *testing.T) {
			t.Parallel()

			defer client.Close()
			defer close(conn.done)

			conn.wait.Add(1)
			go conn.serve()

			req := newAuthorizeRequest(conn.tunnel.addr, conn.targetAddr)

			res, err := conn.Send(req, expectedCommand, 4*time.Second)
			assert.NoError(t, err)
			assert.NotNil(t, res)

			ind, ok := res.(*cemi.LDataInd)
			assert.True(t, ok)

			app, ok := ind.LData.Data.(*cemi.AppData)
			assert.True(t, ok)
			assert.Equal(t, expectedCommand, app.Command)
		})
	})
}

func TestP2PConnection_Disconnect(t *testing.T) {
	client, gateway := newDummySockets()

	t.Run("Gateway", func(t *testing.T) {
		t.Parallel()

		defer gateway.Close()

		// Wait for the clients T_DISCONNECT.
		msg := <-gateway.Inbound()
		req, ok := msg.(*knxnet.TunnelReq)
		assert.True(t, ok, "Expected TunnelReq")

		pld, ok := req.Payload.(*cemi.LDataReq)
		assert.True(t, ok, "Expected LDataReq")
		disc, ok := pld.LData.Data.(*cemi.ControlDisc)
		assert.True(t, ok, "Expected ControlDisc")
		assert.False(t, disc.Numbered, "T_DISCONNECT should not be numbered")

		ack := &knxnet.TunnelRes{
			Channel:   req.Channel,
			SeqNumber: req.SeqNumber,
			Status:    0,
		}
		gateway.sendAny(ack)
	})

	t.Run("Client", func(t *testing.T) {
		t.Parallel()

		defer client.Close()

		tunnel := newDummyTunnel(client)
		defer tunnel.Close()

		conn := makeP2PConn(tunnel)
		conn.connected = true

		// Start serving.
		conn.wait.Add(1)
		go conn.serve()

		// Disconnect.
		err := conn.Disconnect()
		assert.NoError(t, err, "Expected no error from Disconnect()")
		assert.False(t, conn.connected, "Connection should be marked as disconnected")

		select {
		case <-conn.done:
			// Connection is disconnected as expected.
		default:
			t.Fatal("Expected done channel to be closed after Disconnect()")
		}

		done := make(chan struct{})
		go func() {
			conn.wait.Wait()
			close(done)
		}()

		select {
		case <-done:
			// Serve exited as expected.
		case <-time.After(100 * time.Millisecond):
			t.Fatal("Expected serve to exit after Disconnect()")
		}
	})
}

func TestNewP2PConnection(t *testing.T) {
	client, gateway := newDummySockets()

	target := cemi.NewIndividualAddr3(1, 2, 3)
	source := cemi.NewIndividualAddr3(9, 8, 7)

	t.Run("Gateway", func(t *testing.T) {
		t.Parallel()

		defer gateway.Close()

		// Wait for clients T_CONNECT.
		msg := <-gateway.Inbound()
		req, ok := msg.(*knxnet.TunnelReq)
		assert.True(t, ok, "Expected TunnelReq")

		pld, ok := req.Payload.(*cemi.LDataReq)
		assert.True(t, ok, "Expected LDataReq")

		_, ok = pld.LData.Data.(*cemi.ControlConn)
		assert.True(t, ok, "Expected ControlConn")

		// Simulate a tunnel acknowledgement expected
		// by the underlying Tunnel.
		ack := &knxnet.TunnelRes{
			Channel:   req.Channel,
			SeqNumber: req.SeqNumber,
			Status:    0,
		}
		gateway.sendAny(ack)

		// Send a T_CONNECT confirmation to the client.
		con := &cemi.LDataCon{
			LData: cemi.LData{
				Source:      cemi.IndividualAddr(pld.Destination),
				Destination: uint16(pld.Source),
				Data:        &cemi.ControlConn{},
			},
		}
		connRes := &knxnet.TunnelReq{
			Channel:   req.Channel,
			SeqNumber: 0,
			Payload:   con,
		}
		gateway.sendAny(connRes)

		select {
		case msg := <-gateway.Inbound():
			assert.NotNil(t, msg)
		case <-time.After(100 * time.Millisecond):
			t.Fatal("Expected message to be forwarded to inbound channel")
		}
	})

	t.Run("Client", func(t *testing.T) {
		t.Parallel()

		defer client.Close()

		tunnel := newDummyTunnel(client)
		tunnel.addr = source
		defer tunnel.Close()

		conn, err := NewP2PConnection(tunnel, target)
		assert.NoError(t, err)
		defer close(conn.done)

		assert.Equal(t, target, conn.targetAddr)
		assert.NotNil(t, conn.done)
		assert.NotNil(t, conn.inbound)
	})
}

func newDummyTunnel(sock knxnet.Socket) *Tunnel {
	t := &Tunnel{
		sock:    sock,
		config:  DefaultTunnelConfig,
		layer:   knxnet.TunnelLayerData,
		ack:     make(chan *knxnet.TunnelRes),
		inbound: make(chan cemi.Message),
		done:    make(chan struct{}),
		channel: 1,
	}

	t.wait.Add(1)
	go t.serve()

	return t
}

func makeP2PConn(tunnel *Tunnel) *P2PConnection {
	return &P2PConnection{
		tunnel:     tunnel,
		targetAddr: cemi.NewIndividualAddr3(1, 2, 3),
		done:       make(chan struct{}),
		inbound:    make(chan cemi.Message, 10),
		rateLimit:  20,
		seqNumber:  15,
	}
}

func newAuthorizeRequest(srcAddr, dstAddr cemi.IndividualAddr) cemi.Message {
	level := byte(0)

	payload := []byte{
		level,
		0x00, 0x00, 0x00, 0x00,
	}

	appData := &cemi.AppData{
		Numbered:  true,
		SeqNumber: 0,
		Command:   cemi.AuthorizeRequest,
		Data:      payload,
	}

	control1 := cemi.Control1StdFrame |
		cemi.Control1NoRepeat |
		cemi.Control1NoSysBroadcast |
		cemi.Control1Prio(cemi.PrioSystem)

	ldata := cemi.LData{
		Control1:    control1,
		Control2:    cemi.Control2Hops(6),
		Source:      srcAddr,
		Destination: uint16(dstAddr),
		Data:        appData,
	}

	req := &cemi.LDataReq{
		LData: ldata,
	}

	return req
}
