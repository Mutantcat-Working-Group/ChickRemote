package handler

import (
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"org.mutantcat.chickreomte/code/network"
	"org.mutantcat.chickreomte/code/server/global"
)

type recordedConn struct {
	writes chan []byte
	closed chan struct{}
	once   sync.Once
}

func newRecordedConn() *recordedConn {
	return &recordedConn{
		writes: make(chan []byte, 16),
		closed: make(chan struct{}),
	}
}

func (c *recordedConn) Read([]byte) (int, error) {
	<-c.closed
	return 0, io.EOF
}

func (c *recordedConn) Write(data []byte) (int, error) {
	copyOfData := append([]byte(nil), data...)
	select {
	case c.writes <- copyOfData:
	case <-c.closed:
		return 0, net.ErrClosed
	}
	return len(data), nil
}

func (c *recordedConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return nil
}

func (c *recordedConn) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (c *recordedConn) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (c *recordedConn) SetDeadline(time.Time) error      { return nil }
func (c *recordedConn) SetReadDeadline(time.Time) error  { return nil }
func (c *recordedConn) SetWriteDeadline(time.Time) error { return nil }

func newHandlerClient(t *testing.T, h *Handler, id string) (*client, *recordedConn) {
	t.Helper()
	rc := newRecordedConn()
	cli := h.clis.new(id, network.NewConn(rc))
	t.Cleanup(func() { cli.conn.Close() })
	return cli, rc
}

func newLinkHandler(t *testing.T) (*Handler, *client, *client, *recordedConn) {
	t.Helper()
	h := New(&global.Configure{ReadTimeout: time.Second, WriteTimeout: time.Second})
	a, _ := newHandlerClient(t, h, "a")
	b, bConn := newHandlerClient(t, h, "b")
	if err := h.addLink("link", "link-1", network.ConnectRequest_tcp, a, b); err != nil {
		t.Fatalf("addLink: %v", err)
	}
	return h, a, b, bConn
}

func TestReplyConnectErrorSendsFailure(t *testing.T) {
	serverRaw, clientRaw := net.Pipe()
	h := New(&global.Configure{WriteTimeout: time.Second})
	cli := h.clis.new("a", network.NewConn(serverRaw))
	reader := network.NewConn(clientRaw)
	t.Cleanup(func() {
		cli.conn.Close()
		reader.Close()
	})
	go h.replyConnectError(cli, &network.Msg{
		XType: network.Msg_connect_req, From: "a", To: "missing", LinkId: "link-1",
	}, errClientNotFound)
	msg, _, err := reader.ReadMessage(time.Second)
	if err != nil {
		t.Fatalf("read connect error: %v", err)
	}
	if msg.GetXType() != network.Msg_connect_rep || msg.GetLinkId() != "link-1" {
		t.Fatalf("unexpected reply: %v", msg)
	}
	if rep := msg.GetCrep(); rep == nil || rep.GetOk() || rep.GetMsg() == "" {
		t.Fatalf("unexpected connect response: %v", rep)
	}
}

func TestGetClientDoesNotFallBackToGlobalLookup(t *testing.T) {
	h, a, b, _ := newLinkHandler(t)
	c, _ := newHandlerClient(t, h, "c")

	if got := h.getClient("missing", c.id); got != nil {
		t.Fatalf("unknown link resolved to %s", got.id)
	}
	if got := h.getClient("link-1", "c"); got != nil {
		t.Fatalf("non-endpoint resolved to %s", got.id)
	}
	if got := h.getClient("link-1", "a"); got != a {
		t.Fatalf("first endpoint = %v, want a", got)
	}
	if got := h.getClient("link-1", "b"); got != b {
		t.Fatalf("second endpoint = %v, want b", got)
	}
}

func TestOnMessageForwardsOnlyBetweenLinkEndpoints(t *testing.T) {
	h, a, _, bConn := newLinkHandler(t)
	msg := &network.Msg{
		XType:  network.Msg_forward,
		From:   "a",
		To:     "b",
		LinkId: "link-1",
		Payload: &network.Msg_XData{
			XData: &network.Data{Data: []byte("payload")},
		},
	}
	if err := h.onMessage(a, a.conn, msg, 7); err != nil {
		t.Fatalf("valid forward rejected: %v", err)
	}
	select {
	case <-bConn.writes:
	case <-time.After(time.Second):
		t.Fatal("valid forward was not written")
	}
	if msg.GetFrom() != "a" || msg.GetTo() != "b" {
		t.Fatalf("forward endpoints rewritten to %q -> %q", msg.GetFrom(), msg.GetTo())
	}
}

