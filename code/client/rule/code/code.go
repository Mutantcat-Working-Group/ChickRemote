package code

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lwch/logging"
	"github.com/lwch/runtime"
	"org.mutantcat.chickreomte/code/client/conn"
	"org.mutantcat.chickreomte/code/client/global"
	"org.mutantcat.chickreomte/code/client/rule"
	"org.mutantcat.chickreomte/code/network"
	"org.mutantcat.chickreomte/code/utils"
)

const (
	// DefaultMaxCodeLinks bounds simultaneous code-server workspaces.
	DefaultMaxCodeLinks = 16
	// CodeSessionIdleTTL bounds how long an unused workspace is retained.
	CodeSessionIdleTTL = 30 * time.Minute
)

var errTooManyWorkspaces = errors.New("maximum code-server link count reached")

// Code code-server handler
type Code struct {
	sync.RWMutex
	Name         string
	cfg          *global.Rule
	workspace    map[string]*Workspace
	readTimeout  time.Duration
	writeTimeout time.Duration
	idleTimeout  time.Duration
	maxLinks     int
	manager      *rule.Mgr
}

// New new code-server handler
func New(cfg *global.Rule, readTimeout, writeTimeout time.Duration) *Code {
	return &Code{
		Name:         cfg.Name,
		cfg:          cfg,
		workspace:    make(map[string]*Workspace),
		readTimeout:  readTimeout,
		writeTimeout: writeTimeout,
		idleTimeout:  CodeSessionIdleTTL,
		maxLinks:     DefaultMaxCodeLinks,
	}
}

// GetName get code-server rule name
func (code *Code) GetName() string {
	return code.Name
}

// GetTypeName get code-server rule type name
func (code *Code) GetTypeName() string {
	return "code-server"
}

// GetPort get listen port
func (code *Code) GetPort() uint16 {
	return code.cfg.LocalPort
}

// GetTarget get target of this rule
func (code *Code) GetTarget() string {
	return code.cfg.Target
}

// GetLinks get code-server links
func (code *Code) GetLinks() []rule.Link {
	code.RLock()
	ret := make([]rule.Link, 0, len(code.workspace))
	for _, link := range code.workspace {
		ret = append(ret, link)
	}
	code.RUnlock()
	return ret
}

// GetRemote get remote target name
func (code *Code) GetRemote() string {
	return code.cfg.Target
}

// IsDynamic reports whether this rule was created by a remote request.
func (code *Code) IsDynamic() bool {
	return code.cfg != nil && !code.cfg.Configured
}

// SetManager attaches the lifecycle manager.
func (code *Code) SetManager(mgr *rule.Mgr) {
	code.Lock()
	code.manager = mgr
	code.Unlock()
}

// NewLink new link
func (code *Code) NewLink(id, remote string, localConn net.Conn, remoteConn *conn.Conn) rule.Link {
	workspace, err := code.NewLinkWithError(id, remote, localConn, remoteConn)
	if err != nil {
		return nil
	}
	return workspace
}

func validWorkspaceID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return true
}

// NewLinkWithError creates a link while enforcing the per-rule limit.
func (code *Code) NewLinkWithError(id, remote string, localConn net.Conn, remoteConn *conn.Conn) (*Workspace, error) {
	if !validWorkspaceID(id) {
		return nil, errors.New("invalid code-server link id")
	}
	code.Lock()
	if len(code.workspace) >= code.maxLinks {
		code.Unlock()
		return nil, errTooManyWorkspaces
	}
	if _, exists := code.workspace[id]; exists {
		code.Unlock()
		return nil, errors.New("duplicate code-server link id")
	}
	if remoteConn != nil {
		remoteConn.AddLink(id)
	}
	ws := newWorkspace(code, id, code.cfg.Name, remote, remoteConn)
	code.workspace[ws.id] = ws
	manager := code.manager
	code.Unlock()
	if manager != nil {
		manager.LinkAdded(code)
	}
	return ws, nil
}

// OnDisconnect on disconnect message
func (code *Code) OnDisconnect(id string) {
	code.RLock()
	workspace := code.workspace[id]
	code.RUnlock()
	if workspace != nil {
		workspace.Close(false)
	}
}

