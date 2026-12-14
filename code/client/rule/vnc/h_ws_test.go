package vnc

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type serialTestConn struct {
	active int32
	max    int32
	delay  time.Duration
}

func (c *serialTestConn) SetWriteDeadline(time.Time) error { return nil }

func (c *serialTestConn) ReadMessage() (int, []byte, error) { return 0, nil, nil }

func (c *serialTestConn) WriteMessage(int, []byte) error {
	active := atomic.AddInt32(&c.active, 1)
	if active > atomic.LoadInt32(&c.max) {
		atomic.StoreInt32(&c.max, active)
	}
	time.Sleep(c.delay)
	atomic.AddInt32(&c.active, -1)
	return nil
}

func TestWSWriterSerializesConcurrentWrites(t *testing.T) {
	conn := &serialTestConn{delay: 10 * time.Millisecond}
	writer := &wsWriter{conn: conn}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := writer.write(2, []byte("frame")); err != nil {
				t.Errorf("write: %v", err)
			}
		}()
	}
	wg.Wait()
	if got := atomic.LoadInt32(&conn.max); got != 1 {
		t.Fatalf("concurrent websocket writes: max active writers = %d", got)
	}
}
