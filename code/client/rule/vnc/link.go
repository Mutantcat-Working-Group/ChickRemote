package vnc

import (
	"bytes"
	"image"
	"image/draw"
	"image/jpeg"
	"net"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lwch/logging"
	"org.mutantcat.chickreomte/code/client/conn"
	"org.mutantcat.chickreomte/code/client/rule/vnc/process"
	"org.mutantcat.chickreomte/code/network"
	"org.mutantcat.chickreomte/code/utils"
)

const (
	zoneWidth  = 64
	zoneHeight = 64
)

// Link vnc link
type Link struct {
	// Keep atomic int64 first for alignment on 32-bit platforms.
	lastActivity int64
	closeOnce    sync.Once
	lifecycleMu  sync.Mutex
	closed       bool
	settingsMu   sync.Mutex
	parent       *VNC
	id           string // link id
	target       string // target id
	remote       *conn.Conn
	// vnc
	ps            *process.Process
	clipboardCh   chan *network.VncClipboard
	clipboardDone chan struct{}
	quality       uint32
	showCursor    bool
	img           *image.RGBA
	// runtime
	statsMu    sync.RWMutex
	sendBytes  uint64
	recvBytes  uint64
	sendPacket uint64
	recvPacket uint64
	idx        int
	reDraw     bool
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
	link.sendBytes += n
	link.sendPacket++
	link.statsMu.Unlock()
}

func (link *Link) recordReceived(n uint64) {
	link.statsMu.Lock()
	link.recvBytes += n
	link.recvPacket++
	link.statsMu.Unlock()
}

// SetQuality transfer quality
func (link *Link) SetQuality(q uint32) {
	link.settingsMu.Lock()
	defer link.settingsMu.Unlock()
	if q > 100 {
		q = 100
	}
	link.quality = q
	link.reDraw = true
}

// SetCursor set show cursor
func (link *Link) SetCursor(b bool) {
	link.settingsMu.Lock()
	defer link.settingsMu.Unlock()
	link.showCursor = b
	link.reDraw = true
}

// Fork fork worker process
func (link *Link) Fork(confDir string) error {
	link.lifecycleMu.Lock()
	defer link.lifecycleMu.Unlock()
	if link.closed {
		return net.ErrClosed
	}
	p, err := process.CreateWorker(link.parent.Name, confDir, link.showCursor)
	if err != nil {
		return err
	}
	link.ps = p
	if link.closed {
		p.Close()
		return net.ErrClosed
	}
	return nil
}

// Forward forward data
func (link *Link) Forward() {
	if link.ps == nil {
		link.Close(true)
		return
	}
	go link.remoteRead()
	go link.localRead()
	go link.clipboardLoop()
}

func (link *Link) remoteRead() {
	defer link.Close(true)
	ch := link.remote.ChanRead(link.id)
	for {
		msg := <-ch
		if msg == nil {
			return
		}
		link.touch()
		switch msg.GetXType() {
		case network.Msg_vnc_ctrl:
			ctrl := msg.GetVctrl()
			link.SetQuality(ctrl.GetQuality())
			link.SetCursor(ctrl.GetCursor())
			link.ps.SetCursor(ctrl.GetCursor())
		case network.Msg_vnc_mouse:
			link.ps.MouseEvent(msg.GetVmouse())
		case network.Msg_vnc_keyboard:
			link.ps.KeyboardEvent(msg.GetVkbd())
		case network.Msg_vnc_cad:
			link.ps.CADEvent()
		case network.Msg_vnc_scroll:
			link.ps.ScrollEvent(msg.GetVscroll())
		case network.Msg_vnc_clipboard:
			clipboard := msg.GetVclipboard()
			// A controlled endpoint receives clipboard requests (GET and SET)
			// from the controller. Both may carry the response flag, so they
			// still have to be applied here.
			if clipboard == nil {
				continue
			}
			// Clipboard transfer can wait for a worker acknowledgement; keep it
			// off the input loop so mouse and keyboard remain responsive.
			select {
			case link.clipboardCh <- clipboard:
			case <-link.clipboardDone:
				return
			}
		}
	}
}

func (link *Link) clipboardLoop() {
	defer utils.Recover("clipboard")
	for {
		select {
		case <-link.clipboardDone:
			return
		case clipboard := <-link.clipboardCh:
			link.handleClipboard(clipboard)
		}
	}
}

func (link *Link) handleClipboard(clipboard *network.VncClipboard) {
	if clipboard == nil || link.ps == nil {
		return
	}
	if clipboard.GetSet() {
		err := link.ps.SetClipboard(clipboard)
		total := clipboard.GetChunkTotal()
		if total == 0 || clipboard.GetChunkIndex()+1 >= total {
			message := ""
			if err != nil {
				message = err.Error()
				logging.Error("set clipboard: %v", err)
			}
			pasteKey := "control"
			if runtime.GOOS == "darwin" {
				pasteKey = "command"
			}
			if sendErr := link.remote.SendVNCClipboardAck(link.target, link.id, clipboard.GetRequestId(), message, pasteKey); sendErr != nil {
				logging.Error("send clipboard ack: %v", sendErr)
			}
		}
		return
	}
	item, err := link.ps.GetClipboard(clipboard.GetRequestId())
	if err != nil {
		logging.Error("get clipboard: %v", err)
		if sendErr := link.remote.SendVNCClipboardError(link.target, link.id, clipboard.GetRequestId(), err.Error()); sendErr != nil {
			logging.Error("send clipboard error: %v", sendErr)
		}
		return
	}
	if err := link.remote.SendVNCClipboardResponse(link.target, link.id, clipboard.GetRequestId(), item); err != nil {
		logging.Error("send clipboard: %v", err)
		if sendErr := link.remote.SendVNCClipboardError(link.target, link.id, clipboard.GetRequestId(), err.Error()); sendErr != nil {
			logging.Error("send clipboard error: %v", sendErr)
		}
	}
}

