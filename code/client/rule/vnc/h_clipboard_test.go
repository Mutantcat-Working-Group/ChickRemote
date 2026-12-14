package vnc

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"org.mutantcat.chickreomte/code/network"
)

func TestWriteClipboardResponseTextAndETag(t *testing.T) {
	item := network.ClipboardItem{Type: network.VncClipboard_text, MIME: "text/plain", Data: []byte("hello")}
	rec := httptest.NewRecorder()
	writeClipboardResponse(rec, httptest.NewRequest(http.MethodGet, "/clipboard", nil), item)
	if rec.Body.String() != "hello" {
		t.Fatalf("unexpected body: %q", rec.Body.String())
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag")
	}
	req := httptest.NewRequest(http.MethodGet, "/clipboard", nil)
	req.Header.Set("If-None-Match", etag)
	rec = httptest.NewRecorder()
	writeClipboardResponse(rec, req, item)
	if rec.Code != http.StatusNotModified {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestWriteClipboardResponseJSONAndFile(t *testing.T) {
	item := network.ClipboardItem{Type: network.VncClipboard_file, Name: "../test.bin", Data: []byte{1, 2, 3}}
	rec := httptest.NewRecorder()
	writeClipboardResponse(rec, httptest.NewRequest(http.MethodGet, "/clipboard?format=json", nil), item)
	var got network.ClipboardItem
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if string(got.Data) != string(item.Data) || got.Name != item.Name {
		t.Fatalf("unexpected JSON item: %#v", got)
	}

	rec = httptest.NewRecorder()
	writeClipboardResponse(rec, httptest.NewRequest(http.MethodGet, "/clipboard", nil), item)
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "test.bin") ||
		strings.Contains(rec.Header().Get("Content-Disposition"), "..") {
		t.Fatalf("unsafe content disposition: %q", rec.Header().Get("Content-Disposition"))
	}
	if base64.StdEncoding.EncodeToString(rec.Body.Bytes()) != base64.StdEncoding.EncodeToString(item.Data) {
		t.Fatal("file response mismatch")
	}
}

func TestDispatchClipboardUsesRequestIDAndDirection(t *testing.T) {
	v := &VNC{
		clipboardGetWaiters: make(map[uint64]chan *network.VncClipboard),
		clipboardSetWaiters: make(map[uint64]chan *network.VncClipboard),
	}
	// Both sides allocate request ids independently, so the same numeric id
	// can exist in both directions at once.
	requestID := v.clipboardRequestID.Add(1)
	getResponses := make(chan *network.VncClipboard, 2)
	setResponses := make(chan *network.VncClipboard, 2)
	v.clipboardGetWaiters[requestID] = getResponses
	v.clipboardSetWaiters[requestID] = setResponses

	v.dispatchClipboard(&network.VncClipboard{RequestId: requestID})
	select {
	case <-getResponses:
		t.Fatal("request without response flag was delivered")
	case <-setResponses:
		t.Fatal("request without response flag was delivered")
	default:
	}

	getReply := &network.VncClipboard{RequestId: requestID, Response: true}
	v.dispatchClipboard(getReply)
	if got := <-getResponses; got != getReply {
		t.Fatal("GET response was not delivered to the GET waiter")
	}
	select {
	case <-setResponses:
		t.Fatal("GET response was delivered to the SET waiter")
	default:
	}

	setReply := &network.VncClipboard{RequestId: requestID, Response: true, Ack: true}
	v.dispatchClipboard(setReply)
	if got := <-setResponses; got != setReply {
		t.Fatal("SET ack was not delivered to the SET waiter")
	}
	select {
	case <-getResponses:
		t.Fatal("SET ack was delivered to the GET waiter")
	default:
	}
}
