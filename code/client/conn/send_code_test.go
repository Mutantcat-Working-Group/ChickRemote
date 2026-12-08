package conn

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"org.mutantcat.chickreomte/code/client/global"
	"org.mutantcat.chickreomte/code/network"
)

func newSendTestConn(timeout time.Duration) (*Conn, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	return &Conn{
		cfg:          &global.Configure{ID: "client-1", WriteTimeout: timeout},
		ctx:          ctx,
		cancel:       cancel,
		write:        make(chan *network.Msg, 16),
		read:         make(map[string]chan *network.Msg),
		drop:         make(map[string]time.Time),
		unknownRead:  make(chan *network.Msg, 1),
		onDisconnect: make(chan string, 1),
	}, cancel
}

func TestSendCodeRequestWithErrorTimesOut(t *testing.T) {
	c, cancel := newSendTestConn(20 * time.Millisecond)
	defer cancel()
	c.write = make(chan *network.Msg)

	if _, err := c.SendCodeRequestWithError("server", "link-1", 1,
		http.MethodGet, "/", nil, nil); err == nil {
		t.Fatal("expected queue timeout error")
	}
}

func TestSendCodeRequestWithErrorRejectsOversizeBody(t *testing.T) {
	c, cancel := newSendTestConn(time.Second)
	defer cancel()
	body := make([]byte, 70*1024)

	if _, err := c.SendCodeRequestWithError("server", "link-1", 1,
		http.MethodPost, "/", body, nil); err == nil {
		t.Fatal("expected oversized request error")
	}
	select {
	case <-c.write:
		t.Fatal("oversized request was queued")
	default:
	}
}

func TestSendCodeRequestFragmentPreservesMetadata(t *testing.T) {
	clientRaw, serverRaw := net.Pipe()
	defer serverRaw.Close()
	c, cancel := newSendTestConn(time.Second)
	defer cancel()
	c.conn = network.NewConn(clientRaw)
	defer c.conn.Close()
	go c.loopWrite()

	server := network.NewConn(serverRaw)
	defer server.Close()
	type readResult struct {
		msg *network.Msg
		err error
	}
	done := make(chan readResult, 1)
	go func() {
		msg, _, err := server.ReadMessage(time.Second)
		done <- readResult{msg: msg, err: err}
	}()

	header := http.Header{"X-Test": []string{"value"}}
	n, err := c.SendCodeRequestFragment("server", "link-1", 7,
		http.MethodPost, "/upload?q=1", []byte("fragment"), header, 2, 5)
	if err != nil {
		t.Fatalf("SendCodeRequestFragment: %v", err)
	}
	if n == 0 {
		t.Fatal("SendCodeRequestFragment returned zero bytes on success")
	}
	result := <-done
	if result.err != nil {
		t.Fatalf("read fragment: %v", result.err)
	}
	req := result.msg.GetCsreq()
	if req == nil {
		t.Fatal("fragment has no code request payload")
	}
	if req.GetBodyIndex() != 2 || req.GetBodyTotal() != 5 {
		t.Fatalf("fragment index/total = %d/%d, want 2/5", req.GetBodyIndex(), req.GetBodyTotal())
	}
	if req.GetMethod() != http.MethodPost || req.GetUri() != "/upload?q=1" {
		t.Fatalf("fragment metadata = %s %s", req.GetMethod(), req.GetUri())
	}
	if got := req.GetHeader()["X-Test"].GetValues(); len(got) != 1 || got[0] != "value" {
		t.Fatalf("fragment header = %v", req.GetHeader())
	}
	if string(req.GetBody()) != "fragment" {
		t.Fatalf("fragment body = %q", req.GetBody())
	}
}

func TestSendCodeRequestWithErrorPropagatesWriteTimeout(t *testing.T) {
	clientRaw, serverRaw := net.Pipe()
	defer serverRaw.Close()
	c, cancel := newSendTestConn(40 * time.Millisecond)
	defer cancel()
	c.conn = network.NewConn(clientRaw)
	defer c.conn.Close()
	go c.loopWrite()

	if _, err := c.SendCodeRequestWithError("server", "link-1", 1,
		http.MethodGet, "/", nil, nil); err == nil {
		t.Fatal("expected network write timeout error")
	}
}
