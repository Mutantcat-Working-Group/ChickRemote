package code

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/lwch/logging"
	"org.mutantcat.chickreomte/code/network"
)

// SendRequest send request from local node. Bodies are split into fragments
// that fit the existing code_request transport without truncation.
func (ws *Workspace) SendRequest(r *http.Request) (uint64, error) {
	if err := checkRequestBodySize(r.ContentLength); err != nil {
		return 0, err
	}
	reqID := atomic.AddUint64(&ws.requestID, 1)
	var body []byte
	if r.Body != nil {
		var err error
		body, err = io.ReadAll(io.LimitReader(r.Body, maxCodeRequestBody+1))
		if err != nil {
			logging.Error("send request for workspace [%s] [%s]: %v", ws.id, ws.name, err)
			return 0, err
		}
	}
	if err := checkRequestBodySize(int64(len(body))); err != nil {
		return 0, err
	}
	ws.Lock()
	ws.onMessage[reqID] = make(chan *network.Msg, 1024)
	ws.Unlock()
	send, err := sendRequestFragments(r.Context(), ws.remote, ws.target, ws.id, reqID,
		r.Method, r.URL.RequestURI(), body, r.Header)
	ws.recordSent(send)
	if err != nil {
		ws.closeMessage(reqID)
		logging.Error("send request for workspace [%s] [%s]: %v", ws.id, ws.name, err)
		return 0, err
	}
	return reqID, nil
}

// SendConnect send websocket connect action from local node
func (ws *Workspace) SendConnect(r *http.Request) (uint64, error) {
	reqID := atomic.AddUint64(&ws.requestID, 1)
	ws.Lock()
	ws.onMessage[reqID] = make(chan *network.Msg, 1024)
	ws.Unlock()

	hdr := make(http.Header)
	for key, values := range r.Header {
		if strings.HasPrefix(key, "Sec-") {
			continue
		}
		for _, value := range values {
			hdr.Add(key, value)
		}
	}

	hdr.Del("Connection")
	hdr.Del("Upgrade")

	send, err := sendConnect(r.Context(), ws.remote, ws.target, ws.id, reqID,
		r.URL.RequestURI(), hdr)
	ws.recordSent(send)
	if err != nil {
		ws.closeMessage(reqID)
		return 0, err
	}
	return reqID, nil
}

type codeConnectSender interface {
	SendCodeConnectWithError(to, linkID string, requestID uint64, uri string, header http.Header) (uint64, error)
}

func sendConnect(ctx context.Context, sender codeConnectSender, to, linkID string,
	requestID uint64, uri string, header http.Header) (uint64, error) {
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	default:
	}
	send, err := sender.SendCodeConnectWithError(to, linkID, requestID, uri, header)
	if err != nil {
		return send, err
	}
	if send == 0 {
		return 0, errCodeRequestNotSent
	}
	return send, nil
}
