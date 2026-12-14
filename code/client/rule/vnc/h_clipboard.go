package vnc

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"org.mutantcat.chickreomte/code/client/conn"
	"org.mutantcat.chickreomte/code/network"
)

const clipboardHTTPTimeout = 6 * time.Second

func (v *VNC) dispatchClipboard(chunk *network.VncClipboard) {
	if chunk == nil || !chunk.GetResponse() {
		return
	}
	v.clipboardMu.Lock()
	responses := v.clipboardGetWaiters[chunk.GetRequestId()]
	if chunk.GetAck() {
		responses = v.clipboardSetWaiters[chunk.GetRequestId()]
	}
	v.clipboardMu.Unlock()
	if responses == nil {
		return
	}
	select {
	case responses <- chunk:
	default:
	}
}

// Clipboard gets or sets text, PNG images and a single file.
func (v *VNC) Clipboard(conn *conn.Conn, w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		v.getClipboard(conn, w, r)
	case http.MethodPost:
		v.setClipboard(conn, w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (v *VNC) getClipboard(conn *conn.Conn, w http.ResponseWriter, r *http.Request) {
	link := v.GetLink()
	if link == nil {
		http.NotFound(w, r)
		return
	}
	requestID := v.clipboardRequestID.Add(1)
	responses := make(chan *network.VncClipboard, 1024)
	v.clipboardMu.Lock()
	if v.clipboardGetWaiters == nil {
		v.clipboardGetWaiters = make(map[uint64]chan *network.VncClipboard)
	}
	v.clipboardGetWaiters[requestID] = responses
	v.clipboardMu.Unlock()
	defer func() {
		v.clipboardMu.Lock()
		delete(v.clipboardGetWaiters, requestID)
		v.clipboardMu.Unlock()
	}()
	if _, err := conn.SendVNCClipboardRequest(link.target, link.id, requestID); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	assembler := network.NewVNCClipboardAssembler()
	timer := time.NewTimer(clipboardHTTPTimeout)
	defer timer.Stop()
	for {
		var chunk *network.VncClipboard
		select {
		case chunk = <-responses:
			if chunk == nil {
				http.Error(w, "clipboard connection closed", http.StatusBadGateway)
				return
			}
		case <-r.Context().Done():
			return
		case <-timer.C:
			http.Error(w, "clipboard timeout", http.StatusGatewayTimeout)
			return
		}
		if chunk.GetError() != "" {
			http.Error(w, chunk.GetError(), http.StatusBadGateway)
			return
		}
		item, complete, err := assembler.Add(chunk)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		if !complete {
			continue
		}
		writeClipboardResponse(w, r, item)
		return
	}
}

func writeClipboardResponse(w http.ResponseWriter, r *http.Request, item network.ClipboardItem) {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s\x00%s\x00", item.Type, item.Name, item.MIME)))
	sum = sha256.Sum256(append(sum[:], item.Data...))
	etag := `"` + hex.EncodeToString(sum[:]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if r.URL.Query().Get("text_only") == "1" && item.Type != network.VncClipboard_text {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.URL.Query().Get("format") == "json" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(item)
		return
	}
	if item.Type == network.VncClipboard_text {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write(item.Data)
		return
	}
	contentType := item.MIME
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	if item.Type == network.VncClipboard_file || r.URL.Query().Get("download") == "1" {
		name := filepath.Base(item.Name)
		if name == "." || name == "" {
			name = "clipboard.bin"
		}
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}
	_, _ = w.Write(item.Data)
}

func (v *VNC) setClipboard(conn *conn.Conn, w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, network.MaxVNCClipboardSize+1024*1024)
	if err := r.ParseMultipartForm(network.MaxVNCClipboardSize); err != nil && err != http.ErrNotMultipart {
		http.Error(w, "invalid clipboard form", http.StatusBadRequest)
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()
	link := v.GetLink()
	if link == nil {
		http.NotFound(w, r)
		return
	}
	item := network.ClipboardItem{Type: network.VncClipboard_text, MIME: "text/plain"}
	switch r.FormValue("type") {
	case "", "text":
		item.Data = []byte(r.FormValue("data"))
	case "image", "file":
		file, header, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "clipboard file is required", http.StatusBadRequest)
			return
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, network.MaxVNCClipboardSize+1))
		if err != nil {
			http.Error(w, "read clipboard file", http.StatusBadRequest)
			return
		}
		if len(data) > network.MaxVNCClipboardSize {
			http.Error(w, "clipboard item too large", http.StatusRequestEntityTooLarge)
			return
		}
		item.Data = data
		item.Name = filepath.Base(header.Filename)
		item.MIME = header.Header.Get("Content-Type")
		if item.Name == "." || strings.ContainsRune(item.Name, 0) {
			http.Error(w, "invalid clipboard file name", http.StatusBadRequest)
			return
		}
		if strings.EqualFold(r.FormValue("type"), "image") {
			item.Type = network.VncClipboard_image
			if item.MIME == "" {
				item.MIME = "image/png"
			}
		} else {
			item.Type = network.VncClipboard_file
		}
	default:
		http.Error(w, "unsupported clipboard type", http.StatusBadRequest)
		return
	}
	requestID := v.clipboardRequestID.Add(1)
	responses := make(chan *network.VncClipboard, 1)
	v.clipboardMu.Lock()
	if v.clipboardSetWaiters == nil {
		v.clipboardSetWaiters = make(map[uint64]chan *network.VncClipboard)
	}
	v.clipboardSetWaiters[requestID] = responses
	v.clipboardMu.Unlock()
	defer func() {
		v.clipboardMu.Lock()
		delete(v.clipboardSetWaiters, requestID)
		v.clipboardMu.Unlock()
	}()
	if err := conn.SendVNCClipboardResponse(link.target, link.id, requestID, item); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	timer := time.NewTimer(clipboardHTTPTimeout)
	defer timer.Stop()
	select {
	case ack := <-responses:
		if ack == nil || !ack.GetAck() {
			http.Error(w, "invalid clipboard acknowledgment", http.StatusBadGateway)
			return
		}
		if ack.GetError() != "" {
			http.Error(w, ack.GetError(), http.StatusBadGateway)
			return
		}
	case <-r.Context().Done():
		return
	case <-timer.C:
		http.Error(w, "clipboard set timeout", http.StatusGatewayTimeout)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
}
