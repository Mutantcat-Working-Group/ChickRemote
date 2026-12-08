package dashboard

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"org.mutantcat.chickreomte/code/client/global"
	"org.mutantcat.chickreomte/code/client/rule"
)

func testDashboard(token string, debug bool) *Dashboard {
	return New(&global.Configure{
		DashboardEnabled: true,
		DashboardListen:  "127.0.0.1",
		DashboardPort:    8080,
		DashboardToken:   token,
		DashboardDebug:   debug,
	}, nil, rule.New(), "test")
}

func TestDashboardHandlerRequiresTokenAndHost(t *testing.T) {
	db := testDashboard("secret", false)
	for _, tt := range []struct {
		name string
		path string
		host string
		want int
	}{
		{name: "missing token", path: "/api/info", host: "127.0.0.1:8080", want: http.StatusUnauthorized},
		{name: "wrong host", path: "/api/info?token=secret", host: "attacker.example", want: http.StatusForbidden},
		{name: "api with token", path: "/api/info?token=secret", host: "127.0.0.1:8080", want: http.StatusOK},
		{name: "rules with token", path: "/api/rules?token=secret", host: "127.0.0.1:8080", want: http.StatusOK},
		{name: "page with token", path: "/?token=secret", host: "127.0.0.1:8080", want: http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			req.Host = tt.host
			w := httptest.NewRecorder()
			db.handler().ServeHTTP(w, req)
			if w.Code != tt.want {
				t.Fatalf("status = %d, want %d; body=%s", w.Code, tt.want, w.Body.String())
			}
		})
	}
}

func TestDashboardPprofRequiresExplicitDebug(t *testing.T) {
	for _, debug := range []bool{false, true} {
		t.Run(map[bool]string{false: "disabled", true: "enabled"}[debug], func(t *testing.T) {
			db := testDashboard("secret", debug)
			req := httptest.NewRequest(http.MethodGet, "/debug/pprof/?token=secret", nil)
			req.Host = "127.0.0.1:8080"
			w := httptest.NewRecorder()
			db.handler().ServeHTTP(w, req)
			if debug && w.Code != http.StatusOK {
				t.Fatalf("debug pprof status = %d, body=%s", w.Code, w.Body.String())
			}
			if !debug && (w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "Types of profiles available")) {
				t.Fatalf("pprof exposed while debug disabled: status=%d body=%s", w.Code, w.Body.String())
			}
		})
	}
}