func (link *Link) localRead() {
	// TODO: exit by context
	defer utils.Recover("capture")
	defer link.Close(true)
	img, err := link.ps.Capture(3 * time.Second)
	if err != nil {
		logging.Error("capture: %v", err)
		return
	}
	link.sendAll(img)
	link.img = img
	size := img.Rect
	fps := link.parent.cfg.Fps
	if fps == 0 {
		fps = 10
	}
	if fps > 50 {
		fps = 50
	}
	sleep := time.Second / time.Duration(fps)
	for {
		time.Sleep(sleep)
		img, err = link.ps.Capture(0)
		if err != nil {
			logging.Error("capture: %v", err)
			return
		}
		link.settingsMu.Lock()
		redraw := link.reDraw
		link.reDraw = false
		link.settingsMu.Unlock()
		if img.Rect.Dx() != size.Dx() ||
			img.Rect.Dy() != size.Dy() ||
			redraw ||
			link.idx%10000 == 0 {
			link.sendAll(img)
		} else {
			link.sendDiff(img)
		}
		link.img = img
		size = img.Rect
		link.idx++
	}
}

// Close close link
func (link *Link) Close(send bool) {
	link.closeOnce.Do(func() {
		link.lifecycleMu.Lock()
		link.closed = true
		if link.clipboardDone != nil {
			close(link.clipboardDone)
		}
		if link.ps != nil {
			link.ps.Close()
		}
		link.lifecycleMu.Unlock()
		// Stop queueing remote frames before notifying the peer. Otherwise a
		// slow or closed webview can fill the link channel and stall the
		// shared relay connection while the disconnect is being sent.
		if link.remote != nil {
			link.remote.ChanClose(link.id)
		}
		if send && link.remote != nil {
			link.remote.SendDisconnect(link.target, link.id)
		}
		if link.parent != nil {
			link.parent.remove(link.id)
		}
	})
}

func cut(src *image.RGBA, rect image.Rectangle) *image.RGBA {
	size := rect.Size()
	ret := image.NewRGBA(image.Rect(0, 0, size.X, size.Y))
	draw.Draw(ret, ret.Bounds(), src, rect.Min, draw.Src)
	return ret
}

func (link *Link) sendAll(img *image.RGBA) {
	link.settingsMu.Lock()
	quality := link.quality
	link.settingsMu.Unlock()
	size := img.Bounds()
	screen := image.Rect(0, 0, img.Rect.Dx(), img.Rect.Dy())
	var buf bytes.Buffer
	for y := 0; y < size.Max.Y; y += zoneHeight {
		for x := 0; x < size.Max.X; x += zoneWidth {
			width := size.Max.X - x
			height := size.Max.Y - y
			if width > zoneWidth {
				width = zoneWidth
			}
			if height > zoneHeight {
				height = zoneHeight
			}
			rect := image.Rect(x, y, x+width, y+height)
			next := cut(img, rect)
			if quality == 100 {
				link.remote.SendVNCImage(link.target, link.id,
					screen, rect, network.VncImage_raw, next.Pix)
				continue
			}
			buf.Reset()
			err := jpeg.Encode(&buf, next, &jpeg.Options{Quality: int(quality)})
			if err == nil {
				link.remote.SendVNCImage(link.target, link.id,
					screen, rect, network.VncImage_jpeg, buf.Bytes())
			} else {
				link.remote.SendVNCImage(link.target, link.id,
					screen, rect, network.VncImage_raw, next.Pix)
			}
		}
	}
}

func (link *Link) sendDiff(img *image.RGBA) {
	link.settingsMu.Lock()
	quality := link.quality
	link.settingsMu.Unlock()
	blocks := calcDiff(link.img, img)
	screen := image.Rect(0, 0, img.Rect.Dx(), img.Rect.Dy())
	var buf bytes.Buffer
	for _, block := range blocks {
		next := cut(img, block)
		if quality == 100 {
			link.remote.SendVNCImage(link.target, link.id,
				screen, block, network.VncImage_raw, next.Pix)
			continue
		}
		buf.Reset()
		err := jpeg.Encode(&buf, next, &jpeg.Options{Quality: int(quality)})
		if err == nil {
			link.remote.SendVNCImage(link.target, link.id,
				screen, block, network.VncImage_jpeg, buf.Bytes())
		} else {
			link.remote.SendVNCImage(link.target, link.id,
				screen, block, network.VncImage_raw, next.Pix)
		}
	}
}
