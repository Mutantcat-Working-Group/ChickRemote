package clipboard

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func testPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	img.SetNRGBA(0, 0, color.NRGBA{R: 12, G: 34, B: 56, A: 255})
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestReadClipboardFileLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large.bin")
	if err := os.WriteFile(path, make([]byte, MaxFileSize+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readClipboardFile(path); err == nil {
		t.Fatal("oversized clipboard file was accepted")
	}
}

func TestItemConstants(t *testing.T) {
	if ItemText != "text" || ItemImage != "image" || ItemFile != "file" {
		t.Fatal("unexpected item type constants")
	}
}

func TestValidateItemsNormalizes(t *testing.T) {
	items := []Item{
		{Type: ItemText, Data: []byte("hello")},
		{Type: ItemImage, Data: testPNG(t)},
		{Type: ItemFile, Name: "hello.txt", Data: []byte("hello")},
	}
	normalized := append([]Item(nil), items...)
	if err := validateItems(normalized); err != nil {
		t.Fatal(err)
	}
	if normalized[0].MIME != "text/plain" || normalized[1].MIME != "image/png" || normalized[2].MIME != "application/octet-stream" {
		t.Fatalf("unexpected MIME types: %+v", normalized)
	}
}

func TestValidateItemsRejectsUnsupportedAndInvalidData(t *testing.T) {
	tests := []struct {
		name string
		item Item
	}{
		{"type", Item{Type: "other"}},
		{"NUL text", Item{Type: ItemText, Data: []byte{'a', 0, 'b'}}},
		{"invalid UTF-8 text", Item{Type: ItemText, Data: []byte{0xff, 0xfe}}},
		{"image", Item{Type: ItemImage, Data: []byte("not PNG")}},
		{"file name", Item{Type: ItemFile}},
		{"file traversal", Item{Type: ItemFile, Name: "../secret"}},
		{"windows path", Item{Type: ItemFile, Name: `dir\secret`}},
		{"reserved character", Item{Type: ItemFile, Name: "a:b"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := validateItems([]Item{test.item}); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestWriteAllEmpty(t *testing.T) {
	if err := WriteAll(nil); !errors.Is(err, ErrEmptyItems) {
		t.Fatalf("expected ErrEmptyItems, got %v", err)
	}
}
