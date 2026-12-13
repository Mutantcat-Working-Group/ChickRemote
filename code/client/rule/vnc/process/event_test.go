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
	for i, chunk := range chunks {
		if err := p.SetClipboard(chunk); err != nil {
			t.Fatal(err)
		}
		if i < len(chunks)-1 {
			select {
			case <-writes:
				t.Fatal("incomplete clipboard item was forwarded")
			default:
			}
		}
	}
	select {
	case msg := <-writes:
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
	acks := make(chan *vncnetwork.ClipboardData, 1)
	p := &Process{chWrite: writes, chClipboardAck: acks}
	go func() {
		msg := <-writes
		acks <- &vncnetwork.ClipboardData{Ack: true, RequestId: msg.GetClipboard().GetRequestId()}
	}()
	if err := p.SetClipboard(chunks[0]); err != nil {
		t.Fatal(err)
	}
}

func TestGetClipboardMatchesRequestID(t *testing.T) {
	writes := make(chan *vncnetwork.VncMsg, 1)
	responses := make(chan *vncnetwork.ClipboardData, 2)
	p := &Process{chWrite: writes, chClipboard: responses}
	responses <- &vncnetwork.ClipboardData{Set: true, RequestId: 99, XType: vncnetwork.ClipboardData_text}
	responses <- &vncnetwork.ClipboardData{
		Set: true, RequestId: 7, XType: vncnetwork.ClipboardData_text,
		Payload: &vncnetwork.ClipboardData_Data{Data: "expected"},
	}
	item, err := p.GetClipboard(7)
	if err != nil {
		t.Fatal(err)
	}
	if string(item.Data) != "expected" {
		t.Fatalf("unexpected response: %q", item.Data)
	}
	request := <-writes
	if request.GetClipboard().GetRequestId() != 7 {
		t.Fatal("request ID was not forwarded")
	}
}
