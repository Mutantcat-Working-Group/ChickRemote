package code

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/lwch/logging"
	"org.mutantcat.chickreomte/code/network"
	"org.mutantcat.chickreomte/code/utils"
)

func (ws *Workspace) handleRequest(msg *network.Msg) {
	defer utils.Recover("handleRequest")
	req := msg.GetCsreq()
	if req == nil {
		return
	}
	total := req.GetBodyTotal()
	if total == 0 { // compatibility with the original single-message request
		total = 1
	}
	if total > maxRequestFragments || req.GetBodyIndex() >= total {
		ws.sendRequestError(req.GetRequestId(), http.StatusRequestEntityTooLarge, "invalid code-server body fragment")
		return
	}

	ws.Lock()
	if ws.assemblies == nil {
		ws.Unlock()
		return
	}
	assembly := ws.assemblies[req.GetRequestId()]
	if assembly == nil {
		if ws.activeRequests >= maxConcurrentRequests {
			ws.Unlock()
			ws.sendRequestError(req.GetRequestId(), http.StatusServiceUnavailable, "too many concurrent code-server requests")
			return
		}
		var err error
		assembly, err = newRequestAssembly(total)
		if err != nil {
			ws.Unlock()
			ws.sendRequestError(req.GetRequestId(), http.StatusRequestEntityTooLarge, err.Error())
			return
		}
		ws.assemblies[req.GetRequestId()] = assembly
		ws.activeRequests++
		ws.assemblyTimers[req.GetRequestId()] = time.AfterFunc(requestAssemblyTimeout, func() {
			ws.expireRequest(req.GetRequestId(), assembly)
		})
	} else if assembly.total != total {
		ws.discardAssemblyLocked(req.GetRequestId())
		ws.Unlock()
		ws.sendRequestError(req.GetRequestId(), http.StatusBadRequest, "inconsistent code-server body fragment total")
		return
	}

	if req.GetMethod() != "" {
		if assembly.method != "" && assembly.method != req.GetMethod() {
			ws.discardAssemblyLocked(req.GetRequestId())
			ws.Unlock()
			ws.sendRequestError(req.GetRequestId(), http.StatusBadRequest, "inconsistent code-server request method")
			return
		}
		assembly.method = req.GetMethod()
	}
	if req.GetUri() != "" {
		if assembly.uri != "" && assembly.uri != req.GetUri() {
			ws.discardAssemblyLocked(req.GetRequestId())
			ws.Unlock()
			ws.sendRequestError(req.GetRequestId(), http.StatusBadRequest, "inconsistent code-server request URI")
			return
		}
		assembly.uri = req.GetUri()
	}
	if len(req.GetHeader()) > 0 {
		if assembly.header != nil {
			ws.discardAssemblyLocked(req.GetRequestId())
			ws.Unlock()
			ws.sendRequestError(req.GetRequestId(), http.StatusBadRequest, "duplicate code-server request metadata")
			return
		}
		assembly.header = make(http.Header)
		for key, values := range req.GetHeader() {
			for _, value := range values.GetValues() {
				assembly.header.Add(key, value)
			}
		}
	}
	if !validAssemblyBufferSize(ws.assemblyBytes, len(req.GetBody())) {
		ws.discardAssemblyLocked(req.GetRequestId())
		ws.Unlock()
		ws.sendRequestError(req.GetRequestId(), http.StatusRequestEntityTooLarge, "code-server assembly buffer budget exceeded")
		return
	}
	if err := assembly.add(req.GetBodyIndex(), req.GetBody()); err != nil {
		ws.discardAssemblyLocked(req.GetRequestId())
		ws.Unlock()
		status := http.StatusBadRequest
		if errors.Is(err, errRequestBodyTooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		ws.sendRequestError(req.GetRequestId(), status, err.Error())
		return
	}
	ws.assemblyBytes += len(req.GetBody())
	if !assembly.complete() {
		ws.Unlock()
		return
	}
	if assembly.method == "" || assembly.uri == "" {
		ws.discardAssemblyLocked(req.GetRequestId())
		ws.Unlock()
		ws.sendRequestError(req.GetRequestId(), http.StatusBadRequest, "missing code-server request metadata")
		return
	}
	body := assembly.bytes()
	method, uri, header := assembly.method, assembly.uri, assembly.header
	if timer := ws.assemblyTimers[req.GetRequestId()]; timer != nil {
		timer.Stop()
		delete(ws.assemblyTimers, req.GetRequestId())
	}
	delete(ws.assemblies, req.GetRequestId())
	ws.Unlock()

	go func() {
		defer ws.releaseRequestBytes(len(body))
		defer ws.releaseRequest()
		ws.executeRequest(req.GetRequestId(), method, uri, header, body)
	}()
}

func (ws *Workspace) discardAssemblyLocked(requestID uint64) {
	if timer := ws.assemblyTimers[requestID]; timer != nil {
		timer.Stop()
		delete(ws.assemblyTimers, requestID)
	}
	if assembly, exists := ws.assemblies[requestID]; exists {
		delete(ws.assemblies, requestID)
		ws.assemblyBytes -= assembly.size
		if ws.assemblyBytes < 0 {
			ws.assemblyBytes = 0
		}
		if ws.activeRequests > 0 {
			ws.activeRequests--
		}
	}
}

func (ws *Workspace) expireRequest(requestID uint64, expected *requestAssembly) {
	ws.Lock()
	if ws.assemblies[requestID] != expected {
		ws.Unlock()
		return
	}
	ws.discardAssemblyLocked(requestID)
	ws.Unlock()
	ws.sendRequestError(requestID, http.StatusRequestTimeout, "code-server request body assembly timed out")
}

func (ws *Workspace) sendRequestError(requestID uint64, status int, message string) {
	if ws.remote == nil {
		return
	}
	send, err := ws.remote.SendCodeResponseHeaderWithError(ws.target, ws.id, requestID, uint32(status), nil)
	ws.recordSent(send)
	if err != nil {
		logging.Error("send code-server error header [%s] [%s]: %v", ws.id, ws.name, err)
		ws.Close(false)
		return
	}
	send, err = ws.remote.SendCodeResponseBodyWithError(ws.target, ws.id, requestID, 0, false, true, []byte(message))
	ws.recordSent(send)
	if err != nil {
		logging.Error("send code-server error body [%s] [%s]: %v", ws.id, ws.name, err)
		ws.Close(false)
	}
}

func (ws *Workspace) executeRequest(requestID uint64, method, uri string, header http.Header, body []byte) {
	defer utils.Recover("executeRequest")
	ctx := ws.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	request, err := http.NewRequestWithContext(ctx, method, "http://unix"+uri, bytes.NewReader(body))
	if err != nil {
		logging.Error("build request [%s] [%s]: %v", ws.id, ws.name, err)
		ws.sendRequestError(requestID, http.StatusInternalServerError, err.Error())
		return
	}
	for key, values := range header {
		for _, value := range values {
			request.Header.Add(key, value)
		}
	}
	response, err := ws.cli.Do(request)
	if err != nil {
		logging.Error("call request [%s] [%s] [%s]: %v", ws.id, ws.name, uri, err)
		ws.sendRequestError(requestID, http.StatusInternalServerError, err.Error())
		return
	}
	defer response.Body.Close()
	send, err := ws.remote.SendCodeResponseHeaderWithError(ws.target, ws.id, requestID, uint32(response.StatusCode), response.Header)
	ws.recordSent(send)
	if err != nil {
		logging.Error("send code-server response header [%s] [%s]: %v", ws.id, ws.name, err)
		ws.Close(false)
		return
	}
	buf := make([]byte, maxCodeFragmentSize)
	var idx uint32
	for {
		n, readErr := response.Body.Read(buf)
		if readErr != nil {
			if readErr == io.EOF {
				send, err := ws.remote.SendCodeResponseBodyWithError(ws.target, ws.id, requestID, idx, true, true, buf[:n])
				ws.recordSent(send)
				if err != nil {
					logging.Error("send code-server response body [%s] [%s]: %v", ws.id, ws.name, err)
					ws.Close(false)
				}
				return
			}
			send, err := ws.remote.SendCodeResponseBodyWithError(ws.target, ws.id, requestID, idx, false, true, []byte(readErr.Error()))
			ws.recordSent(send)
			if err != nil {
				logging.Error("send code-server response body [%s] [%s]: %v", ws.id, ws.name, err)
				ws.Close(false)
			}
			logging.Error("call request [%s] [%s] [%s] read response data: %v", ws.id, ws.name, uri, readErr)
			return
		}
		send, err := ws.remote.SendCodeResponseBodyWithError(ws.target, ws.id, requestID, idx, true, false, buf[:n])
		ws.recordSent(send)
		if err != nil {
			logging.Error("send code-server response body [%s] [%s]: %v", ws.id, ws.name, err)
			ws.Close(false)
			return
		}
		idx++
	}
}

func (ws *Workspace) handleConnect(msg *network.Msg) {
	defer utils.Recover("handleConnect")

	connect := msg.GetCsconn()
	hdr := make(http.Header)
	for key, values := range connect.GetHeader() {
		for _, value := range values.GetValues() {
			hdr.Add(key, value)
		}
	}

	remote, resp, err := ws.dailer.Dial("ws://unix"+connect.GetUri(), hdr)
	if err != nil {
		logging.Error("dial websocket [%s] [%s]: %v", ws.id, ws.name, err)
		send := ws.remote.SendCodeResponseConnect(ws.target, ws.id, connect.GetRequestId(),
			false, err.Error(), nil)
		ws.recordSent(send)
		return
	}
	defer remote.Close()
	defer resp.Body.Close()
	stopKeepalive := keepWebsocketAlive(remote, codeWSPingInterval, codeWSReadTimeout)
	defer stopKeepalive()
	send := ws.remote.SendCodeResponseConnect(ws.target, ws.id, connect.GetRequestId(),
		true, "", resp.Header)
	ws.recordSent(send)

	var wg sync.WaitGroup

	wg.Add(2)
	go ws.ws2remote(&wg, connect.GetRequestId(), remote)
	go ws.remote2ws(&wg, connect.GetRequestId(), remote)
	wg.Wait()
}

func (ws *Workspace) ws2remote(wg *sync.WaitGroup, reqID uint64, conn *websocket.Conn) {
	defer wg.Done()
	defer conn.Close()
	defer ws.closeMessage(reqID)
	for {
		t, data, err := conn.ReadMessage()
		if err != nil {
			logging.Error("read_message [%s] [%s]: %v", ws.id, ws.name, err)
			ws.SendData(reqID, false, websocket.TextMessage, []byte(err.Error()))
			return
		}
		ws.SendData(reqID, true, t, data)
	}
}

// SendData send websocket data
func (ws *Workspace) SendData(reqID uint64, ok bool, t int, body []byte) {
	for i := 0; i < len(body); i += 32 * 1024 {
		end := i + 32*1024
		if end > len(body) {
			end = len(body)
		}
		send := ws.remote.SendCodeData(ws.target, ws.id, reqID,
			ok, t, body[i:end])
		ws.recordSent(send)
	}
}

func (ws *Workspace) remote2ws(wg *sync.WaitGroup, reqID uint64, conn *websocket.Conn) {
	defer wg.Done()
	defer conn.Close()
	defer ws.closeMessage(reqID)
	ch := ws.chanResponse(reqID)
	for {
		msg := <-ch
		if msg == nil {
			return
		}
		if msg.GetXType() != network.Msg_code_data {
			logging.Error("got invalid message type [%s] [%s]: %s",
				ws.id, ws.name, msg.GetXType().String())
			return
		}
		data := msg.GetCsdata()
		if !data.GetOk() {
			logging.Error("read message [%s] [%s]: %s",
				ws.id, ws.name, string(data.GetData()))
			return
		}
		err := conn.WriteMessage(int(data.GetType()), data.GetData())
		if err != nil {
			logging.Error("write_message [%s] [%s]: %v", ws.id, ws.name, err)
			return
		}
	}
}
