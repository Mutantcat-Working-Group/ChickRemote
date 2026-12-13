package vnc

import (
	"errors"
	"image"
	"image/color"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"org.mutantcat.chickreomte/code/client/global"
)

func TestNewRequiresPost(t *testing.T) {
	v := &VNC{}
	w := httptest.NewRecorder()
	v.New(nil, w, httptest.NewRequest(http.MethodGet, "/new", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /new status = %d, want 405", w.Code)
	}
}

func TestConcurrentStatistics(t *testing.T) {
	link := &Link{}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				link.recordSent(2)
				link.recordReceived(3)
				link.GetBytes()
				link.GetPackets()
			}
		}()
	}
	wg.Wait()
	if recv, send := link.GetBytes(); recv != 2400 || send != 1600 {
		t.Fatalf("bytes = %d, %d", recv, send)
	}
}

func TestVNCIdleCleanup(t *testing.T) {
	v := New(&global.Rule{Name: "vnc", Target: "remote", Type: "vnc"}, time.Second, time.Second)
	v.idleTimeout = time.Minute
	link, err := v.NewLinkWithError("idle", "remote", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	atomic.StoreInt64(&link.lastActivity, time.Now().Add(-2*time.Minute).UnixNano())
	v.closeIdle(time.Now())
	if v.GetLink() != nil {
		t.Fatal("idle VNC link was retained")
	}
}

func TestNewLinkRejectsActiveLink(t *testing.T) {
	v := New(&global.Rule{Name: "vnc", Target: "remote", Type: "vnc"}, time.Second, time.Second)
	if _, err := v.NewLinkWithError("first", "remote", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := v.NewLinkWithError("second", "remote", nil, nil); err == nil {
		t.Fatal("VNC link accepted while another link is active")
	}
}

func TestNewRejectsActiveLink(t *testing.T) {
	v := &VNC{link: &Link{id: "active"}}
	w := httptest.NewRecorder()
	v.New(nil, w, httptest.NewRequest(http.MethodPost, "/new", nil))
	if w.Code != http.StatusConflict {
		t.Fatalf("POST /new status = %d, want 409", w.Code)
	}
}

func TestCutPreservesLastPixelAndStride(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 8, 4))
	rect := image.Rect(2, 1, 5, 3)
	src.SetRGBA(4, 2, color.RGBA{1, 2, 3, 255})
	got := cut(src.SubImage(rect).(*image.RGBA), rect)
	if got.RGBAAt(2, 1) != (color.RGBA{1, 2, 3, 255}) {
		t.Fatal("last pixel was truncated")
	}
}

func TestRemoveOldLinkKeepsReplacement(t *testing.T) {
	v := &VNC{link: &Link{id: "new"}}
	v.remove("old")
	if v.GetLink() == nil {
		t.Fatal("removed replacement")
	}
}

func TestForkRejectsClosedLink(t *testing.T) {
	link := &Link{closed: true}
	if err := link.Fork("."); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("Fork on closed link = %v", err)
	}
}

func TestWebsocketRejectsWrongLink(t *testing.T) {
	v := &VNC{link: &Link{id: "new"}}
	w := httptest.NewRecorder()
	v.WS(nil, w, httptest.NewRequest("GET", "/ws/old", nil))
	if w.Code != 404 {
		t.Fatalf("status = %d", w.Code)
	}
}
