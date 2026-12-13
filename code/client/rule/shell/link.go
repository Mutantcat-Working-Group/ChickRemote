package shell

import (
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lwch/logging"
	"google.golang.org/protobuf/proto"
	"org.mutantcat.chickreomte/code/client/conn"
	"org.mutantcat.chickreomte/code/network"
	"org.mutantcat.chickreomte/code/utils"
)

// Link shell link
type Link struct {
	// Keep atomic int64 first for alignment on 32-bit platforms.
	lastActivity int64
	closeOnce    sync.Once
	lifecycleMu  sync.Mutex
	closed       bool
	decoder      outputDecoder
	parent       *Shell
	id           string // link id
	target       string // target id
	remote       *conn.Conn
	// in remote
	pid    int
	stdin  io.WriteCloser
	stdout io.ReadCloser
	// runtime
	statsMu    sync.RWMutex
	sendBytes  uint64
	recvBytes  uint64
	sendPacket uint64
	recvPacket uint64
}

// GetID get link id
func (link *Link) GetID() string {
	return link.id
}

func (link *Link) touch() {
	atomic.StoreInt64(&link.lastActivity, time.Now().UnixNano())
}

// GetBytes get send and recv bytes
func (link *Link) GetBytes() (uint64, uint64) {
	link.statsMu.RLock()
	defer link.statsMu.RUnlock()
	return link.recvBytes, link.sendBytes
}

// GetPackets get send and recv packets
func (link *Link) GetPackets() (uint64, uint64) {
	link.statsMu.RLock()
	defer link.statsMu.RUnlock()
	return link.recvPacket, link.sendPacket
}

func (link *Link) recordSent(n uint64) {
	link.statsMu.Lock()
	defer link.statsMu.Unlock()
	link.sendBytes += n
	link.sendPacket++
}

func (link *Link) recordReceived(n uint64) {
	link.statsMu.Lock()
	defer link.statsMu.Unlock()
	link.recvBytes += n
	link.recvPacket++
}

// Close close link
func (link *Link) Close(send bool) {
	link.closeOnce.Do(func() {
		link.lifecycleMu.Lock()
		link.closed = true
		link.onClose()
		if link.pid > 0 {
			p, err := os.FindProcess(link.pid)
			if err == nil {
				p.Kill()
			}
		}
		link.lifecycleMu.Unlock()
		if send && link.remote != nil {
			link.remote.SendDisconnect(link.target, link.id)
		}
		// Close the old channel before making the ID reusable. Otherwise a new
		// link with the same ID can be registered before the old Close runs.
		if link.remote != nil {
			link.remote.ChanClose(link.id)
		}
		if link.parent != nil {
			link.parent.remove(link.id)
		}
	})
}

// Forward forward data
func (link *Link) Forward() {
	go link.remoteRead()
	go link.localRead()
}

func (link *Link) remoteRead() {
	defer utils.Recover("remoteRead")
	defer link.Close(true)
	ch := link.remote.ChanRead(link.id)
	for {
		msg := <-ch
		if msg == nil {
			return
		}
		link.touch()
		data, _ := proto.Marshal(msg)
		link.recordReceived(uint64(len(data)))
		switch msg.GetXType() {
		case network.Msg_shell_resize:
			size := msg.GetSresize()
			link.resize(size.GetRows(), size.GetCols())
		case network.Msg_shell_data:
			_, err := link.stdin.Write(msg.GetSdata().GetData())
			if err != nil {
				logging.Error("write data on shell %s link %s failed, err=%v",
					link.parent.Name, link.id, err)
				return
			}
		}
	}
}

func (link *Link) localRead() {
	defer utils.Recover("localRead")
	defer link.Close(true)
	buf := make([]byte, 16*1024)
	for {
		n, readErr := link.stdout.Read(buf)
		if n > 0 {
			data := link.decoder.Decode(buf[:n])
			logging.Debug("link %s on shell %s read from local %d bytes",
				link.id, link.parent.Name, n)
			link.touch()
			send := link.remote.SendShellData(link.target, link.id, data)
			link.recordSent(send)
		}
		if readErr != nil {
			if readErr != io.EOF {
				logging.Error("read data on shell %s link %s failed, err=%v",
					link.parent.Name, link.id, readErr)
			}
			// A Reader may return the final bytes together with io.EOF.
			if tail := link.decoder.Flush(); len(tail) > 0 {
				send := link.remote.SendShellData(link.target, link.id, tail)
				link.recordSent(send)
			}
			return
		}
	}
}

// SendData send data
func (link *Link) SendData(data []byte) {
	link.touch()
	send := link.remote.SendShellData(link.target, link.id, data)
	link.recordSent(send)
}

// SendResize send resize message
func (link *Link) SendResize(rows, cols uint32) {
	link.touch()
	link.remote.SendShellResize(link.target, link.id, rows, cols)
}
