package vnc

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/lwch/logging"
	"org.mutantcat.chickreomte/code/client/conn"
	"org.mutantcat.chickreomte/code/network"
	"org.mutantcat.chickreomte/code/utils"
)

var upgrader = websocket.Upgrader{}

type wsMessageConn interface {
	SetWriteDeadline(time.Time) error
	WriteMessage(int, []byte) error
	ReadMessage() (int, []byte, error)
}

// wsWriter serializes writes to a Gorilla websocket. Gorilla permits only one
// concurrent writer; VNC frames and clipboard results are produced by different
// goroutines.
type wsWriter struct {
	mu   sync.Mutex
	conn wsMessageConn
}

func (w *wsWriter) readMessage() (int, []byte, error) {
	return w.conn.ReadMessage()
}

func (w *wsWriter) write(messageType int, data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	err := w.conn.WriteMessage(messageType, data)
	_ = w.conn.SetWriteDeadline(time.Time{})
	return err
}

// WS websocket handler
func (v *VNC) WS(conn *conn.Conn, w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/ws/")
	link := v.GetLink()
	if link == nil || link.id != id {
		http.NotFound(w, r)
		return
	}
	local, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer local.Close()
	ch := conn.ChanRead(id)
	defer link.Close(true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	writer := &wsWriter{conn: local}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer local.Close()
		defer cancel()
		defer wg.Done()
		v.remoteRead(ctx, ch, writer)
	}()
	go func() {
		defer local.Close()
		defer cancel()
		defer wg.Done()
		v.localRead(ctx, writer, link)
	}()
	wg.Wait()
}

func (v *VNC) remoteRead(ctx context.Context, ch <-chan *network.Msg, local *wsWriter) {
	defer utils.Recover("remoteRead")
	for {
		var msg *network.Msg
		select {
		case msg = <-ch:
			if msg == nil {
				return
			}
		case <-ctx.Done():
			return
		}
		switch msg.GetXType() {
		case network.Msg_vnc_image:
			data, err := decodeImage(msg.GetVimg())
			if err != nil {
				logging.Error("drop invalid vnc image: %v", err)
				continue
			}
			err = replyImage(local, msg.GetVimg(), data, len(msg.GetVimg().GetData()))
			if err != nil {
				logging.Error("write vnc image: %v", err)
				return
			}
		case network.Msg_vnc_clipboard:
			v.dispatchClipboard(msg.GetVclipboard())
		default:
			logging.Error("on message: %s", msg.GetXType().String())
			return
		}
	}
}

func (v *VNC) localRead(ctx context.Context, local *wsWriter, link *Link) {
	defer utils.Recover("localRead")
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		_, data, err := local.readMessage()
		if err != nil {
			logging.Error("local read: %v", err)
			return
		}
		var msg struct {
			Action string `json:"action"`
		}
		err = json.Unmarshal(data, &msg)
		if err != nil {
			logging.Error("unmarshal: %v", err)
			return
		}
		link.touch()
		switch msg.Action {
		case "mouse":
			link.mouseEvent(data)
		case "keyboard":
			link.keyboardEvent(data)
		case "cad":
			link.cadEvent()
		case "scroll":
			link.scrollEvent(data)
		case "clipboard":
			result := link.clipboardEvent(data)
			encoded, err := json.Marshal(result)
			if err == nil {
				err = local.write(websocket.TextMessage, encoded)
			}
			if err != nil {
				logging.Error("write clipboard result: %v", err)
				return
			}
		}
	}
}

const maxVNCPixels = 16 * 1024 * 1024

func decodeImage(data *network.VncImage) ([]byte, error) {
	info := data.GetXInfo()
	width, height := info.GetRectWidth(), info.GetRectHeight()
	screenWidth, screenHeight := info.GetScreenWidth(), info.GetScreenHeight()
	if width == 0 || height == 0 || screenWidth == 0 || screenHeight == 0 ||
		info.GetRectX() > screenWidth || info.GetRectY() > screenHeight ||
		width > screenWidth-info.GetRectX() || height > screenHeight-info.GetRectY() {
		return nil, errors.New("invalid image rectangle")
	}
	if uint64(width)*uint64(height) > maxVNCPixels {
		return nil, errors.New("image too large")
	}
	switch data.GetEncode() {
	case network.VncImage_raw:
		if uint64(len(data.GetData())) != uint64(width)*uint64(height)*4 {
			return nil, errors.New("invalid raw image size")
		}
		return data.GetData(), nil
	case network.VncImage_jpeg:
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data.GetData()))
		if err != nil {
			return nil, err
		}
		if cfg.Width != int(width) || cfg.Height != int(height) ||
			uint64(cfg.Width)*uint64(cfg.Height) > maxVNCPixels {
			return nil, errors.New("invalid jpeg dimensions")
		}
		img, err := jpeg.Decode(bytes.NewReader(data.GetData()))
		if err != nil {
			return nil, err
		}
		rect := img.Bounds()
		raw := image.NewRGBA(rect)
		draw.Draw(raw, rect, img, rect.Min, draw.Src)
		return raw.Pix, nil
	case network.VncImage_png:
		return nil, errors.New("PNG encoding is unsupported")
	}
	return nil, errors.New("unsupported image encoding")
}

func dumpImage(img image.Image) {
	f, err := os.Create(`./debug.jpeg`)
	if err != nil {
		logging.Error("debug: %v", err)
		return
	}
	defer f.Close()
	err = jpeg.Encode(f, img, nil)
	if err != nil {
		logging.Error("encode: %v", err)
		return
	}
}

func replyImage(conn *wsWriter, msg *network.VncImage, data []byte, srcSize int) error {
	info := msg.GetXInfo()
	buf := make([]byte, len(data)+28)
	binary.BigEndian.PutUint32(buf, info.GetScreenWidth())
	binary.BigEndian.PutUint32(buf[4:], info.GetScreenHeight())
	binary.BigEndian.PutUint32(buf[8:], info.GetRectX())
	binary.BigEndian.PutUint32(buf[12:], info.GetRectY())
	binary.BigEndian.PutUint32(buf[16:], info.GetRectWidth())
	binary.BigEndian.PutUint32(buf[20:], info.GetRectHeight())
	binary.BigEndian.PutUint32(buf[24:], uint32(srcSize))
	copy(buf[28:], data)
	return conn.write(websocket.BinaryMessage, buf)
}
