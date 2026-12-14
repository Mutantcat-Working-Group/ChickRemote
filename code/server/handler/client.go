package handler

import (
	"errors"
	"net"
	"sync"
	"time"

	"github.com/lwch/logging"
	"org.mutantcat.chickreomte/code/network"
)

type client struct {
	sync.RWMutex
	id        string
	parent    *clients
	conn      *network.Conn
	updated   time.Time
	links     map[string]struct{} // link id => struct{}
	closeOnce sync.Once
}

func (c *client) close() {
	c.closeOnce.Do(func() {
		for _, link := range c.getLinks() {
			c.parent.parent.closeLink(link)
			c.Lock()
			delete(c.links, link)
			c.Unlock()
		}
		c.conn.Close()
		logging.Info("client %s connection closed", c.id)
	})
}

func (c *client) run() {
	defer c.parent.close(c)
	for {
		if time.Since(c.updated).Seconds() > 600 {
			c.RLock()
			links := make([]string, 0, len(c.links))
			for id := range c.links {
				links = append(links, id)
			}
			c.RUnlock()
			logging.Info("%s is not keepalived, links: %v", c.id, links)
			return
		}
		msg, size, err := c.conn.ReadMessage(c.parent.parent.cfg.ReadTimeout)
		if err != nil {
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() && !errors.Is(err, network.ErrIncompleteFrame) {
				continue
			}
			logging.Error("read message from %s: %v", c.id, err)
			return
		}
		c.updated = time.Now()
		if err := c.parent.parent.onMessage(c, c.conn, msg, size); err != nil {
			logging.Error("handle message from %s: %v", c.id, err)
			c.parent.parent.replyConnectError(c, msg, err)
		}
	}
}

func (c *client) writeMessage(msg *network.Msg) error {
	return c.conn.WriteMessage(msg, c.parent.parent.cfg.WriteTimeout)
}

func (c *client) addLink(id string) {
	c.Lock()
	c.links[id] = struct{}{}
	c.Unlock()
}

func (c *client) removeLink(id string) {
	c.Lock()
	delete(c.links, id)
	c.Unlock()
}

func (c *client) getLinks() []string {
	c.RLock()
	ret := make([]string, 0, len(c.links))
	for link := range c.links {
		ret = append(ret, link)
	}
	c.RUnlock()
	return ret
}

func (c *client) sendClose(id string) {
	var msg network.Msg
	msg.From = "server"
	msg.To = c.id
	msg.XType = network.Msg_disconnect
	msg.LinkId = id
	c.conn.WriteMessage(&msg, c.parent.parent.cfg.WriteTimeout)
	c.Lock()
	delete(c.links, id)
	c.Unlock()
}

func (c *client) keepalive() {
	var msg network.Msg
	msg.From = "server"
	msg.To = c.id
	msg.XType = network.Msg_keepalive
	for {
		time.Sleep(10 * time.Second)
		err := c.writeMessage(&msg)
		if err != nil {
			logging.Error("send keepalive: %v", err)
			return
		}
	}
}
