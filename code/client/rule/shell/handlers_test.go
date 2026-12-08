package shell

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"org.mutantcat.chickreomte/code/client/global"
)

func TestNewRequiresPost(t *testing.T) {
	s := &Shell{}
	w := httptest.NewRecorder()
	s.New(nil, w, httptest.NewRequest(http.MethodGet, "/new", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /new status = %d, want 405", w.Code)
	}
}

func TestNewLinkRejectsDuplicateAndCapacity(t *testing.T) {
	s := New(&global.Rule{Name: "shell", Target: "remote", Type: "shell"}, time.Second, time.Second)
	s.maxLinks = 1
	if _, err := s.NewLinkWithError("same", "remote", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.NewLinkWithError("same", "remote", nil, nil); err == nil {
		t.Fatal("duplicate link id accepted")
	}
	if _, err := s.NewLinkWithError("other", "remote", nil, nil); err == nil {
		t.Fatal("link accepted beyond capacity")
	}
}

func TestShellIdleCleanup(t *testing.T) {
	s := New(&global.Rule{Name: "shell", Target: "remote", Type: "shell"}, time.Second, time.Second)
	s.idleTimeout = time.Minute
	link, err := s.NewLinkWithError("idle", "remote", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	atomic.StoreInt64(&link.lastActivity, time.Now().Add(-2*time.Minute).UnixNano())
	s.closeIdle(time.Now())
	if got := len(s.GetLinks()); got != 0 {
		t.Fatalf("idle shell links = %d, want 0", got)
	}
}

func TestNewReportsLinkCapacity(t *testing.T) {
	s := New(&global.Rule{Name: "shell", Target: "remote", Type: "shell"}, time.Second, time.Second)
	s.maxLinks = 0
	w := httptest.NewRecorder()
	s.New(nil, w, httptest.NewRequest(http.MethodPost, "/new", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("POST /new status = %d, want 503", w.Code)
	}
}

func TestMissingLinks(t *testing.T) {
	s := &Shell{}
	for _, path := range []string{"/resize?id=missing", "/ws/missing"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", path, nil)
		if path[1] == 'r' {
			s.Resize(nil, w, r)
		} else {
			s.WS(nil, w, r)
		}
		if w.Code != 404 {
			t.Fatalf("%s: status = %d", path, w.Code)
		}
	}
}

func TestResizeInvalidDimensions(t *testing.T) {
	s := &Shell{links: map[string]*Link{"link": {}}}
	for _, query := range []string{"rows=0&cols=80", "rows=-1&cols=80", "rows=24&cols=65536", "rows=abc&cols=80"} {
		w := httptest.NewRecorder()
		s.Resize(nil, w, httptest.NewRequest("GET", "/resize?id=link&"+query, nil))
		if w.Code != 400 {
			t.Fatalf("%s: status = %d", query, w.Code)
		}
	}
}
