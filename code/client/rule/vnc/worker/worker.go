package worker

import (
	"errors"
	"image"
	"image/jpeg"
	"io"
	"os"

	"github.com/gorilla/websocket"
	"github.com/lwch/logging"
	"github.com/lwch/rdesktop"
	"google.golang.org/protobuf/proto"
	"org.mutantcat.chickreomte/code/client/rule/vnc/vncnetwork"
)

// Worker worker object
type Worker struct {
	cli *rdesktop.Client
}

// NewWorker create worker
func NewWorker(showCursor bool) *Worker {
	worker := &Worker{}
	cli, err := rdesktop.New()
	if err != nil {
		logging.Error("create rdesktop: %v", err)
		return nil
	}
	worker.cli = cli
	cli.ShowCursor(showCursor)
	return worker
}

// Do handle worker
func (worker *Worker) Do(conn *websocket.Conn) {
	defer conn.Close()
	if worker.cli == nil {
		logging.Error("rdesktop client is unavailable")
		return
	}
	defer worker.cli.Close()
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			if !websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) &&
				!errors.Is(err, io.EOF) {
				logging.Error("read message: %v", err)
			}
			return
		}
		var msg vncnetwork.VncMsg
		err = proto.Unmarshal(data, &msg)
		if err != nil {
			logging.Error("proto unmarshal: %v", err)
			continue
		}
		switch msg.GetXType() {
		case vncnetwork.VncMsg_capture_req:
			data := worker.runCapture()
			// if data.Ok {
			// 	dumpImage(data.Data, int(data.Width), int(data.Height))
			// }
			if !data.Ok {
				logging.Error("capture: %s", data.Msg)
			}
			msg.XType = vncnetwork.VncMsg_capture_data
			msg.Payload = &vncnetwork.VncMsg_Data{
				Data: &data,
			}
			enc, err := proto.Marshal(&msg)
			if err != nil {
				logging.Error("marshal capture: %v", err)
				return
			}
			if err := conn.WriteMessage(websocket.BinaryMessage, enc); err != nil {
				logging.Error("write capture: %v", err)
				return
			}
		case vncnetwork.VncMsg_mouse_event:
			worker.runMouse(msg.GetMouse())
		case vncnetwork.VncMsg_keyboard_event:
			worker.runKeyboard(msg.GetKeyboard())
		case vncnetwork.VncMsg_set_cursor:
			worker.cli.ShowCursor(msg.GetShowCursor())
		case vncnetwork.VncMsg_scroll_event:
			worker.runScroll(msg.GetScroll())
		case vncnetwork.VncMsg_clipboard_event:
			worker.runClipboard(conn, msg.GetClipboard())
		}
	}
}

// TestCapture test capture
func (worker *Worker) TestCapture() {
	msg := worker.runCapture()
	dumpImage(msg.Data, int(msg.Width), int(msg.Height))
}

func dumpImage(data []byte, width, height int) {
	f, err := os.Create(`C:\Users\lwch\Pictures\debug.jpeg`)
	if err != nil {
		logging.Error("debug: %v", err)
		return
	}
	defer f.Close()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	copy(img.Pix, data)
	err = jpeg.Encode(f, img, nil)
	if err != nil {
		logging.Error("encode: %v", err)
		return
	}
}
