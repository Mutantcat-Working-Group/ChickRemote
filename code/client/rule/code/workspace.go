package code

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/lwch/logging"
	"google.golang.org/protobuf/proto"
	"org.mutantcat.chickreomte/code/client/conn"
	"org.mutantcat.chickreomte/code/network"
	"org.mutantcat.chickreomte/code/utils"
)

var errWaitingTimeout = errors.New("waiting for code-server startup more than 1 minute")

// Workspace workspace of code-server
type Workspace struct {
	// Keep 64-bit atomics aligned on 32-bit platforms.
	lastActivity int64
	requestID    uint64
	sync.RWMutex
	closeOnce  sync.Once
	listenOnce sync.Once
	parent     *Code
	id         string
	target     string
	name       string
	exec       *exec.Cmd
	cli        *http.Client
	dailer     websocket.Dialer
	remote     *conn.Conn
	ctx        context.Context
	cancel     context.CancelFunc
	// runtime
	statsMu        sync.RWMutex
	sendBytes      uint64
	recvBytes      uint64
	sendPacket     uint64
	recvPacket     uint64
	onListen       chan struct{}
	onMessage      map[uint64]chan *network.Msg
	assemblies     map[uint64]*requestAssembly
	assemblyTimers map[uint64]*time.Timer
	assemblyBytes  int
	activeRequests int
}

func newWorkspace(parent *Code, id, name, target string, remote *conn.Conn) *Workspace {
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, "\\", "_")
	if name == "." || name == ".." || name == "" {
		name = "workspace"
	}
	ctx, cancel := context.WithCancel(context.Background())
	ws := &Workspace{
		parent:         parent,
		id:             id,
		target:         target,
		name:           name,
		remote:         remote,
		ctx:            ctx,
		cancel:         cancel,
		onListen:       make(chan struct{}),
		onMessage:      make(map[uint64]chan *network.Msg),
		assemblies:     make(map[uint64]*requestAssembly),
		assemblyTimers: make(map[uint64]*time.Timer),
	}
	ws.touch()
	return ws
}

func (ws *Workspace) touch() {
	atomic.StoreInt64(&ws.lastActivity, time.Now().UnixNano())
}

func (ws *Workspace) reserveRequest() bool {
	ws.Lock()
	defer ws.Unlock()
	if ws.activeRequests >= maxConcurrentRequests {
		return false
	}
	ws.activeRequests++
	return true
}

func (ws *Workspace) releaseRequest() {
	ws.Lock()
	if ws.activeRequests > 0 {
		ws.activeRequests--
	}
	ws.Unlock()
}

func (ws *Workspace) releaseRequestBytes(n int) {
	ws.Lock()
	if ws.assemblyBytes >= n {
		ws.assemblyBytes -= n
	} else {
		ws.assemblyBytes = 0
	}
	ws.Unlock()
}

// GetID get link id
func (ws *Workspace) GetID() string {
	return ws.id
}

// GetBytes get send and recv bytes
func (ws *Workspace) GetBytes() (uint64, uint64) {
	ws.statsMu.RLock()
	defer ws.statsMu.RUnlock()
	return ws.recvBytes, ws.sendBytes
}

// GetPackets get send and recv packets
func (ws *Workspace) GetPackets() (uint64, uint64) {
	ws.statsMu.RLock()
	defer ws.statsMu.RUnlock()
	return ws.recvPacket, ws.sendPacket
}

func (ws *Workspace) recordSent(n uint64) {
	ws.statsMu.Lock()
	defer ws.statsMu.Unlock()
	ws.sendBytes += n
	ws.sendPacket++
}

func (ws *Workspace) recordReceived(n uint64) {
	ws.statsMu.Lock()
	defer ws.statsMu.Unlock()
	ws.recvBytes += n
	ws.recvPacket++
}

func workspaceWorkdir(dir, name, id string) string {
	return filepath.Join(dir, name, id)
}

// Exec execute code-server
func (ws *Workspace) Exec(dir string) error {
	workdir := workspaceWorkdir(dir, ws.name, ws.id)
	err := os.MkdirAll(workdir, 0755)
	if err != nil {
		logging.Error("can not create work dir[%s]: %v", workdir, err)
		return err
	}
	sockDir := filepath.Join(workdir, ws.id+".sock")
	logging.Info("EXTENSIONS_GALLERY=%s", os.Getenv("EXTENSIONS_GALLERY"))
	ws.exec = exec.Command("code-server",
		"--auth", "none",
		"--socket", sockDir,
		"--user-data-dir", filepath.Join(workdir, "data"),
		"--extensions-dir", filepath.Join(workdir, "extensions"),
		"--config", filepath.Join(workdir, "conf"))
	ws.exec.Env = os.Environ()
	stdout, err := ws.exec.StdoutPipe()
	if err != nil {
		logging.Error("can not get stdout pipe for link [%s] name [%s]", ws.id, ws.name)
		return err
	}
	stderr, err := ws.exec.StderrPipe()
	if err != nil {
		logging.Error("can not get stderr pipe for link [%s] name [%s]", ws.id, ws.name)
		return err
	}
	err = ws.exec.Start()
	if err != nil {
		logging.Error("can not start code-server for link [%s] name [%s]", ws.id, ws.name)
		return err
	}
	go func() {
		err := ws.exec.Wait()
		if err != nil {
			logging.Error("code-server [%s] [%s] exited: %v", ws.id, ws.name, err)
			return
		}
		logging.Info("code-server for link [%s] name [%s] exited", ws.id, ws.name)
	}()
	ws.cli = newCodeHTTPClient(sockDir)
	ws.dailer = newCodeWebsocketDialer(sockDir)
	go ws.log(stdout, stderr)
	select {
	case <-time.After(time.Minute):
		return errWaitingTimeout
	case <-ws.ctx.Done():
		return ws.ctx.Err()
	case <-ws.onListen:
		return nil
	}
}

