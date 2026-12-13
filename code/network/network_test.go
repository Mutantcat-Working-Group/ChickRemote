package network

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"net"
	"testing"
	"time"

	"org.mutantcat.chickreomte/code/network/encoding/gzip"
	"org.mutantcat.chickreomte/code/network/encoding/proto"
)

func TestCompressedMessage(t *testing.T) {
	cp, err := gzip.New()
	if err != nil {
		t.Fatal(err)
	}
	c := &Conn{codec: proto.New(), compressor: cp}
	data, err := c.serialize(&Msg{From: "sender"})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := c.unserialize(data)
	if err != nil {
		t.Fatal(err)
	}
	if msg.GetFrom() != "sender" {
		t.Fatal(msg)
	}
}

func TestPartialFrameTimeoutIsPermanent(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	c := NewConn(a)
	defer c.Close()

	header := make([]byte, 6)
	binary.BigEndian.PutUint16(header[:2], 4)
	binary.BigEndian.PutUint32(header[2:], crc32.ChecksumIEEE([]byte("body")))
	done := make(chan error, 1)
	go func() {
		_, err := b.Write(append(header, 'b'))
		done <- err
	}()
	if _, _, err := c.ReadMessage(20 * time.Millisecond); !errors.Is(err, ErrIncompleteFrame) {
		t.Fatalf("expected incomplete frame error, got %v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestIdleTimeoutBeforeFrameCanBeRetried(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	c := NewConn(a)
	defer c.Close()
	if _, _, err := c.ReadMessage(10 * time.Millisecond); err == nil || errors.Is(err, ErrIncompleteFrame) {
		t.Fatalf("expected retryable idle timeout, got %v", err)
	}
}

func TestWriteAfterClose(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	c := NewConn(a)
	c.Close()
	if err := c.WriteMessage(&Msg{}, time.Second); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("expected closed error, got %v", err)
	}
}
