package shell

import (
	"bytes"
	"errors"
	"net"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestOutputDecoderPreservesSplitUTF8(t *testing.T) {
	want := []byte("hello 世界")
	decoder := outputDecoder{encoding: shellEncodingUTF8}
	var got []byte
	for _, b := range want {
		got = append(got, decoder.Decode([]byte{b})...)
	}
	got = append(got, decoder.Flush()...)
	if !bytes.Equal(got, want) {
		t.Fatalf("decoded %q, want %q", got, want)
	}
}

func TestOutputDecoderPrefersUTF8(t *testing.T) {
	want := []byte("你好，PowerShell")
	var decoder outputDecoder
	got := append(decoder.Decode(want), decoder.Flush()...)
	if !bytes.Equal(got, want) {
		t.Fatalf("decoded %q, want %q", got, want)
	}
}

func TestOutputDecoderFallsBackToGBK(t *testing.T) {
	// Use text whose GBK bytes are not also valid UTF-8, since the two
	// encodings are ambiguous for some short sequences.
	want := []byte("世界\n")
	encoded, err := simplifiedchinese.GBK.NewEncoder().Bytes(want)
	if err != nil {
		t.Fatal(err)
	}
	var decoder outputDecoder
	got := append(decoder.Decode(encoded), decoder.Flush()...)
	if !bytes.Equal(got, want) {
		t.Fatalf("decoded %q, want %q", got, want)
	}
}

func TestOutputDecoderPreservesSplitGBK(t *testing.T) {
	want := []byte("你好")
	encoded, err := simplifiedchinese.GBK.NewEncoder().Bytes(want)
	if err != nil {
		t.Fatal(err)
	}
	decoder := outputDecoder{encoding: shellEncodingGBK}
	var got []byte
	for _, b := range encoded {
		got = append(got, decoder.Decode([]byte{b})...)
	}
	got = append(got, decoder.Flush()...)
	if !bytes.Equal(got, want) {
		t.Fatalf("decoded %q, want %q", got, want)
	}
}

func TestOutputDecoderDoesNotDuplicateASCII(t *testing.T) {
	var decoder outputDecoder
	got := append(decoder.Decode([]byte("abc")), decoder.Decode([]byte("def"))...)
	if string(got) != "abcdef" {
		t.Fatalf("decoded %q", got)
	}
}

func TestOutputDecoderFlushesIncompleteBytes(t *testing.T) {
	var decoder outputDecoder
	if got := decoder.Decode([]byte{0xe4}); len(got) != 0 {
		t.Fatalf("unexpected complete output %q", got)
	}
	if got := decoder.Flush(); !bytes.Equal(got, []byte{0xe4}) {
		t.Fatalf("flush = %q", got)
	}
}

func TestExecRejectsClosedLink(t *testing.T) {
	link := &Link{closed: true}
	if err := link.Exec(); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("Exec on closed link = %v", err)
	}
}

func TestEncodingChecksAcceptTruncatedInput(t *testing.T) {
	for _, data := range [][]byte{{0xe4}, {0xe4, 0xb8}, {0x81}, {0xff}} {
		_ = isUtf8(data)
		_ = isGBK(data)
	}
}
