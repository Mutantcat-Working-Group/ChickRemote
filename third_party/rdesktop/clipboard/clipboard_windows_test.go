package clipboard

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"reflect"
	"testing"
)

func TestMakeAndParseHDrop(t *testing.T) {
	paths := []string{`C:\Temp\hello.txt`, `D:\图片\测试.png`}
	data, err := makeHDrop(paths)
	if err != nil {
		t.Fatal(err)
	}
	if binary.LittleEndian.Uint32(data[0:4]) != 20 || binary.LittleEndian.Uint32(data[16:20]) != 1 {
		t.Fatal("invalid DROPFILES header")
	}
	got, err := parseHDrop(data)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, paths) {
		t.Fatalf("got %q, want %q", got, paths)
	}
}

func TestDIBToPNG24BitBottomUp(t *testing.T) {
	// One red pixel, 24bpp BGR, one padded row per scanline.
	dib := make([]byte, 40+4)
	binary.LittleEndian.PutUint32(dib[0:4], 40)
	binary.LittleEndian.PutUint32(dib[4:8], 1)
	binary.LittleEndian.PutUint32(dib[8:12], 1)
	binary.LittleEndian.PutUint16(dib[12:14], 1)
	binary.LittleEndian.PutUint16(dib[14:16], 24)
	binary.LittleEndian.PutUint32(dib[16:20], 0)
	dib[40], dib[41], dib[42] = 0, 0, 255 // B, G, R
	data, err := dibToPNG(dib)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := img.At(0, 0).RGBA()
	if r != 0xffff || g != 0 || b != 0 {
		t.Fatalf("unexpected pixel: %x %x %x", r, g, b)
	}
}

func TestDIBToPNGRejectsTruncatedData(t *testing.T) {
	if _, err := dibToPNG([]byte{1, 2, 3}); err == nil {
		t.Fatal("expected error")
	}
}

func TestDIBToPNGRejectsTruncatedColorMasks(t *testing.T) {
	dib := make([]byte, 52)
	binary.LittleEndian.PutUint32(dib[0:4], 52)
	binary.LittleEndian.PutUint32(dib[4:8], 1)
	binary.LittleEndian.PutUint32(dib[8:12], 1)
	binary.LittleEndian.PutUint16(dib[12:14], 1)
	binary.LittleEndian.PutUint16(dib[14:16], 32)
	binary.LittleEndian.PutUint32(dib[16:20], 6)
	if _, err := dibToPNG(dib); err == nil {
		t.Fatal("expected error")
	}
}

func TestDIBToPNGRejectsHugePalette(t *testing.T) {
	dib := make([]byte, 40)
	binary.LittleEndian.PutUint32(dib[0:4], 40)
	binary.LittleEndian.PutUint32(dib[4:8], 1)
	binary.LittleEndian.PutUint32(dib[8:12], 1)
	binary.LittleEndian.PutUint16(dib[12:14], 1)
	binary.LittleEndian.PutUint16(dib[14:16], 8)
	binary.LittleEndian.PutUint32(dib[32:36], ^uint32(0))
	if _, err := dibToPNG(dib); err == nil {
		t.Fatal("expected error")
	}
}
