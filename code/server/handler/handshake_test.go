package handler

import (
	"bytes"
	"net"
	"testing"
	"time"

	"org.mutantcat.chickreomte/code/hash"
	"org.mutantcat.chickreomte/code/network"
	"org.mutantcat.chickreomte/code/server/global"
)

const testHandshakeProtocol = network.HandshakeProtocol

type handshakeResult struct {
	id  string
	err error
}

func handshakePipe(t *testing.T) (*network.Conn, *network.Conn) {
	t.Helper()
	server, client := net.Pipe()
	sc := network.NewConn(server)
	cc := network.NewConn(client)
	t.Cleanup(func() {
		sc.Close()
		cc.Close()
	})
	return sc, cc
}

func readChallenge(t *testing.T, cc *network.Conn) *network.HandshakePayload {
	t.Helper()
	msg, _, err := cc.ReadMessage(time.Second)
	if err != nil {
		t.Fatalf("read challenge: %v", err)
	}
	if msg.GetXType() != network.Msg_handshake_challenge {
		t.Fatalf("challenge type = %s, want handshake_challenge", msg.GetXType())
	}
	if msg.GetFrom() != "server" {
		t.Fatalf("challenge from = %q, want server", msg.GetFrom())
	}
	hsp := msg.GetHsp()
	if hsp == nil {
		t.Fatal("challenge has no handshake payload")
	}
	if len(hsp.GetNonce()) != 32 {
		t.Fatalf("challenge nonce length = %d, want 32", len(hsp.GetNonce()))
	}
	if hsp.GetProtocol() != testHandshakeProtocol {
		t.Fatalf("challenge protocol = %d, want %d", hsp.GetProtocol(), testHandshakeProtocol)
	}
	return hsp
}

func signedHandshake(hasher *hash.Hasher, challenge *network.HandshakePayload, clientID string, timestamp int64) *network.Msg {
	nonce := challenge.GetNonce()
	return &network.Msg{
		XType: network.Msg_handshake,
		From:  clientID,
		To:    "server",
		Payload: &network.Msg_Hsp{Hsp: &network.HandshakePayload{
			Enc:       hasher.SignHandshake(nonce, clientID, timestamp),
			Nonce:     append([]byte(nil), nonce...),
			ClientId:  clientID,
			Timestamp: timestamp,
			Protocol:  testHandshakeProtocol,
		}},
	}
}

func runHandshake(t *testing.T, h *Handler, respond func(*network.Conn, *network.HandshakePayload) *network.Msg) handshakeResult {
	t.Helper()
	sc, cc := handshakePipe(t)
	done := make(chan handshakeResult, 1)
	go func() {
		id, err := h.readHandshake(sc)
		done <- handshakeResult{id: id, err: err}
	}()
	challenge := readChallenge(t, cc)
	msg := respond(cc, challenge)
	if err := cc.WriteMessage(msg, time.Second); err != nil {
		t.Fatalf("write handshake response: %v", err)
	}
	select {
	case result := <-done:
		return result
	case <-time.After(2 * time.Second):
		t.Fatal("server handshake did not finish")
		return handshakeResult{}
	}
}

func TestHandshakeChallengeBindsIdentityAndTimestamp(t *testing.T) {
	hasher := hash.New("handshake-secret", 60)
	h := New(&global.Configure{Hasher: hasher})
	result := runHandshake(t, h, func(_ *network.Conn, challenge *network.HandshakePayload) *network.Msg {
		return signedHandshake(hasher, challenge, "client-1", time.Now().Unix())
	})
	if result.err != nil {
		t.Fatalf("valid handshake rejected: %v", result.err)
	}
	if result.id != "client-1" {
		t.Fatalf("handshake id = %q, want client-1", result.id)
	}
}

func TestHandshakeChallengeIsBoundToConnection(t *testing.T) {
	hasher := hash.New("handshake-secret", 60)
	h := New(&global.Configure{Hasher: hasher})
	scA, ccA := handshakePipe(t)
	scB, ccB := handshakePipe(t)
	doneA := make(chan handshakeResult, 1)
	doneB := make(chan handshakeResult, 1)
	go func() {
		id, err := h.readHandshake(scA)
		doneA <- handshakeResult{id: id, err: err}
	}()
	go func() {
		id, err := h.readHandshake(scB)
		doneB <- handshakeResult{id: id, err: err}
	}()
	challengeA := readChallenge(t, ccA)
	readChallenge(t, ccB)
	responseA := signedHandshake(hasher, challengeA, "client-1", time.Now().Unix())

	if err := ccB.WriteMessage(responseA, time.Second); err != nil {
		t.Fatalf("write response to wrong connection: %v", err)
	}
	if result := <-doneB; result.err != errInvalidHandshake {
		t.Fatalf("cross-connection response error = %v, want %v", result.err, errInvalidHandshake)
	}
	if err := ccA.WriteMessage(responseA, time.Second); err != nil {
		t.Fatalf("write response to issuing connection: %v", err)
	}
	if result := <-doneA; result.err != nil {
		t.Fatalf("issuing connection rejected its own response: %v", result.err)
	}
}

