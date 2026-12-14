package vnc

import (
	"errors"
	"net"
	"net/http"
	"strconv"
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

const VNCSessionIdleTTL = 30 * time.Minute

var errVNCAlreadyLinked = errors.New("VNC rule already has an active link")

// VNC vnc handler
type VNC struct {
	sync.RWMutex
	Name                string
	cfg                 *global.Rule
	link                *Link
	readTimeout         time.Duration
	writeTimeout        time.Duration
	clipboardRequestID  atomic.Uint64
	clipboardMu         sync.Mutex
	clipboardGetWaiters map[uint64]chan *network.VncClipboard
	clipboardSetWaiters map[uint64]chan *network.VncClipboard
	idleTimeout         time.Duration
	manager             *rule.Mgr
}

// GetLink get current vnc link
func (v *VNC) GetLink() *Link {
	v.RLock()
	defer v.RUnlock()
	return v.link
}

// New new vnc
func New(cfg *global.Rule, readTimeout, writeTimeout time.Duration) *VNC {
	return &VNC{
		Name:                cfg.Name,
		cfg:                 cfg,
		readTimeout:         readTimeout,
		writeTimeout:        writeTimeout,
		clipboardGetWaiters: make(map[uint64]chan *network.VncClipboard),
		clipboardSetWaiters: make(map[uint64]chan *network.VncClipboard),
		idleTimeout:         VNCSessionIdleTTL,
	}
}

// NewLink new link
func (v *VNC) NewLink(id, remote string, localConn net.Conn, remoteConn *conn.Conn) rule.Link {
	link, err := v.NewLinkWithError(id, remote, localConn, remoteConn)
	if err != nil {
		return nil
	}
	return link
}

// NewLinkWithError creates the single active VNC link without replacing it.
func (v *VNC) NewLinkWithError(id, remote string, localConn net.Conn, remoteConn *conn.Conn) (*Link, error) {
	v.Lock()
	if v.link != nil {
		v.Unlock()
		return nil, errVNCAlreadyLinked
	}
	if remoteConn != nil {
		remoteConn.AddLink(id)
	}
	link := &Link{
		parent:        v,
		id:            id,
		target:        remote,
		remote:        remoteConn,
		clipboardCh:   make(chan *network.VncClipboard, 1024),
		clipboardDone: make(chan struct{}),
	}
	link.touch()
	v.link = link
	manager := v.manager
	v.Unlock()
	if manager != nil {
		manager.LinkAdded(v)
	}
	return link, nil
}

// IsDynamic reports whether this rule was created by a remote request.
func (v *VNC) IsDynamic() bool {
	return v.cfg != nil && !v.cfg.Configured
}

// SetManager attaches the lifecycle manager.
func (v *VNC) SetManager(mgr *rule.Mgr) {
	v.Lock()
	v.manager = mgr
	v.Unlock()
}

// GetName get vnc rule name
func (v *VNC) GetName() string {
	return v.Name
}

// GetTypeName get vnc rule type name
func (v *VNC) GetTypeName() string {
	return "vnc"
}

// GetTarget get target of this rule
func (v *VNC) GetTarget() string {
	return v.cfg.Target
}

// GetLinks get rule links
func (v *VNC) GetLinks() []rule.Link {
	if link := v.GetLink(); link != nil {
		return []rule.Link{link}
	}
	return nil
}

// GetRemote get remote target name
func (v *VNC) GetRemote() string {
	return v.cfg.Target
}

// GetPort get listen port
func (v *VNC) GetPort() uint16 {
	return v.cfg.LocalPort
}

// OnDisconnect on disconnect message
func (v *VNC) OnDisconnect(id string) {
	if link := v.GetLink(); link != nil && link.id == id {
		link.Close(false)
	}
}

// Handle handle shell
func (v *VNC) Handle(c *conn.Conn) {
	defer func() {
		if err := recover(); err != nil {
			logging.Error("close shell: %s, err=%v", v.Name, err)
		}
	}()
	if v.cfg.LocalAddr == "" {
		v.cfg.LocalAddr = "127.0.0.1"
	}
	if v.cfg.LocalPort == 0 {
		v.cfg.LocalPort = global.GeneratePort()
		logging.Info("generate port for %s: %d", v.Name, v.cfg.LocalPort)
	}
	go v.watchIdle()
	svr := utils.HTTPServer(net.JoinHostPort(v.cfg.LocalAddr, strconv.Itoa(int(v.cfg.LocalPort))), v.handler(c))
	runtime.Assert(svr.ListenAndServe())
}

func (v *VNC) handler(c *conn.Conn) http.Handler {
	if v.cfg.LocalAddr == "" {
		v.cfg.LocalAddr = "127.0.0.1"
	}
	pf := func(cb func(*conn.Conn, http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			cb(c, w, r)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/new", pf(v.New))
	mux.HandleFunc("/ctrl", pf(v.Ctrl))
	mux.HandleFunc("/clipboard", pf(v.Clipboard))
	mux.HandleFunc("/ws/", pf(v.WS))
	mux.HandleFunc("/", v.Render)
	guard := utils.NewWebGuard(v.cfg.Token, v.cfg.LocalAddr, v.cfg.LocalPort, v.cfg.AllowedHosts)
	return guard(mux)
}

func (v *VNC) watchIdle() {
	interval := v.idleTimeout / 2
	if interval <= 0 {
		interval = time.Minute
	}
	ticker := time.NewTicker(interval)
	for now := range ticker.C {
		v.closeIdle(now)
	}
}

func (v *VNC) closeIdle(now time.Time) {
	if v.idleTimeout <= 0 {
		return
	}
	v.RLock()
	link := v.link
	v.RUnlock()
	if link != nil && atomic.LoadInt64(&link.lastActivity) < now.Add(-v.idleTimeout).UnixNano() {
		link.Close(true)
	}
}

func (v *VNC) remove(id string) {
	v.Lock()
	if v.link == nil || v.link.id != id {
		v.Unlock()
		return
	}
	v.link = nil
	manager := v.manager
	v.Unlock()
	if manager != nil {
		manager.LinkClosed(v)
	}
}
