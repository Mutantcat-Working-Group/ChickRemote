package conn

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lwch/logging"
	"github.com/lwch/runtime"
	"org.mutantcat.chickreomte/code/client/global"
	"org.mutantcat.chickreomte/code/network"
	"org.mutantcat.chickreomte/code/utils"
)

const dropBlockTimeout = 10 * time.Minute

// Conn connection
type Conn struct {
	sync.RWMutex
	cfg                 *global.Configure            // configure
	conn                *network.Conn                // connection wrap, read write with timeout
	read                map[string]chan *network.Msg // link id => channel
	unknownRead         chan *network.Msg            // read message without link
	onDisconnect        chan string                  // on disconnect channel, the value is clientid
	write               chan *network.Msg            // write queue
	writeResults        sync.Map                     // *network.Msg => chan error
	clipboardTransferID atomic.Uint64
	lockDrop            sync.RWMutex         // drop mutex
	drop                map[string]time.Time // drop cache, drop message when this link is closed
	// runtime
	ctx    context.Context
	cancel context.CancelFunc
}

// New new connection
func New(cfg *global.Configure) *Conn {
	conn := &Conn{
		cfg:          cfg,
		read:         make(map[string]chan *network.Msg),
		unknownRead:  make(chan *network.Msg, 1024),
		onDisconnect: make(chan string, 1024),
		write:        make(chan *network.Msg, 10*1024*1024),
		drop:         make(map[string]time.Time),
	}
	runtime.Assert(conn.connect())
	conn.ctx, conn.cancel = context.WithCancel(context.Background())
	go conn.loopRead()
	go conn.loopWrite()
	go conn.keepalive()
	go conn.checkDrop()
	return conn
}

// connect connect server and complete the challenge-response handshake.
func (conn *Conn) connect() error {
	return conn.connectWithTimeout(10 * time.Second)
}

func (conn *Conn) connectWithTimeout(timeout time.Duration) error {
	if timeout <= 0 {
		return errors.New("connect timeout must be positive")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	dialer := &net.Dialer{Timeout: timeout}
	var dial net.Conn
	var err error
	if conn.cfg.UseSSL {
		tlsConfig := &tls.Config{InsecureSkipVerify: conn.cfg.SSLInsecure}
		if conn.cfg.SSLInsecure { // preserve the existing no-SNI behavior
			var rawConn net.Conn
			rawConn, err = dialer.DialContext(ctx, "tcp", conn.cfg.Server)
			if err == nil {
				tlsConn := tls.Client(rawConn, tlsConfig)
				if handshakeErr := tlsConn.HandshakeContext(ctx); handshakeErr != nil {
					rawConn.Close()
					err = handshakeErr
				} else {
					dial = tlsConn
				}
			}
		} else {
			tlsDialer := &tls.Dialer{NetDialer: dialer, Config: tlsConfig}
			dial, err = tlsDialer.DialContext(ctx, "tcp", conn.cfg.Server)
		}
	} else {
		dial, err = dialer.DialContext(ctx, "tcp", conn.cfg.Server)
	}
	if err != nil {
		logging.Error("dial: %v", err)
		return err
	}
	deadline, _ := ctx.Deadline()
	if err = dial.SetDeadline(deadline); err != nil {
		dial.Close()
		return err
	}
	cn := network.NewConn(dial)
	remaining := time.Until(deadline)
	if remaining <= 0 {
		cn.Close()
		return context.DeadlineExceeded
	}
	if err = writeHandshakeWithTimeout(cn, conn.cfg, remaining); err != nil {
		cn.Close()
		logging.Error("write handshake: %v", err)
		return err
	}
	if err = dial.SetDeadline(time.Time{}); err != nil {
		cn.Close()
		return err
	}
	logging.Info("%s connected", conn.cfg.Server)
	conn.conn = cn
	return nil
}

func (conn *Conn) close() {
	if conn.conn != nil {
		conn.conn.Close()
	}
	conn.Lock()
	for id, ch := range conn.read {
		close(ch)
		delete(conn.read, id)
	}
	conn.Unlock()
}

// writeHandshake validates the server challenge and sends a signed response.
func writeHandshake(conn *network.Conn, cfg *global.Configure) error {
	return writeHandshakeWithTimeout(conn, cfg, 5*time.Second)
}

func writeHandshakeWithTimeout(conn *network.Conn, cfg *global.Configure, timeout time.Duration) error {
	if cfg == nil || cfg.ID == "" || cfg.Hasher == nil {
		return errors.New("handshake requires a client id and secret")
	}
	deadline := time.Now().Add(timeout)
	challenge, _, err := conn.ReadMessage(time.Until(deadline))
	if err != nil {
		return err
	}
	if challenge.GetXType() != network.Msg_handshake_challenge || challenge.GetFrom() != "server" {
		return errors.New("invalid handshake challenge")
	}
	hsp := challenge.GetHsp()
	if hsp == nil || len(hsp.GetNonce()) != 32 || hsp.GetProtocol() != network.HandshakeProtocol {
		return errors.New("invalid handshake challenge")
	}
	timestamp := time.Now().Unix()
	msg := network.Msg{
		XType: network.Msg_handshake,
		From:  cfg.ID,
		To:    "server",
		Payload: &network.Msg_Hsp{Hsp: &network.HandshakePayload{
			Enc:       cfg.Hasher.SignHandshake(hsp.GetNonce(), cfg.ID, timestamp),
			Nonce:     append([]byte(nil), hsp.GetNonce()...),
			ClientId:  cfg.ID,
			Timestamp: timestamp,
			Protocol:  network.HandshakeProtocol,
		}},
	}
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return context.DeadlineExceeded
	}
	return conn.WriteMessage(&msg, remaining)
}

