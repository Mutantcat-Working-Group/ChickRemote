package bench

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"org.mutantcat.chickreomte/code/client/global"
	"org.mutantcat.chickreomte/code/network"
)

func TestBenchHTTPRejectsGet(t *testing.T) {
	b := New(&global.Rule{Name: "bench", Type: "bench"})
	w := httptest.NewRecorder()
	b.http(nil, w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET / status = %d, want 405", w.Code)
	}
}

func TestWaitConnectReturnsResponse(t *testing.T) {
	ch := make(chan *network.Msg, 1)
	ch <- &network.Msg{XType: network.Msg_connect_rep}
	msg, err := waitConnect(context.Background(), ch, time.Second)
	if err != nil || msg.GetXType() != network.Msg_connect_rep {
		t.Fatalf("msg=%v err=%v", msg, err)
	}
}

func TestWaitConnectTimesOutAndCancels(t *testing.T) {
	if _, err := waitConnect(context.Background(), make(chan *network.Msg), 10*time.Millisecond); !errors.Is(err, errConnectTimeout) {
		t.Fatalf("timeout error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := waitConnect(ctx, make(chan *network.Msg), time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel error = %v", err)
	}
}

func TestWaitConnectHandlesClosedChannel(t *testing.T) {
	ch := make(chan *network.Msg)
	close(ch)
	if _, err := waitConnect(context.Background(), ch, time.Second); err == nil {
		t.Fatal("closed channel accepted")
	}
}
