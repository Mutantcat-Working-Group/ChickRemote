package conn

import (
	"errors"
	"math"
	"net"
	"time"

	"google.golang.org/protobuf/proto"
	"org.mutantcat.chickreomte/code/network"
)

var errMessageTooLong = errors.New("message too long")

// SendKeepalive send keepalive message
func (conn *Conn) SendKeepalive() {
	var msg network.Msg
	msg.To = "server"
	msg.XType = network.Msg_keepalive
	select {
	case conn.write <- &msg:
	case <-time.After(conn.cfg.WriteTimeout):
	}
}

// sendMessage queues a message and waits for the actual transport write. The
// returned byte count is the serialized protobuf size, including the source ID.
func (conn *Conn) sendMessage(msg *network.Msg) (uint64, error) {
	if msg == nil || conn.cfg == nil {
		return 0, errors.New("invalid message")
	}
	if conn.cfg.WriteTimeout <= 0 {
		return 0, errors.New("write timeout must be positive")
	}
	deadline := time.Now().Add(conn.cfg.WriteTimeout)
	msg.From = conn.cfg.ID
	data, err := proto.Marshal(msg)
	if err != nil {
		return 0, err
	}
	if len(data) > math.MaxUint16 {
		return 0, errMessageTooLong
	}
	done := make(chan error, 1)
	conn.writeResults.Store(msg, done)
	defer conn.writeResults.Delete(msg)
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case conn.write <- msg:
	case <-timer.C:
		return 0, errors.New("write queue timeout")
	case <-conn.ctx.Done():
		return 0, net.ErrClosed
	}
	select {
	case err := <-done:
		if err != nil {
			return 0, err
		}
		return uint64(len(data)), nil
	case <-timer.C:
		return 0, errors.New("write timeout")
	case <-conn.ctx.Done():
		select {
		case err := <-done:
			if err != nil {
				return 0, err
			}
			return uint64(len(data)), nil
		default:
			return 0, net.ErrClosed
		}
	}
}