// isDrop check the message is dropped by linkid
func (conn *Conn) isDrop(linkID string) bool {
	conn.lockDrop.RLock()
	defer conn.lockDrop.RUnlock()
	_, ok := conn.drop[linkID]
	return ok
}

// addDrop add to drop queue
func (conn *Conn) addDrop(linkID string) {
	conn.lockDrop.Lock()
	defer conn.lockDrop.Unlock()
	conn.drop[linkID] = time.Now().Add(dropBlockTimeout)
}

// getChan get read channel by linkid
func (conn *Conn) getChan(linkID string) chan *network.Msg {
	conn.RLock()
	ch := conn.read[linkID]
	conn.RUnlock()
	if ch == nil {
		ch = conn.unknownRead
	}
	return ch
}

// hookDispatch hook message before dispatcher
func (conn *Conn) hookDispatch(msg *network.Msg) bool {
	switch msg.GetXType() {
	// if disconnected add linkid to drop list, and break the handle chain
	case network.Msg_disconnect:
		conn.ChanClose(msg.GetLinkId())
		logging.Info("connection %s disconnected", msg.GetLinkId())
		return false
	}
	return true
}

// handleLinkedMessage linked message handler, return false means break read loop
func (conn *Conn) handleLinkedMessage(msg *network.Msg) bool {
	linkID := msg.GetLinkId()
	if conn.isDrop(linkID) {
		return true
	}
	if !conn.hookDispatch(msg) {
		return true
	}
	// Keep the read lock until delivery completes so ChanClose cannot close
	// a channel while a sender is using it.
	conn.RLock()
	defer conn.RUnlock()
	ch := conn.read[linkID]
	if ch == nil {
		if conn.isDrop(linkID) {
			return true
		}
		ch = conn.unknownRead
	}
	if conn.isDrop(linkID) {
		return true
	}
	select {
	case ch <- msg:
		return true
	default:
	}
	timer := time.NewTimer(conn.cfg.WriteTimeout)
	defer timer.Stop()
	// ChanClose marks the link as dropped before waiting for this read lock.
	// Poll the marker so a closed webview cannot stall the shared relay
	// connection for the full write timeout while its channel is full.
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case ch <- msg:
			return true
		case <-timer.C:
			logging.Error("drop message: %s", msg.GetXType().String())
			conn.addDrop(linkID)
			return true
		case <-ticker.C:
			if conn.isDrop(linkID) {
				return true
			}
		case <-conn.ctx.Done():
			return false
		}
	}
}

// handleUnlinkedMessage unlinked message handler, return false means break read loop
func (conn *Conn) handleUnlinkedMessage(msg *network.Msg) bool {
	// TODO
	return true
}

