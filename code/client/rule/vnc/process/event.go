package process

import (
	"errors"
	"net"
	"time"

	"org.mutantcat.chickreomte/code/client/rule/vnc/vncnetwork"
	"org.mutantcat.chickreomte/code/network"
)

// MouseEvent dispatch mouse event to child process
func (p *Process) MouseEvent(data *network.VncMouse) {
	t := vncnetwork.Status_unset_st
	switch data.GetType() {
	case network.VncStatus_down:
		t = vncnetwork.Status_down
	case network.VncStatus_up:
		t = vncnetwork.Status_up
	}
	btn := vncnetwork.MouseData_unset_btn
	switch data.GetBtn() {
	case network.VncMouse_left:
		btn = vncnetwork.MouseData_left
	case network.VncMouse_middle:
		btn = vncnetwork.MouseData_middle
	case network.VncMouse_right:
		btn = vncnetwork.MouseData_right
	}
	var msg vncnetwork.VncMsg
	msg.XType = vncnetwork.VncMsg_mouse_event
	msg.Payload = &vncnetwork.VncMsg_Mouse{
		Mouse: &vncnetwork.MouseData{
			Type: t,
			Btn:  btn,
			X:    data.GetX(),
			Y:    data.GetY(),
		},
	}
	p.send(&msg)
}

// KeyboardEvent dispatch keyboard event to child process
func (p *Process) KeyboardEvent(data *network.VncKeyboard) {
	t := vncnetwork.Status_unset_st
	switch data.GetType() {
	case network.VncStatus_down:
		t = vncnetwork.Status_down
	case network.VncStatus_up:
		t = vncnetwork.Status_up
	}
	var msg vncnetwork.VncMsg
	msg.XType = vncnetwork.VncMsg_keyboard_event
	msg.Payload = &vncnetwork.VncMsg_Keyboard{
		Keyboard: &vncnetwork.KeyboardData{
			Type: t,
			Key:  data.GetKey(),
		},
	}
	p.send(&msg)
}

// SetCursor dispatch draw cursor to child process
func (p *Process) SetCursor(b bool) {
	var msg vncnetwork.VncMsg
	msg.XType = vncnetwork.VncMsg_set_cursor
	msg.Payload = &vncnetwork.VncMsg_ShowCursor{
		ShowCursor: b,
	}
	p.send(&msg)
}

// ScrollEvent dispatch scroll event to child process
func (p *Process) ScrollEvent(data *network.VncScroll) {
	var msg vncnetwork.VncMsg
	msg.XType = vncnetwork.VncMsg_scroll_event
	msg.Payload = &vncnetwork.VncMsg_Scroll{
		Scroll: &vncnetwork.ScrollData{
			X: data.GetX(),
			Y: data.GetY(),
		},
	}
	p.send(&msg)
}

func (p *Process) registerClipboardWaiter(ack bool, requestID uint64) chan *vncnetwork.ClipboardData {
	p.clipboardMu.Lock()
	defer p.clipboardMu.Unlock()
	waiters := &p.clipboardWaiters
	if ack {
		waiters = &p.clipboardAckWaiters
	}
	if *waiters == nil {
		*waiters = make(map[uint64]chan *vncnetwork.ClipboardData)
	}
	ch := make(chan *vncnetwork.ClipboardData, 1)
	(*waiters)[requestID] = ch
	return ch
}

func (p *Process) unregisterClipboardWaiter(ack bool, requestID uint64) {
	p.clipboardMu.Lock()
	defer p.clipboardMu.Unlock()
	if ack {
		delete(p.clipboardAckWaiters, requestID)
		return
	}
	delete(p.clipboardWaiters, requestID)
}

// SetClipboard reassembles transport chunks before forwarding one complete
// item to the worker process.
func (p *Process) SetClipboard(data *network.VncClipboard) error {
	p.clipboardMu.Lock()
	if p.clipboardTransfers == nil {
		p.clipboardTransfers = network.NewVNCClipboardAssembler()
	}
	assembler := p.clipboardTransfers
	p.clipboardMu.Unlock()
	item, complete, err := assembler.Add(data)
	if err != nil || !complete {
		return err
	}
	msg := vncnetwork.VncMsg{
		XType: vncnetwork.VncMsg_clipboard_event,
		Payload: &vncnetwork.VncMsg_Clipboard{Clipboard: &vncnetwork.ClipboardData{
			Set:       true,
			XType:     vncnetwork.ClipboardDataType(item.Type),
			Name:      item.Name,
			Mime:      item.MIME,
			RequestId: data.GetRequestId(),
		}},
	}
	if item.Type == network.VncClipboard_text {
		msg.GetClipboard().Payload = &vncnetwork.ClipboardData_Data{Data: string(item.Data)}
	} else {
		msg.GetClipboard().Payload = &vncnetwork.ClipboardData_BinaryData{BinaryData: item.Data}
	}
	requestID := data.GetRequestId()
	ackCh := p.registerClipboardWaiter(true, requestID)
	defer p.unregisterClipboardWaiter(true, requestID)
	if !p.send(&msg) {
		return net.ErrClosed
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case ack := <-ackCh:
		if ack.GetError() != "" {
			return errors.New(ack.GetError())
		}
		return nil
	case <-timer.C:
		return errors.New("clipboard set timeout")
	case <-p.doneChan():
		return net.ErrClosed
	}
}

// GetClipboard gets one complete clipboard item from the worker. The timeout
// prevents a lost response from blocking the VNC event loop forever.
func (p *Process) GetClipboard(requestID uint64) (network.ClipboardItem, error) {
	var empty network.ClipboardItem
	responses := p.registerClipboardWaiter(false, requestID)
	defer p.unregisterClipboardWaiter(false, requestID)
	var msg vncnetwork.VncMsg
	msg.XType = vncnetwork.VncMsg_clipboard_event
	msg.Payload = &vncnetwork.VncMsg_Clipboard{
		Clipboard: &vncnetwork.ClipboardData{Set: false, RequestId: requestID},
	}
	if !p.send(&msg) {
		return empty, net.ErrClosed
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case data := <-responses:
		if data.GetError() != "" {
			return empty, errors.New(data.GetError())
		}
		item := network.ClipboardItem{
			Type: network.VncClipboardType(data.GetXType()),
			Name: data.GetName(),
			MIME: data.GetMime(),
		}
		if item.Type == network.VncClipboard_text {
			item.Data = []byte(data.GetData())
		} else {
			item.Data = data.GetBinaryData()
		}
		if item.Type == network.VncClipboard_text && item.MIME == "" {
			item.MIME = "text/plain"
		}
		if item.Type == network.VncClipboard_image && item.MIME == "" {
			item.MIME = "image/png"
		}
		return item, nil
	case <-timer.C:
		return empty, errors.New("clipboard timeout")
	case <-p.doneChan():
		return empty, net.ErrClosed
	}
}
