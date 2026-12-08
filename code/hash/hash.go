package hash

import (
	"crypto/hmac"
	"crypto/sha512"
	"encoding/binary"
	"hash"
	"math"
	"sync"
	"time"
)

// Hasher hasher for handshake
type Hasher struct {
	sync.Mutex
	period uint
	h      hash.Hash
}

// New create hasher
func New(secret string, period uint) *Hasher {
	if period == 0 {
		period = 30
	}
	return &Hasher{
		period: period,
		h:      hmac.New(sha512.New, []byte(secret)),
	}
}

// Hash hash func
func (h *Hasher) Hash() []byte {
	now := time.Now()
	i := math.Floor(float64(now.Unix()) / float64(h.period))
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(i))
	h.Lock()
	defer h.Unlock()
	h.h.Reset()
	h.h.Write(buf[:])
	ret := h.h.Sum(nil)
	return ret
}

// SignHandshake signs a server challenge together with the authenticated
// client identity and timestamp. Length prefixes keep the encoding
// unambiguous even when identities or nonces contain arbitrary bytes.
func (h *Hasher) SignHandshake(nonce []byte, clientID string, timestamp int64) []byte {
	h.Lock()
	defer h.Unlock()
	h.h.Reset()
	writeHandshakePart(h.h, nonce)
	writeHandshakePart(h.h, []byte(clientID))
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(timestamp))
	h.h.Write(buf[:])
	return h.h.Sum(nil)
}

// VerifyHandshake verifies a handshake MAC in constant time.
func (h *Hasher) VerifyHandshake(nonce []byte, clientID string, timestamp int64, mac []byte) bool {
	want := h.SignHandshake(nonce, clientID, timestamp)
	return hmac.Equal(want, mac)
}

func writeHandshakePart(h hash.Hash, data []byte) {
	var size [4]byte
	binary.BigEndian.PutUint32(size[:], uint32(len(data)))
	h.Write(size[:])
	h.Write(data)
}