func TestHandshakeRejectsReplay(t *testing.T) {
	hasher := hash.New("handshake-secret", 60)
	h := New(&global.Configure{Hasher: hasher})
	var replay *network.Msg
	first := runHandshake(t, h, func(_ *network.Conn, challenge *network.HandshakePayload) *network.Msg {
		replay = signedHandshake(hasher, challenge, "client-1", time.Now().Unix())
		return replay
	})
	if first.err != nil {
		t.Fatalf("first handshake failed: %v", first.err)
	}
	second := runHandshake(t, h, func(_ *network.Conn, _ *network.HandshakePayload) *network.Msg {
		return replay
	})
	if second.err != errInvalidHandshake {
		t.Fatalf("replayed handshake error = %v, want %v", second.err, errInvalidHandshake)
	}
}

func TestHandshakeUsesPerClientSecret(t *testing.T) {
	globalSecret := "global-secret-1234567890"
	secret1 := "client-one-secret-1234"
	secret2 := "client-two-secret-1234"
	tests := []struct {
		name     string
		clientID string
		secret   string
		wantErr  bool
	}{
		{name: "own secret", clientID: "client-1", secret: secret1},
		{name: "global secret", clientID: "client-1", secret: globalSecret, wantErr: true},
		{name: "other client secret", clientID: "client-1", secret: secret2, wantErr: true},
		{name: "unknown client", clientID: "client-3", secret: secret1, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := New(&global.Configure{
				Hasher: hash.New(globalSecret, 60),
				ClientSecrets: map[string]string{
					"client-1": secret1,
					"client-2": secret2,
				},
			})
			hasher := hash.New(tt.secret, 60)
			result := runHandshake(t, h, func(_ *network.Conn, challenge *network.HandshakePayload) *network.Msg {
				return signedHandshake(hasher, challenge, tt.clientID, time.Now().Unix())
			})
			if tt.wantErr {
				if result.err != errInvalidHandshake {
					t.Fatalf("handshake error = %v, want %v", result.err, errInvalidHandshake)
				}
				return
			}
			if result.err != nil || result.id != tt.clientID {
				t.Fatalf("valid per-client handshake = %q, %v", result.id, result.err)
			}
		})
	}
}

func TestHandshakeRejectsInvalidResponses(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*network.Msg)
	}{
		{
			name: "legacy protocol",
			mutate: func(msg *network.Msg) {
				msg.GetHsp().Protocol = 0
				msg.GetHsp().Nonce = nil
				msg.GetHsp().ClientId = ""
				msg.GetHsp().Timestamp = 0
				msg.GetHsp().Enc = nil
			},
		},
		{
			name: "identity mismatch",
			mutate: func(msg *network.Msg) {
				msg.GetHsp().ClientId = "client-2"
			},
		},
		{
			name: "stale timestamp",
			mutate: func(msg *network.Msg) {
				msg.GetHsp().Timestamp = time.Now().Add(-10 * time.Minute).Unix()
			},
		},
		{
			name: "future timestamp",
			mutate: func(msg *network.Msg) {
				msg.GetHsp().Timestamp = time.Now().Add(10 * time.Minute).Unix()
			},
		},
		{
			name: "bad mac",
			mutate: func(msg *network.Msg) {
				msg.GetHsp().Enc[0] ^= 0xff
			},
		},
		{
			name: "unknown nonce",
			mutate: func(msg *network.Msg) {
				msg.GetHsp().Nonce = bytes.Repeat([]byte{0x42}, 32)
			},
		},
		{
			name: "empty identity",
			mutate: func(msg *network.Msg) {
				msg.From = ""
				msg.GetHsp().ClientId = ""
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hasher := hash.New("handshake-secret", 60)
			h := New(&global.Configure{Hasher: hasher})
			result := runHandshake(t, h, func(_ *network.Conn, challenge *network.HandshakePayload) *network.Msg {
				msg := signedHandshake(hasher, challenge, "client-1", time.Now().Unix())
				tt.mutate(msg)
				return msg
			})
			if result.err != errInvalidHandshake {
				t.Fatalf("handshake error = %v, want %v", result.err, errInvalidHandshake)
			}
		})
	}
}
