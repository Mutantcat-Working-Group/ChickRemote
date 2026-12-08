package shell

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
	"org.mutantcat.chickreomte/code/utils"
)

const (
	DefaultMaxShellLinks = 64
	ShellSessionIdleTTL  = 30 * time.Minute
)

var errTooManyShellLinks = errors.New("maximum shell link count reached")

// Shell shell handler
type Shell struct {
	sync.RWMutex
	Name         string
	cfg          *global.Rule
	links        map[string]*Link
	readTimeout  time.Duration
	writeTimeout time.Duration
	maxLinks     int
	idleTimeout  time.Duration
	manager      *rule.Mgr
}

// New new shell
func New(cfg *global.Rule, readTimeout, writeTimeout time.Duration) *Shell {
	return &Shell{
		Name:         cfg.Name,
		cfg:          cfg,
		links:        make(map[string]*Link),
		readTimeout:  readTimeout,
		writeTimeout: writeTimeout,
		maxLinks:     DefaultMaxShellLinks,
		idleTimeout:  ShellSessionIdleTTL,
	}
}

// NewLink new link
func (shell *Shell) NewLink(id, remote string, localConn net.Conn, remoteConn *conn.Conn) rule.Link {
	link, err := shell.NewLinkWithError(id, remote, localConn, remoteConn)
	if err != nil {
		return nil
	}
	return link
}

// NewLinkWithError creates a link without replacing an existing link.
func (shell *Shell) NewLinkWithError(id, remote string, localConn net.Conn, remoteConn *conn.Conn) (*Link, error) {
	shell.Lock()
	if _, exists := shell.links[id]; exists {
		shell.Unlock()
		return nil, errors.New("duplicate shell link id")
	}
	if len(shell.links) >= shell.maxLinks {
		shell.Unlock()
		return nil, errTooManyShellLinks
	}
	if remoteConn != nil {
		remoteConn.AddLink(id)
	}
	link := &Link{
		parent: shell,
		id:     id,
		target: remote,
		remote: remoteConn,
	}
	link.touch()
	shell.links[link.id] = link
	manager := shell.manager
	shell.Unlock()
	if manager != nil {
		manager.LinkAdded(shell)
	}
	return link, nil
}

// IsDynamic reports whether this rule was created by a remote request.
func (shell *Shell) IsDynamic() bool {
	return shell.cfg != nil && !shell.cfg.Configured
}

// SetManager attaches the lifecycle manager.
func (shell *Shell) SetManager(mgr *rule.Mgr) {
	shell.Lock()
	shell.manager = mgr
	shell.Unlock()
}

// GetName get shell rule name
func (shell *Shell) GetName() string {
	return shell.Name
}

// GetTypeName get shell rule type name
func (shell *Shell) GetTypeName() string {
	return "shell"
}

// GetTarget get target of this rule
func (shell *Shell) GetTarget() string {
	return shell.cfg.Target
}

// GetLinks get rule links
func (shell *Shell) GetLinks() []rule.Link {
	shell.RLock()
	ret := make([]rule.Link, 0, len(shell.links))
	for _, link := range shell.links {
		ret = append(ret, link)
	}
	shell.RUnlock()
	return ret
}

// GetRemote get remote target name
func (shell *Shell) GetRemote() string {
	return shell.cfg.Target
}

// GetPort get listen port
func (shell *Shell) GetPort() uint16 {
	return shell.cfg.LocalPort
}

// OnDisconnect on disconnect message
func (shell *Shell) OnDisconnect(id string) {
	shell.RLock()
	link := shell.links[id]
	shell.RUnlock()
	if link != nil {
		link.Close(false)
	}
}

// Handle handle shell
func (shell *Shell) Handle(c *conn.Conn) {
	defer func() {
		if err := recover(); err != nil {
			logging.Error("close shell: %s, err=%v", shell.Name, err)
		}
	}()
	if shell.cfg.LocalAddr == "" {
		shell.cfg.LocalAddr = "127.0.0.1"
	}
	if shell.cfg.LocalPort == 0 {
		shell.cfg.LocalPort = global.GeneratePort()
		logging.Info("generate port for %s: %d", shell.Name, shell.cfg.LocalPort)
	}
	go shell.watchIdle()
	svr := utils.HTTPServer(net.JoinHostPort(shell.cfg.LocalAddr, strconv.Itoa(int(shell.cfg.LocalPort))), shell.handler(c))
	runtime.Assert(svr.ListenAndServe())
}

func (shell *Shell) handler(c *conn.Conn) http.Handler {
	if shell.cfg.LocalAddr == "" {
		shell.cfg.LocalAddr = "127.0.0.1"
	}
	pf := func(cb func(*conn.Conn, http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			cb(c, w, r)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/new", pf(shell.New))
	mux.HandleFunc("/ws/", pf(shell.WS))
	mux.HandleFunc("/resize", pf(shell.Resize))
	mux.HandleFunc("/", shell.Render)
	guard := utils.NewWebGuard(shell.cfg.Token, shell.cfg.LocalAddr, shell.cfg.LocalPort, shell.cfg.AllowedHosts)
	return guard(mux)
}

func (shell *Shell) watchIdle() {
	interval := shell.idleTimeout / 2
	if interval <= 0 {
		interval = time.Minute
	}
	ticker := time.NewTicker(interval)
	for now := range ticker.C {
		shell.closeIdle(now)
	}
}

func (shell *Shell) closeIdle(now time.Time) {
	if shell.idleTimeout <= 0 {
		return
	}
	cutoff := now.Add(-shell.idleTimeout).UnixNano()
	shell.RLock()
	var links []*Link
	for _, link := range shell.links {
		if atomic.LoadInt64(&link.lastActivity) < cutoff {
			links = append(links, link)
		}
	}
	shell.RUnlock()
	for _, link := range links {
		link.Close(true)
	}
}

func (shell *Shell) remove(id string) {
	shell.Lock()
	if _, exists := shell.links[id]; !exists {
		shell.Unlock()
		return
	}
	delete(shell.links, id)
	manager := shell.manager
	shell.Unlock()
	if manager != nil {
		manager.LinkClosed(shell)
	}
}
