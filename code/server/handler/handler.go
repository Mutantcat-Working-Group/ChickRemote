package handler

import (
	"crypto/hmac"
	"crypto/rand"
	"net"
	"sync"
	"time"

	"github.com/lwch/logging"
	"org.mutantcat.chickreomte/code/hash"
	"org.mutantcat.chickreomte/code/network"
	"org.mutantcat.chickreomte/code/server/global"
)

type link struct {
	id        string
	t         network.ConnectRequestType
	endPoints [2]*client
}

func (l link) hasEndpoint(cli *client) bool {
	return cli != nil && (l.endPoints[0] == cli || l.endPoints[1] == cli)
}

func (link *link) close() {
	close := func(cli *client) {
		if cli == nil {
			return
		}
		cli.sendClose(link.id)
	}
	close(link.endPoints[0])
	close(link.endPoints[1])
}

// Handler handler
type Handler struct {
	cfg       *global.Configure
	clis      *clients
	lockLinks sync.RWMutex
	links     map[string]link // link id => endpoints
}

// New create handler
func New(cfg *global.Configure) *Handler {
	h := &Handler{
		cfg:   cfg,
		links: make(map[string]link),
	}
	h.clis = newClients(h)
	return h
}

// Handle main loop
func (h *Handler) Handle(conn net.Conn) {
	c := network.NewConn(conn)
	var id string
	defer func() {
		if len(id) > 0 {
			logging.Info("%s disconnected", id)
		}
		c.Close()
	}()
	id, err := h.readHandshake(c)
	if err != nil {
		logging.Error("handshake from %s: %v", c.RemoteAddr().String(), err)
		return
	}
	logging.Info("%s connected", id)

	cli := h.clis.new(id, c)

	go cli.keepalive()

	cli.run()
}

const (
	handshakeChallengeTTL  = 5 * time.Minute
	handshakeTimestampSkew = 5 * time.Minute
)

// readHandshake issues a fresh server nonce and validates the signed response.
func (h *Handler) readHandshake(c *network.Conn) (string, error) {
	nonce, err := newChallenge()
	if err != nil {
		return "", err
	}
	expires := time.Now().Add(handshakeChallengeTTL)
	challenge := &network.Msg{
		XType: network.Msg_handshake_challenge,
		From:  "server",
		Payload: &network.Msg_Hsp{Hsp: &network.HandshakePayload{
			Nonce:    nonce,
			Protocol: network.HandshakeProtocol,
		}},
	}
	if err := c.WriteMessage(challenge, 5*time.Second); err != nil {
		return "", err
	}
	msg, _, err := c.ReadMessage(5 * time.Second)
	if err != nil {
		return "", err
	}
	if msg.GetXType() != network.Msg_handshake {
		return "", errNotHandshake
	}
	return h.validateHandshake(msg, nonce, expires)
}

func newChallenge() ([]byte, error) {
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return nonce, nil
}

func (h *Handler) validateHandshake(msg *network.Msg, expectedNonce []byte, expires time.Time) (string, error) {
	hsp := msg.GetHsp()
	if hsp == nil || hsp.GetProtocol() != network.HandshakeProtocol ||
		len(hsp.GetNonce()) == 0 || hsp.GetClientId() == "" ||
		msg.GetFrom() != hsp.GetClientId() {
		return "", errInvalidHandshake
	}
	timestamp := time.Unix(hsp.GetTimestamp(), 0)
	delta := time.Since(timestamp)
	if delta < -handshakeTimestampSkew || delta > handshakeTimestampSkew {
		return "", errInvalidHandshake
	}

	if !hmac.Equal(hsp.GetNonce(), expectedNonce) || time.Now().After(expires) {
		return "", errInvalidHandshake
	}

	hasher := h.handshakeHasher(hsp.GetClientId())
	if hasher == nil || !hasher.VerifyHandshake(hsp.GetNonce(), hsp.GetClientId(), hsp.GetTimestamp(), hsp.GetEnc()) {
		return "", errInvalidHandshake
	}
	return hsp.GetClientId(), nil
}