// loopRead loop read message
func (conn *Conn) loopRead() {
	defer utils.Recover("loopRead")
	defer conn.close()
	defer conn.cancel()
	var timeout int
	run := func(msg *network.Msg) bool {
		timeout = 0
		// skip keepalive message
		if msg.GetXType() == network.Msg_keepalive {
			return true
		}
		logging.Debug("read message %s(%s) from %s",
			msg.GetXType().String(), msg.GetLinkId(), msg.GetFrom())
		linkID := msg.GetLinkId()
		if len(linkID) > 0 {
			return conn.handleLinkedMessage(msg)
		}
		return conn.handleUnlinkedMessage(msg)
	}
	for {
		msg, _, err := conn.conn.ReadMessage(conn.cfg.ReadTimeout)
		if err != nil {
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() && !errors.Is(err, network.ErrIncompleteFrame) {
				timeout++
				if timeout >= 60 {
					logging.Error("too many timeout times")
					return
				}
				continue
			}
			logging.Error("read message: %v", err)
			return
		}
		if !run(msg) {
			return
		}
	}
}

// loopWrite loop write message
func (conn *Conn) loopWrite() {
	defer utils.Recover("loopWrite")
	defer conn.close()
	defer conn.cancel()
	for {
		var msg *network.Msg
		select {
		case msg = <-conn.write:
		case <-conn.ctx.Done():
			return
		}
		msg.From = conn.cfg.ID
		err := conn.conn.WriteMessage(msg, conn.cfg.WriteTimeout)
		if result, ok := conn.writeResults.LoadAndDelete(msg); ok {
			result.(chan error) <- err
		}
		if err != nil {
			logging.Error("write message error on %s: %v",
				conn.cfg.ID, err)
			return
		}
	}
}

// keepalive loop send keepalive message
func (conn *Conn) keepalive() {
	defer utils.Recover("keepalive")
	defer conn.close()
	defer conn.cancel()
	tk := time.NewTicker(10 * time.Second)
	defer tk.Stop()
	for {
		select {
		case <-tk.C:
			conn.SendKeepalive()
		case <-conn.ctx.Done():
			return
		}
	}
}

// AddLink attach read message
func (conn *Conn) AddLink(id string) {
	logging.Info("add link %s", id)
	conn.Lock()
	if _, ok := conn.read[id]; !ok {
		conn.read[id] = make(chan *network.Msg, 1024)
	}
	conn.Unlock()
}

// Requeue requeue for next read
func (conn *Conn) Requeue(id string, msg *network.Msg) {
	if msg == nil {
		return
	}
	conn.RLock()
	defer conn.RUnlock()
	ch := conn.read[id]
	if ch == nil {
		return
	}
	select {
	case ch <- msg:
	case <-time.After(conn.cfg.WriteTimeout):
	case <-conn.ctx.Done():
	}
}

var closedRead = func() chan *network.Msg {
	ch := make(chan *network.Msg)
	close(ch)
	return ch
}()

// ChanRead get read channel from link id
func (conn *Conn) ChanRead(id string) <-chan *network.Msg {
	conn.RLock()
	defer conn.RUnlock()
	if ch := conn.read[id]; ch != nil {
		return ch
	}
	return closedRead
}

// ChanUnknown get channel of unknown link id
func (conn *Conn) ChanUnknown() <-chan *network.Msg {
	return conn.unknownRead
}

// ChanDisconnect get channel of disconnect
func (conn *Conn) ChanDisconnect() <-chan string {
	return conn.onDisconnect
}

// checkDrop clear timeouted drop queue
func (conn *Conn) checkDrop() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-conn.ctx.Done():
			return
		case <-ticker.C:
		}
		conn.lockDrop.Lock()
		for k, t := range conn.drop {
			if time.Now().After(t) {
				delete(conn.drop, k)
			}
		}
		conn.lockDrop.Unlock()
	}
}

// Wait wait for connection closed
func (conn *Conn) Wait() {
	<-conn.ctx.Done()
}

// ChanClose close read chan
func (conn *Conn) ChanClose(id string) {
	// Mark first: dispatch may be blocked delivering to a full link channel
	// while holding the read lock.
	conn.addDrop(id)
	conn.Lock()
	ch := conn.read[id]
	if ch != nil {
		close(ch)
	}
	delete(conn.read, id)
	conn.Unlock()
}
