package conn

import (
	"image"
	"time"

	"org.mutantcat.chickreomte/code/network"
)

// SendVNCImage send vnc image data
func (conn *Conn) SendVNCImage(to string, id string, screen, rect image.Rectangle,
	encode network.VncImageEncoding, data []byte) {
	var msg network.Msg
	msg.To = to
	msg.XType = network.Msg_vnc_image
	msg.LinkId = id
	msg.Payload = &network.Msg_Vimg{
		Vimg: &network.VncImage{
			XInfo: &network.VncImageInfo{
				ScreenWidth:  uint32(screen.Dx()),
				ScreenHeight: uint32(screen.Dy()),
				RectX:        uint32(rect.Min.X),
				RectY:        uint32(rect.Min.Y),
				RectWidth:    uint32(rect.Dx()),
				RectHeight:   uint32(rect.Dy()),
			},
			Encode: encode,
			Data:   dup(data),
		},
	}
	select {
	case conn.write <- &msg:
	case <-time.After(conn.cfg.WriteTimeout):
	}
}

// SendVNCCtrl send vnc config
func (conn *Conn) SendVNCCtrl(to string, id string, quality uint64, showCursor bool) {
	var msg network.Msg
	msg.To = to
	msg.XType = network.Msg_vnc_ctrl
	msg.LinkId = id
	msg.Payload = &network.Msg_Vctrl{
		Vctrl: &network.VncControl{
			Quality: uint32(quality),
			Cursor:  showCursor,
		},
	}
	select {
	case conn.write <- &msg:
	case <-time.After(conn.cfg.WriteTimeout):
	}
}

// SendVNCMouse send vnc mouse event
func (conn *Conn) SendVNCMouse(to string, id string,
	button, status string, x, y int) {
	t := network.VncStatus_unset_st
	switch status {
	case "down":
		t = network.VncStatus_down
	case "up":
		t = network.VncStatus_up
	}
	btn := network.VncMouse_unset_btn
	switch button {
	case "left":
		btn = network.VncMouse_left
	case "middle":
		btn = network.VncMouse_middle
	case "right":
		btn = network.VncMouse_right
	}
	var msg network.Msg
	msg.To = to
	msg.XType = network.Msg_vnc_mouse
	msg.LinkId = id
	msg.Payload = &network.Msg_Vmouse{
		Vmouse: &network.VncMouse{
			Type: t,
			Btn:  btn,
			X:    uint32(x),
			Y:    uint32(y),
		},
	}
	select {
	case conn.write <- &msg:
	case <-time.After(conn.cfg.WriteTimeout):
	}
}

// SendVNCKeyboard send vnc keyboard event
func (conn *Conn) SendVNCKeyboard(to string, id string,
	status, key string) {
	t := network.VncStatus_unset_st
	switch status {
	case "down":
		t = network.VncStatus_down
	case "up":
		t = network.VncStatus_up
	}
	var msg network.Msg
	msg.To = to
	msg.XType = network.Msg_vnc_keyboard
	msg.LinkId = id
	msg.Payload = &network.Msg_Vkbd{
		Vkbd: &network.VncKeyboard{
			Type: t,
			Key:  key,
		},
	}
	select {
	case conn.write <- &msg:
	case <-time.After(conn.cfg.WriteTimeout):
	}
}

// SendVNCCADEvent send vnc keyboard event
func (conn *Conn) SendVNCCADEvent(to string, id string) {
	var msg network.Msg
	msg.To = to
	msg.XType = network.Msg_vnc_cad
	msg.LinkId = id
	select {
	case conn.write <- &msg:
	case <-time.After(conn.cfg.WriteTimeout):
	}
}

// SendVNCScroll send vnc scroll event
func (conn *Conn) SendVNCScroll(to string, id string, x, y int32) {
	var msg network.Msg
	msg.To = to
	msg.XType = network.Msg_vnc_scroll
	msg.LinkId = id
	msg.Payload = &network.Msg_Vscroll{
		Vscroll: &network.VncScroll{
			X: x,
			Y: y,
		},
	}
	select {
	case conn.write <- &msg:
	case <-time.After(conn.cfg.WriteTimeout):
	}
}

// SendVNCClipboardData sends a text clipboard request/response. It is kept for
// compatibility; new callers should use SendVNCClipboardItem.
func (conn *Conn) SendVNCClipboardData(to string, id string, set bool, data string) {
	_ = conn.SendVNCClipboardItem(to, id, set, network.ClipboardItem{
		Type: network.VncClipboard_text,
		MIME: "text/plain",
		Data: []byte(data),
	})
}

// SendVNCClipboardItem sends text, PNG or a file in transport-sized chunks and
// waits for each actual transport write, so callers get meaningful errors.
func (conn *Conn) SendVNCClipboardItem(to, id string, set bool, item network.ClipboardItem) error {
	if !set {
		_, err := conn.SendVNCClipboardRequest(to, id, conn.clipboardTransferID.Add(1))
		return err
	}
	return conn.SendVNCClipboardResponse(to, id, 0, item)
}

// SendVNCClipboardRequest asks the remote side for one clipboard item.
func (conn *Conn) SendVNCClipboardRequest(to, id string, requestID uint64) (uint64, error) {
	var msg network.Msg
	msg.To = to
	msg.XType = network.Msg_vnc_clipboard
	msg.LinkId = id
	msg.Payload = &network.Msg_Vclipboard{Vclipboard: &network.VncClipboard{Set: false, RequestId: requestID}}
	return conn.sendMessage(&msg)
}

// SendVNCClipboardAck confirms that the remote native clipboard accepted an item.
func (conn *Conn) SendVNCClipboardAck(to, id string, requestID uint64, message, pasteKey string) error {
	var msg network.Msg
	msg.To = to
	msg.XType = network.Msg_vnc_clipboard
	msg.LinkId = id
	msg.Payload = &network.Msg_Vclipboard{Vclipboard: &network.VncClipboard{
		Set: true, Ack: true, RequestId: requestID, Error: message, PasteKey: pasteKey,
	}}
	_, err := conn.sendMessage(&msg)
	return err
}

// SendVNCClipboardError reports a remote clipboard failure to the requester.
func (conn *Conn) SendVNCClipboardError(to, id string, requestID uint64, message string) error {
	var msg network.Msg
	msg.To = to
	msg.XType = network.Msg_vnc_clipboard
	msg.LinkId = id
	msg.Payload = &network.Msg_Vclipboard{Vclipboard: &network.VncClipboard{
		Set: true, RequestId: requestID, Error: message,
	}}
	_, err := conn.sendMessage(&msg)
	return err
}

// SendVNCClipboardResponse sends a complete item and correlates every chunk
// with the request that produced it.
func (conn *Conn) SendVNCClipboardResponse(to, id string, requestID uint64, item network.ClipboardItem) error {
	chunks, err := network.NewVNCClipboardChunks(conn.clipboardTransferID.Add(1), item)
	if err != nil {
		return err
	}
	for _, chunk := range chunks {
		chunk.RequestId = requestID
		var msg network.Msg
		msg.To = to
		msg.XType = network.Msg_vnc_clipboard
		msg.LinkId = id
		msg.Payload = &network.Msg_Vclipboard{Vclipboard: chunk}
		if _, err := conn.sendMessage(&msg); err != nil {
			return err
		}
	}
	return nil
}