func (h *Handler) handshakeHasher(clientID string) *hash.Hasher {
	if h.cfg == nil {
		return nil
	}
	if len(h.cfg.ClientSecrets) > 0 {
		secret, ok := h.cfg.ClientSecrets[clientID]
		if !ok {
			return nil
		}
		return hash.New(secret, 60)
	}
	return h.cfg.Hasher
}

func (h *Handler) getClient(linkID, to string) *client {
	h.lockLinks.RLock()
	link, ok := h.links[linkID]
	h.lockLinks.RUnlock()
	if !ok {
		return nil
	}
	if link.endPoints[0] != nil && link.endPoints[0].id == to {
		return link.endPoints[0]
	}
	if link.endPoints[1] != nil && link.endPoints[1].id == to {
		return link.endPoints[1]
	}
	return nil
}

func (h *Handler) onMessage(from *client, conn *network.Conn, msg *network.Msg, size uint16) error {
	if from == nil || msg == nil {
		return errInvalidLink
	}
	if msg.GetFrom() != from.id {
		logging.Error("client %s spoofed message from %s", from.id, msg.GetFrom())
		return errInvalidLink
	}
	if msg.GetXType() == network.Msg_keepalive {
		return nil
	}
	if msg.GetTo() == "" || msg.GetLinkId() == "" {
		return errInvalidLink
	}

	var cli *client
	if msg.GetXType() == network.Msg_connect_req {
		if msg.GetCreq() == nil {
			return errInvalidLink
		}
		cli = h.clis.lookup(msg.GetTo())
		if cli == nil {
			logging.Error("client %s not found", msg.GetTo())
			return errClientNotFound
		}
		if cli == from {
			return errInvalidLink
		}
		if !h.targetAllowed(from.id, cli.id) {
			logging.Error("client %s is not allowed to connect to %s", from.id, cli.id)
			return errTargetForbidden
		}
	} else {
		cli = h.getClient(msg.GetLinkId(), msg.GetTo())
		if cli == nil {
			logging.Error("client %s is not an endpoint of link %s", msg.GetTo(), msg.GetLinkId())
			return errUnknownLink
		}
		h.lockLinks.RLock()
		link, ok := h.links[msg.GetLinkId()]
		h.lockLinks.RUnlock()
		if !ok || !link.hasEndpoint(from) || !link.hasEndpoint(cli) || from == cli {
			return errInvalidLink
		}
	}

	if err := h.msgHook(msg, from, cli, size); err != nil {
		return err
	}
	if err := cli.writeMessage(msg); err != nil {
		logging.Error("write message %s from %s to %s: %v",
			msg.GetXType().String(), msg.GetFrom(), msg.GetTo(), err)
		return err
	}
	return nil
}

// replyConnectError reports a rejected connect request to its sender. Without
// this the requester waits for read_timeout and only sees a generic 502.
func (h *Handler) replyConnectError(c *client, msg *network.Msg, cause error) {
	if c == nil || msg == nil || msg.GetXType() != network.Msg_connect_req {
		return
	}
	rep := &network.Msg{
		From:   "server",
		To:     c.id,
		LinkId: msg.GetLinkId(),
		XType:  network.Msg_connect_rep,
		Payload: &network.Msg_Crep{Crep: &network.ConnectResponse{
			Ok:  false,
			Msg: cause.Error(),
		}},
	}
	if err := c.writeMessage(rep); err != nil {
		logging.Error("reply connect error to %s: %v", c.id, err)
	}
}

func (h *Handler) targetAllowed(from, to string) bool {
	if h.cfg == nil {
		return true
	}
	targets, configured := h.cfg.AllowedTargets[from]
	if !configured {
		return true
	}
	for _, target := range targets {
		if target == to {
			return true
		}
	}
	return false
}

