package network

import (
	"bytes"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
)

func TestClipboardChunksRoundTrip(t *testing.T) {
	for _, item := range []ClipboardItem{
		{Type: VncClipboard_text, MIME: "text/plain", Data: bytes.Repeat([]byte("x"), VNCClipboardChunkSize*2+17)},
		{Type: VncClipboard_text, MIME: "text/plain", Data: []byte(strings.Repeat("汉", VNCClipboardChunkSize))},
		{Type: VncClipboard_image, MIME: "image/png", Data: bytes.Repeat([]byte{1, 2, 3}, VNCClipboardChunkSize)},
		{Type: VncClipboard_file, Name: "test.bin", Data: []byte("file")},
		{Type: VncClipboard_text, Data: []byte{}},
	} {
		chunks, err := NewVNCClipboardChunks(7, item)
		if err != nil {
			t.Fatal(err)
		}
		if len(chunks) == 0 {
			t.Fatal("no chunks generated")
		}
		for _, chunk := range chunks {
			data, err := proto.Marshal(chunk)
			if err != nil {
				t.Fatal(err)
			}
			if len(data) > 60*1024 {
				t.Fatalf("clipboard chunk too large: %d", len(data))
			}
		}
		assembler := NewVNCClipboardAssembler()
		var got ClipboardItem
		for i, chunk := range chunks {
			var complete bool
			got, complete, err = assembler.Add(chunk)
			if err != nil {
				t.Fatal(err)
			}
			if complete != (i == len(chunks)-1) {
				t.Fatalf("chunk %d completion = %v", i, complete)
			}
		}
		if got.Type != item.Type || got.Name != item.Name || !bytes.Equal(got.Data, item.Data) {
			t.Fatalf("round trip mismatch: %#v", got)
		}
	}
}

func TestClipboardAssemblerRejectsInvalidMetadata(t *testing.T) {
	chunk := &VncClipboard{Set: true, XType: VncClipboard_text, ChunkTotal: 2, ChunkIndex: 1}
	if _, _, err := NewVNCClipboardAssembler().Add(chunk); err == nil {
		t.Fatal("out-of-order first chunk was accepted")
	}
	chunk.ChunkIndex = 2
	if _, _, err := NewVNCClipboardAssembler().Add(chunk); err == nil {
		t.Fatal("invalid chunk index was accepted")
	}
}

func TestClipboardAssemblerLimitsActiveTransfers(t *testing.T) {
	assembler := NewVNCClipboardAssembler()
	for i := 0; i < maxClipboardTransfers; i++ {
		_, _, err := assembler.Add(&VncClipboard{
			Set: true, XType: VncClipboard_text, TransferId: uint64(i + 1), ChunkTotal: 2,
			Payload: &VncClipboard_Data{Data: "partial"},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := assembler.Add(&VncClipboard{
		Set: true, XType: VncClipboard_text, TransferId: 999, ChunkTotal: 2,
		Payload: &VncClipboard_Data{Data: "partial"},
	}); err == nil {
		t.Fatal("unbounded active clipboard transfers were accepted")
	}
}

func TestClipboardRejectsOversizedItem(t *testing.T) {
	if _, err := NewVNCClipboardChunks(1, ClipboardItem{Type: VncClipboard_text, Data: make([]byte, MaxVNCClipboardSize+1)}); err == nil {
		t.Fatal("oversized clipboard item was accepted")
	}
}