func TestOnMessageRejectsLinkViolations(t *testing.T) {
	tests := []struct {
		name   string
		linkID string
		from   string
		to     string
		actual *client
	}{
		{name: "unknown link", linkID: "missing", from: "a", to: "b", actual: nil},
		{name: "wrong destination", linkID: "link-1", from: "a", to: "c", actual: nil},
		{name: "spoofed source", linkID: "link-1", from: "a", to: "b", actual: nil},
		{name: "empty source", linkID: "link-1", from: "", to: "b", actual: nil},
		{name: "empty destination", linkID: "link-1", from: "a", to: "", actual: nil},
		{name: "empty link", linkID: "", from: "a", to: "b", actual: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, a, b, bConn := newLinkHandler(t)
			c, _ := newHandlerClient(t, h, "c")
			actual := a
			if tt.name == "spoofed source" {
				actual = c
			}
			msg := &network.Msg{XType: network.Msg_forward, From: tt.from, To: tt.to, LinkId: tt.linkID}
			if err := h.onMessage(actual, actual.conn, msg, 0); err == nil {
				t.Fatal("invalid link message was accepted")
			}
			select {
			case <-bConn.writes:
				t.Fatal("invalid link message was forwarded")
			default:
			}
			_ = b
		})
	}
}

func TestConnectRequestRejectsUnsupportedType(t *testing.T) {
	h := New(&global.Configure{ReadTimeout: time.Second, WriteTimeout: time.Second})
	a, _ := newHandlerClient(t, h, "a")
	_, bConn := newHandlerClient(t, h, "b")
	msg := &network.Msg{
		XType:  network.Msg_connect_req,
		From:   "a",
		To:     "b",
		LinkId: "unsupported",
		Payload: &network.Msg_Creq{Creq: &network.ConnectRequest{
			Name:  "unsupported",
			XType: network.ConnectRequest_tcp,
		}},
	}
	if err := h.onMessage(a, a.conn, msg, 0); !errors.Is(err, errInvalidLink) {
		t.Fatalf("unsupported connect request = %v", err)
	}
	if h.getClient("unsupported", "a") != nil {
		t.Fatal("unsupported request left a link behind")
	}
	select {
	case <-bConn.writes:
		t.Fatal("unsupported request was forwarded")
	default:
	}
}

func TestFailedConnectResponseRemovesLink(t *testing.T) {
	h, a, b, bConn := newLinkHandler(t)
	msg := &network.Msg{
		XType:  network.Msg_connect_rep,
		From:   "a",
		To:     "b",
		LinkId: "link-1",
		Payload: &network.Msg_Crep{Crep: &network.ConnectResponse{
			Ok: false, Msg: "connect failed",
		}},
	}
	if err := h.onMessage(a, a.conn, msg, 0); err != nil {
		t.Fatalf("failed connect response rejected: %v", err)
	}
	if h.getClient("link-1", "a") != nil || h.getClient("link-1", "b") != nil {
		t.Fatal("failed connect response left the link registered")
	}
	for _, cli := range []*client{a, b} {
		for _, id := range cli.getLinks() {
			if id == "link-1" {
				t.Fatalf("client %s retained failed link", cli.id)
			}
		}
	}
	select {
	case <-bConn.writes:
	case <-time.After(time.Second):
		t.Fatal("failed connect response was not forwarded")
	}
}

func TestAddLinkValidatesLinkID(t *testing.T) {
	tests := []struct {
		name    string
		linkID  string
		wantErr bool
	}{
		{name: "simple", linkID: "a"},
		{name: "existing punctuation", linkID: "Link_01-test"},
		{name: "maximum length", linkID: strings.Repeat("a", 128)},
		{name: "empty", linkID: "", wantErr: true},
		{name: "parent traversal", linkID: "../../x", wantErr: true},
		{name: "windows traversal", linkID: `..\x`, wantErr: true},
		{name: "slash", linkID: "a/b", wantErr: true},
		{name: "dot", linkID: "a.b", wantErr: true},
		{name: "control", linkID: "a\x00b", wantErr: true},
		{name: "too long", linkID: strings.Repeat("a", 129), wantErr: true},
		{name: "unicode", linkID: "链接", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := New(&global.Configure{ReadTimeout: time.Second, WriteTimeout: time.Second})
			a, _ := newHandlerClient(t, h, "a")
			b, _ := newHandlerClient(t, h, "b")
			err := h.addLink("test", tt.linkID, network.ConnectRequest_tcp, a, b)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("unsafe link ID %q was accepted", tt.linkID)
				}
				if h.getClient(tt.linkID, "a") != nil || h.getClient(tt.linkID, "b") != nil {
					t.Fatalf("unsafe link ID %q left a registered link", tt.linkID)
				}
				return
			}
			if err != nil {
				t.Fatalf("safe link ID %q rejected: %v", tt.linkID, err)
			}
			if h.getClient(tt.linkID, "b") != b {
				t.Fatalf("safe link ID %q was not registered", tt.linkID)
			}
		})
	}
}

