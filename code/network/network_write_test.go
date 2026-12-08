package network

import (
	"errors"
	"net"
	"sync"
	"testing"
	"time"
)

func TestWriteMessageTimesOutAndClosesConnection(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	c := NewConn(a)
	defer c.Close()

	start := time.Now()
	err := c.WriteMessage(&Msg{From: "sender"}, 40*time.Millisecond)
	if !errors.Is(err, errTimeout) {
		t.Fatalf("WriteMessage error = %v, want %v", err, errTimeout)
	}
	if elapsed := time.Since(start); elapsed < 30*time.Millisecond {
		t.Fatalf("WriteMessage returned before the write deadline: %v", elapsed)
	}
	select {
	case <-c.ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("write timeout did not close the connection")
	}
}

type failingWriteConn struct {
	closed chan struct{}
	once   sync.Once
}

func (c *failingWriteConn) Read([]byte) (int, error) {
	<-c.closed
	return 0, net.ErrClosed
}

func (c *failingWriteConn) Write([]byte) (int, error) {
	return 0, errors.New("injected write failure")
}

func (c *failingWriteConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

func (c *failingWriteConn) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (c *failingWriteConn) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (c *failingWriteConn) SetDeadline(time.Time) error      { return nil }
func (c *failingWriteConn) SetReadDeadline(time.Time) error  { return nil }
func (c *failingWriteConn) SetWriteDeadline(time.Time) error { return nil }

func TestWriteFailureIsReturnedAndClosesConnection(t *testing.T) {
	raw := &failingWriteConn{closed: make(chan struct{})}
	c := NewConn(raw)
	defer c.Close()

	err := c.WriteMessage(&Msg{From: "sender"}, time.Second)
	if err == nil || err.Error() != "injected write failure" {
		t.Fatalf("WriteMessage error = %v, want injected write failure", err)
	}
	select {
	case <-c.ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("write failure did not close the connection")
	}
}
