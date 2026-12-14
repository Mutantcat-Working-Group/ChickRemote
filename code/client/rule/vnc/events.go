package vnc

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/lwch/logging"
	"org.mutantcat.chickreomte/code/network"
)

func (link *Link) mouseEvent(data []byte) {
	var payload struct {
		Payload struct {
			Button string `json:"button"`
			Status string `json:"status"`
			X      int    `json:"x"`
			Y      int    `json:"y"`
		} `json:"payload"`
	}
	err := json.Unmarshal(data, &payload)
	if err != nil {
		logging.Error("unmarshal: %v", err)
		return
	}
	link.remote.SendVNCMouse(link.target, link.id,
		payload.Payload.Button, payload.Payload.Status, payload.Payload.X, payload.Payload.Y)
}

func (link *Link) keyboardEvent(data []byte) {
	var payload struct {
		Payload struct {
			Status string `json:"status"`
			Key    string `json:"key"`
		} `json:"payload"`
	}
	err := json.Unmarshal(data, &payload)
	if err != nil {
		logging.Error("unmarshal: %v", err)
		return
	}
	link.remote.SendVNCKeyboard(link.target, link.id,
		payload.Payload.Status, payload.Payload.Key)
}

func (link *Link) cadEvent() {
	link.remote.SendVNCCADEvent(link.target, link.id)
}

type clipboardEventResult struct {
	Action   string `json:"action"`
	OK       bool   `json:"ok"`
	Error    string `json:"error"`
	Request  string `json:"request"`
	PasteKey string `json:"paste_key"`
}

func (link *Link) clipboardEvent(data []byte) clipboardEventResult {
	var payload struct {
		Payload struct {
			Type    string `json:"type"`
			Name    string `json:"name"`
			MIME    string `json:"mime"`
			Data    string `json:"data"`
			Request string `json:"request"`
		} `json:"payload"`
	}
	result := clipboardEventResult{Action: "clipboard_result"}
	if err := json.Unmarshal(data, &payload); err != nil {
		result.Error = err.Error()
		return result
	}
	result.Request = payload.Payload.Request
	fail := func(err error) clipboardEventResult {
		result.Error = err.Error()
		return result
	}
	if link.parent == nil {
		return fail(errors.New("clipboard link is closed"))
	}
	item := network.ClipboardItem{
		Type: network.VncClipboard_text,
		Name: payload.Payload.Name,
		MIME: payload.Payload.MIME,
		Data: []byte(payload.Payload.Data),
	}
	switch payload.Payload.Type {
	case "", "text":
	case "image":
		item.Type = network.VncClipboard_image
		decoded, err := base64.StdEncoding.DecodeString(payload.Payload.Data)
		if err != nil {
			return fail(err)
		}
		item.Data = decoded
	case "file":
		item.Type = network.VncClipboard_file
		decoded, err := base64.StdEncoding.DecodeString(payload.Payload.Data)
		if err != nil {
			return fail(err)
		}
		item.Data = decoded
	default:
		return fail(errors.New("unsupported clipboard type"))
	}
	requestID := link.parent.clipboardRequestID.Add(1)
	responses := make(chan *network.VncClipboard, 1)
	link.parent.clipboardMu.Lock()
	if link.parent.clipboardSetWaiters == nil {
		link.parent.clipboardSetWaiters = make(map[uint64]chan *network.VncClipboard)
	}
	link.parent.clipboardSetWaiters[requestID] = responses
	link.parent.clipboardMu.Unlock()
	defer func() {
		link.parent.clipboardMu.Lock()
		delete(link.parent.clipboardSetWaiters, requestID)
		link.parent.clipboardMu.Unlock()
	}()
	if err := link.remote.SendVNCClipboardResponse(link.target, link.id, requestID, item); err != nil {
		return fail(err)
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case ack := <-responses:
		if ack == nil || !ack.GetAck() {
			return fail(errors.New("invalid clipboard acknowledgment"))
		}
		if ack.GetError() != "" {
			return fail(errors.New(ack.GetError()))
		}
		result.OK = true
		result.PasteKey = ack.GetPasteKey()
		if result.PasteKey == "" {
			result.PasteKey = "control"
		}
		return result
	case <-timer.C:
		return fail(errors.New("clipboard set timeout"))
	}
}

func (link *Link) scrollEvent(data []byte) {
	var payload struct {
		Payload struct {
			X int32 `json:"x"`
			Y int32 `json:"y"`
		} `json:"payload"`
	}
	err := json.Unmarshal(data, &payload)
	if err != nil {
		logging.Error("unmarshal: %v", err)
		return
	}
	link.remote.SendVNCScroll(link.target, link.id,
		payload.Payload.X, payload.Payload.Y)
}