// Close close workspace
func (ws *Workspace) Close(send bool) {
	ws.closeOnce.Do(func() {
		if ws.cancel != nil {
			ws.cancel()
		}
		if ws.cli != nil {
			ws.cli.CloseIdleConnections()
		}
		if ws.exec != nil && ws.exec.Process != nil {
			ws.exec.Process.Kill()
		}
		if send && ws.remote != nil {
			ws.remote.SendDisconnect(ws.target, ws.id)
		}
		if ws.parent != nil {
			ws.parent.remove(ws.id)
		}
		if ws.remote != nil {
			ws.remote.ChanClose(ws.id)
		}
		ws.Lock()
		for id, ch := range ws.onMessage {
			close(ch)
			delete(ws.onMessage, id)
		}
		for id, timer := range ws.assemblyTimers {
			timer.Stop()
			delete(ws.assemblyTimers, id)
		}
		ws.assemblies = nil
		ws.assemblyBytes = 0
		ws.activeRequests = 0
		ws.Unlock()
	})
}

func (ws *Workspace) log(stdout, stderr io.ReadCloser) {
	defer stdout.Close()
	defer stderr.Close()

	var wg sync.WaitGroup
	wg.Add(2)

	watch := func(target io.Reader) {
		defer wg.Done()
		s := bufio.NewScanner(target)
		for s.Scan() {
			if strings.Contains(s.Text(), "listening on") &&
				strings.Contains(s.Text(), ws.id+".sock") {
				ws.listenOnce.Do(func() { close(ws.onListen) })
			}
			logging.Info("code-server [%s] [%s]: %s", ws.id, ws.name, s.Text())
		}
	}

	go watch(stdout)
	go watch(stderr)
	wg.Wait()
}

// Forward forward data from remote node
func (ws *Workspace) Forward() {
	go ws.remoteRead()
}

func (ws *Workspace) remoteRead() {
	defer utils.Recover("remoteRead")
	defer ws.Close(true)
	ch := ws.remote.ChanRead(ws.id)
	for {
		msg := <-ch
		if msg == nil {
			return
		}
		data, _ := proto.Marshal(msg)
		ws.recordReceived(uint64(len(data)))
		ws.touch()
		switch msg.GetXType() {
		case network.Msg_code_request:
			ws.handleRequest(msg)
		case network.Msg_code_connect:
			ws.Lock()
			ws.onMessage[msg.GetCsconn().GetRequestId()] = make(chan *network.Msg, 1024)
			ws.Unlock()
			go ws.handleConnect(msg)
		case network.Msg_code_data:
			ws.writeMessage(msg.GetCsdata().GetRequestId(), msg)
		}
	}
}

func (ws *Workspace) closeMessage(reqID uint64) {
	ws.Lock()
	if ch, ok := ws.onMessage[reqID]; ok {
		close(ch)
		delete(ws.onMessage, reqID)
	}
	ws.Unlock()
}

func (ws *Workspace) localRead() {
	defer utils.Recover("localRead")
	defer ws.Close(true)
	ch := ws.remote.ChanRead(ws.id)
	for {
		msg := <-ch
		if msg == nil {
			return
		}
		data, _ := proto.Marshal(msg)
		ws.recordReceived(uint64(len(data)))
		ws.touch()
		switch msg.GetXType() {
		case network.Msg_code_response_hdr:
			ws.writeMessage(msg.GetCsrepHdr().GetRequestId(), msg)
		case network.Msg_code_response_body:
			ws.writeMessage(msg.GetCsrepBody().GetRequestId(), msg)
		case network.Msg_code_connect_response:
			ws.writeMessage(msg.GetCsconnRep().GetRequestId(), msg)
		case network.Msg_code_data:
			ws.writeMessage(msg.GetCsdata().GetRequestId(), msg)
		}
	}
}

func (ws *Workspace) writeMessage(reqID uint64, msg *network.Msg) {
	defer utils.Recover("writeMessage")
	ws.RLock()
	defer ws.RUnlock()
	ch := ws.onMessage[reqID]
	if ch != nil {
		select {
		case ch <- msg:
		case <-time.After(ws.parent.writeTimeout):
			logging.Error("code-server [%s] [%s]: message %s droped",
				ws.id, ws.name, msg.GetXType().String())
		}
	}
}

func (ws *Workspace) chanResponse(reqID uint64) <-chan *network.Msg {
	ws.RLock()
	defer ws.RUnlock()
	if ch := ws.onMessage[reqID]; ch != nil {
		return ch
	}
	ch := make(chan *network.Msg)
	close(ch)
	return ch
}

func (ws *Workspace) onResponse(reqID uint64) *network.Msg {
	return ws.onResponseContext(context.Background(), reqID)
}

func (ws *Workspace) onResponseContext(ctx context.Context, reqID uint64) *network.Msg {
	ws.RLock()
	ch := ws.onMessage[reqID]
	ws.RUnlock()
	if ch != nil {
		timer := time.NewTimer(ws.parent.readTimeout)
		defer timer.Stop()
		select {
		case msg := <-ch:
			return msg
		case <-ctx.Done():
			return nil
		case <-timer.C:
			logging.Info("code-server [%s] [%s]: waiting for request %d timeout",
				ws.id, ws.name, reqID)
			return nil
		}
	}
	return nil
}