func TestAddLinkRejectsConflictingID(t *testing.T) {
	h, a, b, _ := newLinkHandler(t)
	c, _ := newHandlerClient(t, h, "c")
	if err := h.addLink("other", "link-1", network.ConnectRequest_tcp, a, c); err == nil {
		t.Fatal("conflicting link id was accepted")
	}
	if got := h.getClient("link-1", "b"); got != b {
		t.Fatal("conflicting link replaced the existing endpoint")
	}
	if got := h.getClient("link-1", "c"); got != nil {
		t.Fatal("conflicting link attached an unauthorized endpoint")
	}
}

func TestConnectRequestEnforcesACL(t *testing.T) {
	newConfig := func() *global.Configure {
		return &global.Configure{
			ReadTimeout:    time.Second,
			WriteTimeout:   time.Second,
			AllowedTargets: map[string][]string{"a": {"b"}},
		}
	}
	t.Run("forbidden target", func(t *testing.T) {
		h := New(newConfig())
		a, _ := newHandlerClient(t, h, "a")
		newHandlerClient(t, h, "b")
		newHandlerClient(t, h, "c")
		msg := &network.Msg{
			XType: network.Msg_connect_req, From: "a", To: "c", LinkId: "forbidden-link",
			Payload: &network.Msg_Creq{Creq: &network.ConnectRequest{
				Name: "test", XType: network.ConnectRequest_shell,
			}},
		}
		if err := h.onMessage(a, a.conn, msg, 0); err != errTargetForbidden {
			t.Fatalf("ACL error = %v, want %v", err, errTargetForbidden)
		}
		if h.getClient("forbidden-link", "a") != nil {
			t.Fatal("forbidden connect request left a link behind")
		}
	})
	t.Run("allowed target", func(t *testing.T) {
		h := New(newConfig())
		a, _ := newHandlerClient(t, h, "a")
		b, bConn := newHandlerClient(t, h, "b")
		msg := &network.Msg{
			XType: network.Msg_connect_req, From: "a", To: "b", LinkId: "allowed-link",
			Payload: &network.Msg_Creq{Creq: &network.ConnectRequest{
				Name: "test", XType: network.ConnectRequest_shell,
			}},
		}
		if err := h.onMessage(a, a.conn, msg, 0); err != nil {
			t.Fatalf("allowed connect request rejected: %v", err)
		}
		if h.getClient("allowed-link", "b") != b {
			t.Fatal("allowed connect request did not create the link")
		}
		select {
		case <-bConn.writes:
		case <-time.After(time.Second):
			t.Fatal("allowed connect request was not forwarded")
		}
	})
	t.Run("unconfigured client defaults to allow", func(t *testing.T) {
		h := New(newConfig())
		c, _ := newHandlerClient(t, h, "c")
		b, _ := newHandlerClient(t, h, "b")
		msg := &network.Msg{
			XType: network.Msg_connect_req, From: "c", To: "b", LinkId: "default-link",
			Payload: &network.Msg_Creq{Creq: &network.ConnectRequest{
				Name: "test", XType: network.ConnectRequest_shell,
			}},
		}
		if err := h.onMessage(c, c.conn, msg, 0); err != nil {
			t.Fatalf("unconfigured client was rejected: %v", err)
		}
		if h.getClient("default-link", "b") != b {
			t.Fatal("unconfigured client did not get a link")
		}
	})
}

func TestConnectRequestRejectsUnknownTarget(t *testing.T) {
	h := New(&global.Configure{ReadTimeout: time.Second, WriteTimeout: time.Second})
	a, _ := newHandlerClient(t, h, "a")
	msg := &network.Msg{
		XType:  network.Msg_connect_req,
		From:   "a",
		To:     "missing",
		LinkId: "new-link",
		Payload: &network.Msg_Creq{Creq: &network.ConnectRequest{
			Name: "test", XType: network.ConnectRequest_shell,
		}},
	}
	if err := h.onMessage(a, a.conn, msg, 0); err == nil {
		t.Fatal("connect request to unknown target was accepted")
	}
	if h.getClient("new-link", "a") != nil {
		t.Fatal("failed connect request left a link behind")
	}
}