// Handle handle code-server
func (code *Code) Handle(c *conn.Conn) {
	defer func() {
		if err := recover(); err != nil {
			logging.Error("close code-server: %s, err=%v", code.Name, err)
		}
	}()
	if code.cfg.LocalAddr == "" {
		code.cfg.LocalAddr = "127.0.0.1"
	}
	if code.cfg.LocalPort == 0 {
		code.cfg.LocalPort = global.GeneratePort()
		logging.Info("generate port for %s: %d", code.Name, code.cfg.LocalPort)
	}
	stop := make(chan struct{})
	defer close(stop)
	go code.watchIdle(stop)
	svr := utils.HTTPServer(net.JoinHostPort(code.cfg.LocalAddr, fmt.Sprint(code.cfg.LocalPort)), code.handler(c))
	runtime.Assert(svr.ListenAndServe())
}

func (code *Code) handler(c *conn.Conn) http.Handler {
	if code.cfg.LocalAddr == "" {
		code.cfg.LocalAddr = "127.0.0.1"
	}
	pf := func(cb func(*conn.Conn, http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			cb(c, w, r)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/new", pf(code.New))
	mux.HandleFunc("/info", code.Info)
	mux.HandleFunc("/forward/", pf(code.Forward))
	mux.HandleFunc("/", pf(code.Render))
	guard := utils.NewWebGuard(code.cfg.Token, code.cfg.LocalAddr, code.cfg.LocalPort, code.cfg.AllowedHosts)
	return guard(mux)
}

func (code *Code) watchIdle(stop <-chan struct{}) {
	interval := code.idleTimeout / 2
	if interval <= 0 || interval > time.Minute {
		interval = time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case now := <-ticker.C:
			code.closeIdle(now)
		}
	}
}

func (code *Code) closeIdle(now time.Time) {
	var expired []*Workspace
	code.RLock()
	for _, ws := range code.workspace {
		last := time.Unix(0, atomic.LoadInt64(&ws.lastActivity))
		if now.Sub(last) >= code.idleTimeout {
			expired = append(expired, ws)
		}
	}
	code.RUnlock()
	for _, ws := range expired {
		ws.Close(true)
	}
}

func (code *Code) remove(id string) {
	code.Lock()
	delete(code.workspace, id)
	manager := code.manager
	code.Unlock()
	if manager != nil {
		manager.LinkClosed(code)
	}
}

func (code *Code) new(ctx context.Context, conn *conn.Conn) (string, error) {
	id, err := runtime.UUID(16, "0123456789abcdef")
	if err != nil {
		logging.Error("failed to generate link_id for code-server: %s, err=%v",
			code.Name, err)
		return "", err
	}
	link, err := code.NewLinkWithError(id, code.cfg.Target, nil, conn)
	if err != nil {
		return "", err
	}
	ready := false
	defer func() {
		if !ready {
			link.Close(true)
		}
	}()
	conn.SendConnectReq(id, code.cfg)
	ch := conn.ChanRead(id)
	var repMsg *network.Msg
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	for {
		var msg *network.Msg
		select {
		case msg = <-ch:
			if msg == nil {
				return "", errors.New("connection closed")
			}
		case <-ctx.Done():
			return "", ctx.Err()
		case <-timer.C:
			logging.Error("create code-server %s by rule %s failed, timeout", link.id, link.parent.Name)
			return "", errWaitingTimeout
		}
		if msg.GetXType() != network.Msg_connect_rep {
			conn.Requeue(id, msg)
			time.Sleep(code.readTimeout / 10)
			continue
		}
		rep := msg.GetCrep()
		if !rep.GetOk() {
			logging.Error("create code-server %s by rule %s failed, err=%s",
				link.id, link.parent.Name, rep.GetMsg())
			return "", errors.New(rep.GetMsg())
		}
		repMsg = msg
		break
	}
	logging.Info("create link %s for code-server rule [%s] from %s to %s",
		link.GetID(), code.cfg.Name,
		repMsg.GetTo(), repMsg.GetFrom())
	go link.localRead()
	ready = true
	return id, nil
}
