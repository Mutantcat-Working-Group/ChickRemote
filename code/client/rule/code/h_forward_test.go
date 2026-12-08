package code

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"org.mutantcat.chickreomte/code/client/global"
)

func TestNewRequiresPost(t *testing.T) {
	c := &Code{}
	w := httptest.NewRecorder()
	c.New(nil, w, httptest.NewRequest(http.MethodGet, "/new", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /new status = %d, want 405", w.Code)
	}
}

func TestForwardDoesNotCreateWorkspaceWithoutCookie(t *testing.T) {
	c := New(&global.Rule{Name: "code", Target: "remote", Type: "code-server"}, time.Second, time.Second)
	w := httptest.NewRecorder()
	c.Forward(nil, w, httptest.NewRequest(http.MethodGet, "/forward/code/", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("cookie-less forward status = %d, want 401", w.Code)
	}
	if got := len(c.GetLinks()); got != 0 {
		t.Fatalf("cookie-less forward created %d workspaces", got)
	}
}

func TestForwardPrefersQueryIDOverCookie(t *testing.T) {
	c := New(&global.Rule{Name: "code", Target: "remote", Type: "code-server"}, time.Second, time.Second)
	c.workspace["cookie-id"] = &Workspace{id: "cookie-id"}
	req := httptest.NewRequest(http.MethodGet, "/forward/code/?chickreomte_connection_id=missing", nil)
	req.AddCookie(&http.Cookie{Name: "__CHICKREOMTE_CONNECTION_ID__", Value: "cookie-id"})
	w := httptest.NewRecorder()
	c.Forward(nil, w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("query/cookie mismatch status = %d, want query ID to win", w.Code)
	}
}

func TestNewWorkspaceResponseIncludesID(t *testing.T) {
	w := httptest.NewRecorder()
	writeNewWorkspaceResponse(w, "code", "link-id")
	var ret struct {
		Name string `json:"name"`
		ID   string `json:"id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &ret); err != nil {
		t.Fatal(err)
	}
	if ret.Name != "code" || ret.ID != "link-id" {
		t.Fatalf("response = %+v", ret)
	}
}

func TestForwardMalformedPath(t *testing.T) {
	for _, path := range []string{"/forward/name", "/forward/", "/forward//"} {
		t.Run(path, func(t *testing.T) {
			w := httptest.NewRecorder()
			(&Code{}).Forward(nil, w, httptest.NewRequest("GET", path, nil))
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d", w.Code)
			}
		})
	}
}

func TestWebsocketHeaderTokens(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Connection", "keep-alive, upgrade")
	r.Header.Set("Upgrade", "websocket")
	if !(&Code{}).isWebsocket(r) {
		t.Fatal("valid upgrade not recognized")
	}
	r.Header.Del("Upgrade")
	if (&Code{}).isWebsocket(r) {
		t.Fatal("accepted missing websocket header")
	}
}

func TestConnectionCookieSecurity(t *testing.T) {
	for _, scheme := range []string{"http", "https"} {
		r := httptest.NewRequest("GET", scheme+"://localhost/forward/workspace/", nil)
		cookie := connectionCookie(r, "session")
		if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" || cookie.Secure != (scheme == "https") {
			t.Fatalf("unexpected %s cookie: %#v", scheme, cookie)
		}
	}
}
