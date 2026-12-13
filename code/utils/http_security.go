package utils

import (
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

const (
	// TokenCookieName is shared by the dashboard and all rule HTTP servers.
	TokenCookieName = "chickreomte_token"

	readHeaderTimeout = 5 * time.Second
	readTimeout       = 15 * time.Second
	writeTimeout      = 30 * time.Second
	idleTimeout       = 60 * time.Second
)

// isPublicWebAsset identifies static files that are safe to serve without the
// session token. Embedded desktop sessions are cross-site iframes, so their
// script and stylesheet subrequests cannot rely on SameSite=Strict cookies.
func isPublicWebAsset(requestPath string) bool {
	switch strings.ToLower(path.Ext(requestPath)) {
	case ".css", ".js", ".png", ".jpg", ".jpeg", ".gif", ".svg", ".ico", ".woff", ".woff2", ".ttf":
		return true
	default:
		return false
	}
}

// HTTPServer creates an HTTP server with bounded header, body, response and
// keep-alive lifetimes. WebSocket connections are unaffected after hijacking.
func HTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}
}

type allowedHost struct {
	host string
	port string
}

// NewWebGuard protects a dashboard or rule HTTP entry point. Token validation
// is optional only for loopback listeners; wildcard/non-loopback listeners
// require a token. Host and Origin validation is always enabled.
func NewWebGuard(token, listenAddr string, port uint16, extraHosts []string) func(http.Handler) http.Handler {
	listenHost := strings.TrimSpace(listenAddr)
	if listenHost == "" {
		listenHost = "127.0.0.1"
	}
	loopback := isLoopbackHost(listenHost)
	allowed := make(map[allowedHost]struct{})
	addHost := func(value, defaultPort string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		if strings.Contains(value, "://") {
			u, err := url.Parse(value)
			if err != nil {
				return
			}
			value = u.Host
		}
		host, hostPort := normalizeRequestHost(value)
		if host == "" {
			return
		}
		if hostPort == "" {
			hostPort = defaultPort
		}
		allowed[allowedHost{host: host, port: hostPort}] = struct{}{}
	}
	if !isUnspecifiedHost(listenHost) {
		addHost(listenHost, portString(port))
	}
	if loopback || isUnspecifiedHost(listenHost) {
		for _, host := range []string{"127.0.0.1", "::1", "localhost"} {
			allowed[allowedHost{host: host, port: portString(port)}] = struct{}{}
		}
	}
	for _, host := range extraHosts {
		// Explicit host entries without a port are hostname allow-list entries.
		addHost(host, "")
	}

	requireToken := token != "" || !loopback
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'self' http://127.0.0.1:* http://localhost:* http://tauri.localhost https://tauri.localhost tauri://localhost")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			if requireToken && token == "" {
				http.Error(w, "web token required for non-loopback listener", http.StatusForbidden)
				return
			}
			if !hostAllowed(r.Host, allowed) {
				http.Error(w, "host not allowed", http.StatusForbidden)
				return
			}
			if err := validateOrigin(r); err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}

			queryToken, fromQuery, validTokenShape := tokenFromQuery(r)
			provided, from := requestToken(r, queryToken, fromQuery, validTokenShape)
			if token != "" && !isPublicWebAsset(r.URL.Path) && (from == "" || !constantTimeEqual(provided, token)) {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			if fromQuery {
				query := r.URL.Query()
				query.Del("token")
				r.URL.RawQuery = query.Encode()
				if token != "" {
					http.SetCookie(w, &http.Cookie{
						Name:     TokenCookieName,
						Value:    provided,
						Path:     "/",
						HttpOnly: true,
						Secure:   r.TLS != nil,
						SameSite: http.SameSiteStrictMode,
					})
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func requestToken(r *http.Request, queryToken string, fromQuery, validQuery bool) (string, string) {
	if fromQuery {
		if !validQuery {
			return "", ""
		}
		return queryToken, "query"
	}
	authorizations := r.Header.Values("Authorization")
	if len(authorizations) > 0 {
		if len(authorizations) != 1 {
			return "", ""
		}
		prefix := "Bearer "
		if len(authorizations[0]) > len(prefix) && strings.EqualFold(authorizations[0][:len(prefix)], prefix) {
			return authorizations[0][len(prefix):], "bearer"
		}
		return "", ""
	}
	var value string
	count := 0
	for _, cookie := range r.Cookies() {
		if cookie.Name == TokenCookieName {
			count++
			value = cookie.Value
		}
	}
	if count > 1 {
		return "", ""
	}
	if count == 0 {
		return "", ""
	}
	return value, "cookie"
}

func tokenFromQuery(r *http.Request) (string, bool, bool) {
	values, ok := r.URL.Query()["token"]
	if !ok {
		return "", false, true
	}
	if len(values) != 1 {
		return "", true, false
	}
	return values[0], true, true
}

func constantTimeEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func hostAllowed(requestHost string, allowed map[allowedHost]struct{}) bool {
	host, requestPort := normalizeRequestHost(requestHost)
	if host == "" {
		return false
	}
	for entry := range allowed {
		if entry.host != host {
			continue
		}
		if entry.port == "" || requestPort == "" || entry.port == requestPort {
			return true
		}
	}
	return false
}

func normalizeRequestHost(value string) (string, string) {
	value = strings.TrimSpace(value)
	if value == "" || strings.ContainsAny(value, "/\\@ \t\r\n,") {
		return "", ""
	}
	var host, port string
	if strings.HasPrefix(value, "[") {
		end := strings.Index(value, "]")
		if end < 0 {
			return "", ""
		}
		host = value[1:end]
		rest := value[end+1:]
		if rest != "" {
			if !strings.HasPrefix(rest, ":") || strings.Contains(rest[1:], ":") {
				return "", ""
			}
			port = rest[1:]
		}
	} else if h, p, err := net.SplitHostPort(value); err == nil {
		host, port = h, p
	} else {
		if strings.Contains(value, ":") {
			return "", ""
		}
		host = value
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" {
		return "", ""
	}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", ""
		}
		port = strconv.Itoa(n)
	}
	return host, port
}

func validateOrigin(r *http.Request) error {
	values := r.Header.Values("Origin")
	websocket := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
	unsafe := r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions
	sessionCreation := r.URL.Path == "/new"
	if len(values) == 0 {
		if websocket || unsafe || sessionCreation {
			return &originError{"origin required"}
		}
		return nil
	}
	if len(values) != 1 || values[0] == "" || strings.Contains(values[0], ",") {
		return &originError{"invalid origin"}
	}
	u, err := url.Parse(values[0])
	if err != nil || u.User != nil || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return &originError{"invalid origin"}
	}
	expectedScheme := "http"
	if r.TLS != nil {
		expectedScheme = "https"
	}
	if u.Scheme != expectedScheme {
		return &originError{"origin scheme mismatch"}
	}
	originHost, originPort := normalizeRequestHost(u.Host)
	requestHost, requestPort := normalizeRequestHost(r.Host)
	if originHost == "" || requestHost == "" || originHost != requestHost {
		return &originError{"origin host mismatch"}
	}
	defaultPort := "80"
	if expectedScheme == "https" {
		defaultPort = "443"
	}
	if originPort == "" {
		originPort = defaultPort
	}
	if requestPort == "" {
		requestPort = defaultPort
	}
	if originPort != requestPort {
		return &originError{"origin port mismatch"}
	}
	return nil
}

type originError struct{ message string }

func (e *originError) Error() string { return e.message }

func isLoopbackHost(host string) bool {
	if strings.EqualFold(strings.TrimSuffix(host, "."), "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func isUnspecifiedHost(host string) bool {
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsUnspecified()
}

func portString(port uint16) string {
	if port == 0 {
		return ""
	}
	return strconv.Itoa(int(port))
}
