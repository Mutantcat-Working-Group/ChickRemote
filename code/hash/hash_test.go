package hash

import (
	"crypto/hmac"
	"crypto/sha512"
	"encoding/binary"
	"testing"
)

func TestSignHandshake(t *testing.T) {
	secret := "handshake-secret"
	nonce := []byte{0, 1, 2, 3, 0xff}
	clientID := "client-α"
	timestamp := int64(1_700_000_123)

	h := hmac.New(sha512.New, []byte(secret))
	writePart := func(data []byte) {
		var size [4]byte
		binary.BigEndian.PutUint32(size[:], uint32(len(data)))
		h.Write(size[:])
		h.Write(data)
	}
	writePart(nonce)
	writePart([]byte(clientID))
	var ts [8]byte
	binary.BigEndian.PutUint64(ts[:], uint64(timestamp))
	h.Write(ts[:])
	want := h.Sum(nil)

	got := New(secret, 60).SignHandshake(nonce, clientID, timestamp)
	if !hmac.Equal(got, want) {
		t.Fatalf("SignHandshake() = %x, want %x", got, want)
	}
}

func TestVerifyHandshake(t *testing.T) {
	h := New("handshake-secret", 60)
	nonce := []byte("challenge")
	clientID := "client-1"
	timestamp := int64(1_700_000_123)
	mac := h.SignHandshake(nonce, clientID, timestamp)

	tests := []struct {
		name      string
		nonce     []byte
		clientID  string
		timestamp int64
		mac       []byte
		want      bool
	}{
		{name: "valid", nonce: nonce, clientID: clientID, timestamp: timestamp, mac: mac, want: true},
		{name: "wrong nonce", nonce: []byte("other"), clientID: clientID, timestamp: timestamp, mac: mac, want: false},
		{name: "wrong id", nonce: nonce, clientID: "client-2", timestamp: timestamp, mac: mac, want: false},
		{name: "wrong timestamp", nonce: nonce, clientID: clientID, timestamp: timestamp + 1, mac: mac, want: false},
		{name: "short mac", nonce: nonce, clientID: clientID, timestamp: timestamp, mac: mac[:10], want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := h.VerifyHandshake(tt.nonce, tt.clientID, tt.timestamp, tt.mac); got != tt.want {
				t.Fatalf("VerifyHandshake() = %v, want %v", got, tt.want)
			}
		})
	}
}
