package worker

import (
	"errors"

	"github.com/gorilla/websocket"
	"github.com/lwch/logging"
	"github.com/lwch/rdesktop"
	"github.com/lwch/rdesktop/clipboard"
	"google.golang.org/protobuf/proto"
	"org.mutantcat.chickreomte/code/client/rule/vnc/vncnetwork"
)

func (worker *Worker) runMouse(data *vncnetwork.MouseData) {
	detach, err := attachDesktop()
	if err != nil {
		logging.Error("attach desktop: %v", err)
		return
	}
	defer detach()
	worker.cli.MouseMove(int(data.GetX()), int(data.GetY()))
	var button rdesktop.MouseButton
	switch data.GetBtn() {
	case vncnetwork.MouseData_left:
		button = rdesktop.MouseLeft
	case vncnetwork.MouseData_right:
		button = rdesktop.MouseRight
	case vncnetwork.MouseData_middle:
		button = rdesktop.MouseMiddle
	}
	switch data.GetType() {
	case vncnetwork.Status_down:
		worker.cli.ToggleMouse(button, true)
	case vncnetwork.Status_up:
		worker.cli.ToggleMouse(button, false)
	}
}

func (worker *Worker) runKeyboard(data *vncnetwork.KeyboardData) {
	detach, err := attachDesktop()
	if err != nil {
		logging.Error("attach desktop: %v", err)
		return
	}
	defer detach()
	switch data.Type {
	case vncnetwork.Status_down:
		worker.cli.ToggleKey(data.Key, true)
	case vncnetwork.Status_up:
		worker.cli.ToggleKey(data.Key, false)
	}
}

func (worker *Worker) runScroll(data *vncnetwork.ScrollData) {
	detach, err := attachDesktop()
	if err != nil {
		logging.Error("attach desktop: %v", err)
		return
	}
	defer detach()
	worker.cli.Scroll(int(data.X), int(data.Y))
}

func (worker *Worker) runClipboard(conn *websocket.Conn, data *vncnetwork.ClipboardData) {
	detach, err := attachDesktop()
	if err != nil {
		logging.Error("attach desktop: %v", err)
		worker.replyClipboard(conn, &vncnetwork.ClipboardData{
			Set: data.GetSet(), Ack: data.GetSet(), RequestId: data.GetRequestId(), Error: err.Error(),
		})
		return
	}
	defer detach()
	if data.GetSet() {
		err := worker.setClipboard(data)
		worker.replyClipboard(conn, &vncnetwork.ClipboardData{
			Set: true, Ack: true, RequestId: data.GetRequestId(), Error: errorString(err),
		})
	} else {
		worker.getClipboard(conn, data.GetRequestId())
	}
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (worker *Worker) setClipboard(data *vncnetwork.ClipboardData) error {
	item := clipboard.Item{
		Type: clipboardType(data.GetXType()),
		Name: data.GetName(),
		MIME: data.GetMime(),
	}
	if item.Type == clipboard.ItemText {
		item.Data = []byte(data.GetData())
	} else {
		item.Data = data.GetBinaryData()
	}
	return worker.cli.ClipboardWriteAll([]clipboard.Item{item})
}

func (worker *Worker) getClipboard(conn *websocket.Conn, requestID uint64) {
	items, err := worker.cli.ClipboardReadAll()
	if err != nil && !errors.Is(err, clipboard.ErrNoContent) {
		logging.Error("get clipboard: %v", err)
		worker.replyClipboard(conn, &vncnetwork.ClipboardData{
			Set: true, RequestId: requestID, Error: err.Error(),
		})
		return
	}
	// The web dialog handles one primary item. Prefer text, then images, then
	// files so copying a file with a text representation remains useful.
	item := selectClipboardItem(items)
	if item.Type == "" {
		item = clipboard.Item{Type: clipboard.ItemText, MIME: "text/plain"}
	}
	data := &vncnetwork.ClipboardData{
		Set:       true,
		XType:     clipboardDataType(item.Type),
		Name:      item.Name,
		Mime:      item.MIME,
		RequestId: requestID,
	}
	if item.Type == clipboard.ItemText {
		data.Payload = &vncnetwork.ClipboardData_Data{Data: string(item.Data)}
	} else {
		data.Payload = &vncnetwork.ClipboardData_BinaryData{BinaryData: item.Data}
	}
	worker.replyClipboard(conn, data)
}

func (worker *Worker) replyClipboard(conn *websocket.Conn, data *vncnetwork.ClipboardData) {
	msg := vncnetwork.VncMsg{
		XType:   vncnetwork.VncMsg_clipboard_event,
		Payload: &vncnetwork.VncMsg_Clipboard{Clipboard: data},
	}
	enc, err := proto.Marshal(&msg)
	if err != nil {
		logging.Error("marshal clipboard: %v", err)
		return
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, enc); err != nil {
		logging.Error("write clipboard: %v", err)
	}
}

func clipboardDataType(t string) vncnetwork.ClipboardDataType {
	switch t {
	case clipboard.ItemText:
		return vncnetwork.ClipboardData_text
	case clipboard.ItemImage:
		return vncnetwork.ClipboardData_image
	case clipboard.ItemFile:
		return vncnetwork.ClipboardData_file
	default:
		return vncnetwork.ClipboardData_unset_type
	}
}

func clipboardType(t vncnetwork.ClipboardDataType) string {
	switch t {
	case vncnetwork.ClipboardData_text:
		return clipboard.ItemText
	case vncnetwork.ClipboardData_image:
		return clipboard.ItemImage
	case vncnetwork.ClipboardData_file:
		return clipboard.ItemFile
	default:
		return ""
	}
}

func selectClipboardItem(items []clipboard.Item) clipboard.Item {
	for _, want := range []string{clipboard.ItemText, clipboard.ItemImage, clipboard.ItemFile} {
		for _, item := range items {
			if item.Type == want {
				return item
			}
		}
	}
	return clipboard.Item{}
}