func validLinkID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return true
}

func (h *Handler) addLink(name, id string, t network.ConnectRequestType, from, to *client) error {
	if !validLinkID(id) || from == nil || to == nil || from == to {
		return errInvalidLink
	}
	h.lockLinks.Lock()
	defer h.lockLinks.Unlock()
	if _, exists := h.links[id]; exists {
		return errLinkConflict
	}
	link := link{id: id, t: t, endPoints: [2]*client{from, to}}
	from.addLink(id)
	to.addLink(id)
	h.links[id] = link
	logging.Info("add link %s name %s from %s to %s", id, name, from.id, to.id)
	return nil
}

func (h *Handler) removeLink(id string, from, to *client) error {
	h.lockLinks.Lock()
	defer h.lockLinks.Unlock()
	link, ok := h.links[id]
	if !ok {
		return errUnknownLink
	}
	if !link.hasEndpoint(from) || !link.hasEndpoint(to) || from == to {
		return errInvalidLink
	}
	delete(h.links, id)
	from.removeLink(id)
	to.removeLink(id)
	logging.Info("remove link %s from %s to %s", id, from.id, to.id)
	return nil
}

func (h *Handler) responseLink(id string, ok bool, msg string, from, to *client) {
	var fromID, toID string
	if from != nil {
		fromID = from.id
	}
	if to != nil {
		toID = to.id
	}
	if ok {
		logging.Info("link %s from %s to %s connect successed", id, fromID, toID)
	} else {
		logging.Info("link %s from %s to %s connect failed, %s", id, fromID, toID, msg)
		// TODO: remove link?
	}
}

// msgHook hook from on message
func (h *Handler) msgHook(msg *network.Msg, from, to *client, size uint16) error {
	switch msg.GetXType() {
	// create link
	case network.Msg_connect_req:
		switch msg.GetCreq().GetXType() {
		case network.ConnectRequest_shell, network.ConnectRequest_vnc,
			network.ConnectRequest_bench, network.ConnectRequest_code:
		default:
			return errInvalidLink
		}
		if err := h.addLink(msg.GetCreq().GetName(), msg.GetLinkId(), msg.GetCreq().GetXType(), from, to); err != nil {
			return err
		}
	// remove link
	case network.Msg_disconnect:
		if err := h.removeLink(msg.GetLinkId(), from, to); err != nil {
			return err
		}
	// response link
	case network.Msg_connect_rep:
		rep := msg.GetCrep()
		if rep == nil {
			return errInvalidLink
		}
		if !rep.GetOk() {
			if err := h.removeLink(msg.GetLinkId(), from, to); err != nil {
				return err
			}
		}
		h.responseLink(msg.GetLinkId(), rep.GetOk(), rep.GetMsg(), from, to)
	// forward data
	case network.Msg_forward:
		data := msg.GetXData()
		logging.Debug("link %s forward %d bytes from %s to %s",
			msg.GetLinkId(), len(data.GetData()), from.id, to.id)
	case network.Msg_shell_data:
		data := msg.GetSdata()
		logging.Debug("shell %s forward %d bytes from %s to %s",
			msg.GetLinkId(), len(data.GetData()), from.id, to.id)
	// shell
	case network.Msg_shell_resize:
		data := msg.GetSresize()
		logging.Info("shell %s from %s to %s resize to (%d,%d)",
			msg.GetLinkId(), from.id, to.id,
			data.GetRows(), data.GetCols())
	}
	msg.From = from.id
	msg.To = to.id
	logging.Debug("forward %d bytes on link %s from %s to %s", size, msg.GetLinkId(),
		from.id, to.id)
	return nil
}

func (h *Handler) closeLink(id string) {
	h.lockLinks.Lock()
	link, ok := h.links[id]
	if ok {
		delete(h.links, id)
	}
	h.lockLinks.Unlock()
	if ok {
		link.close()
	}
}
