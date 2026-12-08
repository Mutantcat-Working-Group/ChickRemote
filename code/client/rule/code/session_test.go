package code

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"org.mutantcat.chickreomte/code/client/global"
	"org.mutantcat.chickreomte/code/network"
)

func TestWebsocketKeepaliveReadDeadline(t *testing.T) {
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		<-r.Context().Done()
	}))
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+server.URL[len("http"):], nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	stop := keepWebsocketAlive(conn, time.Hour, 40*time.Millisecond)
	defer stop()
	errCh := make(chan error, 1)
	go func() {
		_, _, err := conn.ReadMessage()
		errCh <- err
	}()
	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("websocket read did not time out")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("websocket read deadline was not enforced")
	}
}

func TestCodeLinkIDValidation(t *testing.T) {
	c := New(&global.Rule{Name: "code", Target: "remote", Type: "code-server"}, time.Second, time.Second)
	for _, id := range []string{"", "../escape", "a/b", "a\\b", "a b", strings.Repeat("a", 129)} {
		if _, err := c.NewLinkWithError(id, "remote", nil, nil); err == nil {
			t.Fatalf("unsafe link id %q accepted", id)
		}
	}
	if got := len(c.GetLinks()); got != 0 {
		t.Fatalf("unsafe ids created %d workspaces", got)
	}
	if _, err := c.NewLinkWithError(strings.Repeat("a", 128), "remote", nil, nil); err != nil {
		t.Fatalf("safe link id rejected: %v", err)
	}
}

func TestWorkspaceWorkdirIsolation(t *testing.T) {
	first := workspaceWorkdir("/data", "code", "first")
	second := workspaceWorkdir("/data", "code", "second")
	if first == second {
		t.Fatal("workspaces share a code-server user-data-dir")
	}
	if want := filepath.Join("/data", "code", "first"); first != want {
		t.Fatalf("workdir = %q, want %q", first, want)
	}
}

func TestCodeWorkspaceCapacityAndIdleCleanup(t *testing.T) {
	c := New(&global.Rule{Name: "code", Target: "remote", Type: "code-server"}, time.Second, time.Second)
	c.maxLinks = 1
	first, err := c.NewLinkWithError("first", "remote", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.NewLinkWithError("second", "remote", nil, nil); err == nil {
		t.Fatal("workspace accepted beyond maxLinks")
	}
	atomic.StoreInt64(&first.lastActivity, time.Now().Add(-2*c.idleTimeout).UnixNano())
	c.closeIdle(time.Now())
	if got := len(c.GetLinks()); got != 0 {
		t.Fatalf("idle workspace count = %d, want 0", got)
	}
}

func TestCodeIdleCleanupKeepsActiveWorkspace(t *testing.T) {
	c := New(&global.Rule{Name: "code", Target: "remote", Type: "code-server"}, time.Second, time.Second)
	ws, err := c.NewLinkWithError("active", "remote", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	ws.touch()
	c.closeIdle(time.Now())
	if got := len(c.GetLinks()); got != 1 {
		t.Fatalf("active workspace count = %d, want 1", got)
	}
	ws.Close(false)
	if got := len(c.GetLinks()); got != 0 {
		t.Fatalf("closed workspace count = %d, want 0", got)
	}
}

func TestRequestErrorStatusMapping(t *testing.T) {
	if got := requestErrorStatus(errRequestBodyTooLarge); got != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize status = %d, want 413", got)
	}
	if got := requestErrorStatus(context.Canceled); got != http.StatusRequestTimeout {
		t.Fatalf("canceled status = %d, want 408", got)
	}
	if got := requestErrorStatus(errors.New("transport")); got != http.StatusBadGateway {
		t.Fatalf("transport status = %d, want 502", got)
	}
}

func TestOnResponseHonorsCancellation(t *testing.T) {
	ws := &Workspace{
		parent:    &Code{readTimeout: time.Hour},
		onMessage: map[uint64]chan *network.Msg{1: make(chan *network.Msg)},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := ws.onResponseContext(ctx, 1); got != nil {
		t.Fatalf("canceled response = %v", got)
	}
}

func TestWorkspaceHTTPClientAndWebsocketTimeouts(t *testing.T) {
	client := newCodeHTTPClient("/tmp/code-server.sock")
	if client.Timeout <= 0 {
		t.Fatal("HTTP client has no overall timeout")
	}
	transport, ok := client.Transport.(*http.Transport)
	if !ok || transport.ResponseHeaderTimeout <= 0 || transport.DialContext == nil {
		t.Fatalf("HTTP transport is missing bounded dial/header timeouts: %#v", client.Transport)
	}
	dialer := newCodeWebsocketDialer("/tmp/code-server.sock")
	if dialer.HandshakeTimeout <= 0 || dialer.NetDialContext == nil {
		t.Fatalf("websocket dialer is missing timeouts: %#v", dialer)
	}
}

func TestCodeRequestBodyLimit(t *testing.T) {
	if err := checkRequestBodySize(maxCodeRequestBody + 1); !errors.Is(err, errRequestBodyTooLarge) {
		t.Fatalf("oversize body error = %v", err)
	}
	if err := checkRequestBodySize(maxCodeRequestBody); err != nil {
		t.Fatalf("body at limit rejected: %v", err)
	}
}

func TestSplitRequestBodyUsesSafeFragments(t *testing.T) {
	body := make([]byte, maxCodeFragmentSize+1)
	parts := splitBody(body)
	if len(parts) != 2 || len(parts[0]) != maxCodeFragmentSize || len(parts[1]) != 1 {
		t.Fatalf("unexpected fragment sizes: %v", []int{len(parts[0]), len(parts[1])})
	}
	for _, part := range parts {
		if len(part) > maxCodeFragmentSize {
			t.Fatalf("fragment too large: %d", len(part))
		}
	}
}
