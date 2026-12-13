package utils

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func guardedRequest(t *testing.T, guard func(http.Handler) http.Handler, method, target, host string, header http.Header) *httptest.ResponseRecorder {
	t.Helper()
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("token"); got != "" {
			t.Errorf("token query leaked to downstream handler: %q", got)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	req := httptest.NewRequest(method, target, nil)
	req.Host = host
	for key, values := range header {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	w := httptest.NewRecorder()
	guard(next).ServeHTTP(w, req)
	return w
}

func TestWebGuardAcceptsTokenSources(t *testing.T) {
	guard := NewWebGuard("secret", "127.0.0.1", 8080, nil)
	tests := []struct {
		name   string
		target string
		header http.Header
	}{
		{name: "query", target: "http://127.0.0.1:8080/api/info?token=secret"},
		{name: "bearer", target: "http://127.0.0.1:8080/api/info", header: http.Header{"Authorization": {"Bearer secret"}}},
		{name: "cookie", target: "http://127.0.0.1:8080/api/info", header: http.Header{"Cookie": {TokenCookieName + "=secret"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := guardedRequest(t, guard, http.MethodGet, tt.target, "127.0.0.1:8080", tt.header)
			if w.Code != http.StatusNoContent {
				t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
			}
			if tt.name == "query" {
				cookies := w.Result().Cookies()
				if len(cookies) != 1 || cookies[0].Name != TokenCookieName || cookies[0].Value != "secret" ||
					!cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Path != "/" {
					t.Fatalf("unexpected auth cookie: %#v", cookies)
				}
			}
		})
	}
}

func TestWebGuardSetsAntiFramingHeaders(t *testing.T) {
	guard := NewWebGuard("", "127.0.0.1", 8080, nil)
	w := guardedRequest(t, guard, http.MethodGet, "http://127.0.0.1:8080/", "127.0.0.1:8080", nil)
	if got := w.Header().Get("Content-Security-Policy"); got != "frame-ancestors 'self' http://127.0.0.1:* http://localhost:* http://tauri.localhost https://tauri.localhost tauri://localhost" {
		t.Fatalf("CSP = %q", got)
	}
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
}

func TestWebGuardAllowsEmbeddedStaticAssetsWithoutToken(t *testing.T) {
	guard := NewWebGuard("secret", "127.0.0.1", 8080, nil)
	for _, path := range []string{"/js/common.js", "/index.css", "/icon.png", "/xterm.js/xterm.js"} {
		w := guardedRequest(t, guard, http.MethodGet, "http://127.0.0.1:8080"+path, "127.0.0.1:8080", nil)
		if w.Code != http.StatusNoContent {
			t.Fatalf("path %s: status = %d, body=%s", path, w.Code, w.Body.String())
		}
	}
}

func TestWebGuardRejectsMissingAndWrongTokens(t *testing.T) {
	guard := NewWebGuard("secret", "127.0.0.1", 8080, nil)
	for _, tt := range []struct {
		name   string
		target string
		header http.Header
	}{
		{name: "missing", target: "http://127.0.0.1:8080/api/info"},
		{name: "wrong query", target: "http://127.0.0.1:8080/api/info?token=wrong"},
		{name: "wrong bearer", target: "http://127.0.0.1:8080/api/info", header: http.Header{"Authorization": {"Bearer wrong"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := guardedRequest(t, guard, http.MethodGet, tt.target, "127.0.0.1:8080", tt.header)
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", w.Code)
			}
		})
	}
}

func TestWebGuardRejectsHostAndOriginAttacks(t *testing.T) {
	guard := NewWebGuard("secret", "127.0.0.1", 8080, nil)
	tests := []struct {
		name   string
		method string
		target string
		host   string
		header http.Header
	}{
		{name: "rebinding host", method: http.MethodGet, target: "http://127.0.0.1:8080/?token=secret", host: "attacker.example", header: http.Header{"Origin": {"http://attacker.example"}}},
		{name: "cross origin", method: http.MethodGet, target: "http://127.0.0.1:8080/?token=secret", host: "127.0.0.1:8080", header: http.Header{"Origin": {"http://attacker.example"}}},
		{name: "null origin", method: http.MethodGet, target: "http://127.0.0.1:8080/?token=secret", host: "127.0.0.1:8080", header: http.Header{"Origin": {"null"}}},
		{name: "post without origin", method: http.MethodPost, target: "http://127.0.0.1:8080/new?token=secret", host: "127.0.0.1:8080"},
		{name: "websocket without origin", method: http.MethodGet, target: "http://127.0.0.1:8080/ws/id?token=secret", host: "127.0.0.1:8080", header: http.Header{"Connection": {"Upgrade"}, "Upgrade": {"websocket"}}},
		{name: "scheme mismatch", method: http.MethodGet, target: "http://127.0.0.1:8080/?token=secret", host: "127.0.0.1:8080", header: http.Header{"Origin": {"https://127.0.0.1:8080"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := guardedRequest(t, guard, tt.method, tt.target, tt.host, tt.header)
			if w.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403; body=%s", w.Code, w.Body.String())
			}
		})
	}
}

func TestWebGuardProtectsNewSessionWithoutOrigin(t *testing.T) {
	guard := NewWebGuard("", "127.0.0.1", 8080, nil)
	w := guardedRequest(t, guard, http.MethodGet, "http://127.0.0.1:8080/new", "127.0.0.1:8080", nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-site session creation status = %d, want 403", w.Code)
	}
	w = guardedRequest(t, guard, http.MethodGet, "http://127.0.0.1:8080/new", "127.0.0.1:8080", http.Header{"Origin": {"http://127.0.0.1:8080"}})
	if w.Code != http.StatusNoContent {
		t.Fatalf("same-origin session creation status = %d", w.Code)
	}
}

func TestWebGuardAllowsSameOriginAndExplicitHosts(t *testing.T) {
	guard := NewWebGuard("secret", "127.0.0.1", 8080, []string{"chick.example"})
	for _, tt := range []struct {
		name   string
		method string
		host   string
		header http.Header
	}{
		{name: "same origin", method: http.MethodGet, host: "127.0.0.1:8080", header: http.Header{"Origin": {"http://127.0.0.1:8080"}}},
		{name: "explicit host", method: http.MethodGet, host: "chick.example", header: http.Header{"Origin": {"http://chick.example"}}},
		{name: "localhost alias", method: http.MethodGet, host: "localhost:8080"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := guardedRequest(t, guard, tt.method, "http://"+tt.host+"/?token=secret", tt.host, tt.header)
			if w.Code != http.StatusNoContent {
				t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
			}
		})
	}
}

func TestWebGuardCompatibilityAndWildcardSafety(t *testing.T) {
	loopback := NewWebGuard("", "127.0.0.1", 8080, nil)
	w := guardedRequest(t, loopback, http.MethodGet, "http://127.0.0.1:8080/", "127.0.0.1:8080", nil)
	if w.Code != http.StatusNoContent {
		t.Fatalf("loopback compatibility status = %d", w.Code)
	}
	wildcard := NewWebGuard("", "0.0.0.0", 8080, nil)
	w = guardedRequest(t, wildcard, http.MethodGet, "http://127.0.0.1:8080/", "127.0.0.1:8080", nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("unauthenticated wildcard status = %d, want 403", w.Code)
	}
}

func TestHTTPServerHasSafeTimeouts(t *testing.T) {
	srv := HTTPServer("127.0.0.1:8080", http.NotFoundHandler())
	if srv.ReadHeaderTimeout != 5*time.Second || srv.ReadTimeout != 15*time.Second ||
		srv.WriteTimeout != 30*time.Second || srv.IdleTimeout != 60*time.Second {
		t.Fatalf("unexpected HTTP timeouts: %+v", srv)
	}
}
