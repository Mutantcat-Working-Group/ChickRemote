package dashboard

import (
	"net"
	"net/http"
	"net/http/pprof"
	"strconv"

	"org.mutantcat.chickreomte/code/client/conn"
	"org.mutantcat.chickreomte/code/client/global"
	"org.mutantcat.chickreomte/code/client/rule"
	"org.mutantcat.chickreomte/code/utils"
)

// Dashboard dashboard object
type Dashboard struct {
	cfg     *global.Configure
	conn    *conn.Conn
	mgr     *rule.Mgr
	Version string
}

// New create dashboard object
func New(cfg *global.Configure, conn *conn.Conn, mgr *rule.Mgr, version string) *Dashboard {
	return &Dashboard{
		cfg:     cfg,
		conn:    conn,
		mgr:     mgr,
		Version: version,
	}
}

func (db *Dashboard) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/info", db.Info)
	mux.HandleFunc("/api/rules", db.Rules)
	if db.cfg.DashboardDebug {
		mux.HandleFunc("/debug/pprof/", pprof.Index)
		mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	} else {
		mux.HandleFunc("/debug/pprof/", http.NotFound)
		mux.HandleFunc("/debug/pprof/profile", http.NotFound)
	}
	mux.HandleFunc("/", db.Render)
	guard := utils.NewWebGuard(db.cfg.DashboardToken, addrOrDefault(db.cfg.DashboardListen),
		db.cfg.DashboardPort, db.cfg.DashboardAllowedHosts)
	return guard(mux)
}

// ListenAndServe listen and serve http handler
func (db *Dashboard) ListenAndServe(addr string, port uint16) error {
	if addr == "" {
		addr = "127.0.0.1"
	}
	svr := utils.HTTPServer(net.JoinHostPort(addr, strconv.Itoa(int(port))), db.handler())
	return svr.ListenAndServe()
}

func addrOrDefault(addr string) string {
	if addr == "" {
		return "127.0.0.1"
	}
	return addr
}
