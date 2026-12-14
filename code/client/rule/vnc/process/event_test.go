package process

import (
	"bytes"
	"testing"
	"time"

	"org.mutantcat.chickreomte/code/client/rule/vnc/vncnetwork"
	"org.mutantcat.chickreomte/code/network"
)

func TestSetClipboardReassemblesBeforeForwarding(t *testing.T) {
	data := bytes.Repeat([]byte("clipboard"), network.VNCClipboardChunkSize)
	chunks, err := network.NewVNCClipboardChunks(1, network.ClipboardItem{
		Type: network.VncClipboard_file,
		Name: "sample.bin",
		Data: data,
	})
	if err != nil {
		t.Fatal(err)
	}
	writes := make(chan *vncnetwork.VncMsg, 4)
	p := &Process{chWrite: writes}
	forwarded := make(chan *vncnetwork.VncMsg, 1)
	go func() {
		msg := <-writes
		forwarded <- msg
		p.clipboardMu.Lock()
		ackCh := p.clipboardAckWaiters[msg.GetClipboard().GetRequestId()]
		p.clipboardMu.Unlock()
		if ackCh != nil {
			ackCh <- &vncnetwork.ClipboardData{Ack: true, RequestId: msg.GetClipboard().GetRequestId()}
		}
	}()
	for _, chunk := range chunks {
		if err := p.SetClipboard(chunk); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case msg := <-forwarded:
		item := msg.GetClipboard()
		if !item.GetSet() || item.GetXType() != vncnetwork.ClipboardData_file || item.GetName() != "sample.bin" {
			t.Fatalf("unexpected clipboard message: %v", item)
		}
		if !bytes.Equal(item.GetBinaryData(), data) {
			t.Fatal("forwarded clipboard data mismatch")
		}
	case <-time.After(time.Second):
		t.Fatal("complete clipboard item was not forwarded")
	}
}

func TestSetClipboardWaitsForMatchingAcknowledgment(t *testing.T) {
	chunks, err := network.NewVNCClipboardChunks(1, network.ClipboardItem{Type: network.VncClipboard_text, Data: []byte("text")})
	if err != nil {
		t.Fatal(err)
	}
	chunks[0].RequestId = 42
	writes := make(chan *vncnetwork.VncMsg, 1)
	p := &Process{chWrite: writes}
	go func() {
		msg := <-writes
		p.clipboardMu.Lock()
		ackCh := p.clipboardAckWaiters[msg.GetClipboard().GetRequestId()]
		p.clipboardMu.Unlock()
		if ackCh != nil {
			ackCh <- &vncnetwork.ClipboardData{Ack: true, RequestId: msg.GetClipboard().GetRequestId()}
		}
	}()
	if err := p.SetClipboard(chunks[0]); err != nil {
		t.Fatal(err)
	}
}

func TestGetClipboardMatchesRequestID(t *testing.T) {
	writes := make(chan *vncnetwork.VncMsg, 1)
	p := &Process{chWrite: writes}
	go func() {
		request := <-writes
		if request.GetClipboard().GetRequestId() != 7 {
			t.Errorf("request ID was not forwarded: %d", request.GetClipboard().GetRequestId())
		}
		p.clipboardMu.Lock()
		responseCh := p.clipboardWaiters[request.GetClipboard().GetRequestId()]
		p.clipboardMu.Unlock()
		if responseCh != nil {
			responseCh <- &vncnetwork.ClipboardData{
				Set: true, RequestId: 7, XType: vncnetwork.ClipboardData_text,
				Payload: &vncnetwork.ClipboardData_Data{Data: "expected"},
			}
		}
	}()
	item, err := p.GetClipboard(7)
	if err != nil {
		t.Fatal(err)
	}
	if string(item.Data) != "expected" {
		t.Fatalf("unexpected response: %q", item.Data)
	}
}
