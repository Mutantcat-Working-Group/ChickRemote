package vnc

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	"org.mutantcat.chickreomte/code/network"
)

func testVncImage(encode network.VncImageEncoding, width, height uint32, data []byte) *network.VncImage {
	return &network.VncImage{
		Encode: encode,
		Data:   data,
		XInfo: &network.VncImageInfo{
			ScreenWidth:  width,
			ScreenHeight: height,
			RectWidth:    width,
			RectHeight:   height,
		},
	}
}

func TestDecodeImageRejectsMalformedFrames(t *testing.T) {
	tests := []*network.VncImage{
		nil,
		{Encode: network.VncImage_raw},
		testVncImage(network.VncImage_raw, 2, 2, []byte{1}),
		testVncImage(network.VncImage_jpeg, 2, 2, []byte("not a jpeg")),
		testVncImage(network.VncImage_png, 2, 2, nil),
	}
	for i, img := range tests {
		if _, err := decodeImage(img); err == nil {
			t.Fatalf("test %d: malformed image was accepted", i)
		}
	}
}

func TestDecodeImageRejectsOversizedJPEG(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, img, nil); err != nil {
		t.Fatal(err)
	}
	frame := testVncImage(network.VncImage_jpeg, uint32(img.Bounds().Dx()), uint32(img.Bounds().Dy()), encoded.Bytes())
	frame.XInfo.RectWidth = 9
	if _, err := decodeImage(frame); err == nil {
		t.Fatal("mismatched JPEG dimensions were accepted")
	}
}

func TestDecodeImageAcceptsRawAndJPEG(t *testing.T) {
	raw := []byte{1, 2, 3, 255}
	if got, err := decodeImage(testVncImage(network.VncImage_raw, 1, 1, raw)); err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("raw decode = %v, %v", got, err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, img, nil); err != nil {
		t.Fatal(err)
	}
	got, err := decodeImage(testVncImage(network.VncImage_jpeg, 2, 2, encoded.Bytes()))
	if err != nil || len(got) != 16 {
		t.Fatalf("jpeg decode length = %d, err = %v", len(got), err)
	}
}
