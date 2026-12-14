package conn

import (
	"net"
	"testing"
	"time"

	"org.mutantcat.chickreomte/code/client/global"
	"org.mutantcat.chickreomte/code/hash"
	"org.mutantcat.chickreomte/code/network"
)

func TestWriteHandshakeAnswersChallenge(t *testing.T) {
	clientRaw, serverRaw := net.Pipe()
	client := network.NewConn(clientRaw)
	server := network.NewConn(serverRaw)
	defer client.Close()
	defer server.Close()

	cfg := &global.Configure{
		ID:     "client-1",
		Hasher: hash.New("handshake-secret", 60),
	}
	nonce := []byte("0123456789abcdef0123456789abcdef")
	type result struct {
		msg *network.Msg
		err error
	}
	done := make(chan result, 1)
	go func() {
		challenge := &network.Msg{
			XType: network.Msg_handshake_challenge,
			From:  "server",
			Payload: &network.Msg_Hsp{Hsp: &network.HandshakePayload{
				Nonce:    nonce,
				Protocol: network.HandshakeProtocol,
			}},
		}
		if err := server.WriteMessage(challenge, time.Second); err != nil {
			done <- result{err: err}
			return
		}
		msg, _, err := server.ReadMessage(time.Second)
		done <- result{msg: msg, err: err}
	}()

	if err := writeHandshake(client, cfg); err != nil {
		t.Fatalf("writeHandshake: %v", err)
	}
	got := <-done
	if got.err != nil {
		t.Fatalf("server exchange: %v", got.err)
	}
	msg := got.msg
	if msg.GetXType() != network.Msg_handshake || msg.GetFrom() != cfg.ID || msg.GetTo() != "server" {
		t.Fatalf("unexpected handshake message: %v", msg)
	}
	hsp := msg.GetHsp()
	if hsp.GetProtocol() != network.HandshakeProtocol || hsp.GetClientId() != cfg.ID {
		t.Fatalf("handshake identity/protocol = %q/%d", hsp.GetClientId(), hsp.GetProtocol())
	}
	if string(hsp.GetNonce()) != string(nonce) {
		t.Fatalf("handshake nonce = %x, want %x", hsp.GetNonce(), nonce)
	}
	if delta := time.Since(time.Unix(hsp.GetTimestamp(), 0)); delta < -time.Second || delta > 2*time.Second {
		t.Fatalf("handshake timestamp is not current: %d", hsp.GetTimestamp())
	}
	if !cfg.Hasher.VerifyHandshake(hsp.GetNonce(), hsp.GetClientId(), hsp.GetTimestamp(), hsp.GetEnc()) {
		t.Fatal("handshake MAC is invalid")
	}
}

func TestWriteHandshakeRejectsInvalidChallenge(t *testing.T) {
	tests := []struct {
		name string
		msg  *network.Msg
	}{
		{
			name: "wrong type",
			msg: &network.Msg{
				XType: network.Msg_handshake,
				From:  "server",
				Payload: &network.Msg_Hsp{Hsp: &network.HandshakePayload{
					Nonce: []byte("nonce"), Protocol: network.HandshakeProtocol,
				}},
			},
		},
		{
			name: "wrong protocol",
			msg: &network.Msg{
				XType: network.Msg_handshake_challenge,
				From:  "server",
				Payload: &network.Msg_Hsp{Hsp: &network.HandshakePayload{
					Nonce: []byte("nonce"), Protocol: 1,
				}},
			},
		},
		{
			name: "empty nonce",
			msg: &network.Msg{
				XType: network.Msg_handshake_challenge,
				From:  "server",
				Payload: &network.Msg_Hsp{Hsp: &network.HandshakePayload{
					Protocol: network.HandshakeProtocol,
				}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clientRaw, serverRaw := net.Pipe()
			client := network.NewConn(clientRaw)
			server := network.NewConn(serverRaw)
			defer client.Close()
			defer server.Close()
			done := make(chan error, 1)
			go func() { done <- server.WriteMessage(tt.msg, time.Second) }()
			if err := writeHandshake(client, &global.Configure{ID: "client-1", Hasher: hash.New("secret", 60)}); err == nil {
				t.Fatal("invalid challenge was accepted")
			}
			<-done
		})
	}
}

func TestConnectWithTimeoutCoversHandshake(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			accepted <- conn
		}
	}()

	c := &Conn{cfg: &global.Configure{
		ID:     "client-1",
		Server: listener.Addr().String(),
		Hasher: hash.New("secret", 60),
	}}
	start := time.Now()
	err = c.connectWithTimeout(50 * time.Millisecond)
	if err == nil {
		t.Fatal("stalled handshake succeeded")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("connect timeout did not cover the handshake: %v", elapsed)
	}
	select {
	case conn := <-accepted:
		conn.Close()
	default:
	}
}

func TestConnectWithTimeoutLimitsTLSHandshake(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			accepted <- conn
		}
	}()

	c := &Conn{cfg: &global.Configure{
		Server:      listener.Addr().String(),
		UseSSL:      true,
		SSLInsecure: true,
		Hasher:      hash.New("secret", 60),
	}}
	start := time.Now()
	err = c.connectWithTimeout(50 * time.Millisecond)
	if err == nil {
		t.Fatal("stalled TLS handshake succeeded")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("TLS handshake timeout took too long: %v", elapsed)
	}
	select {
	case conn := <-accepted:
		conn.Close()
	default:
	}
}
