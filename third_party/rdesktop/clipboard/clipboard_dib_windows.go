package clipboard

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"syscall"
	"unicode/utf16"
)

func dibToPNG(dib []byte) ([]byte, error) {
	if len(dib) < 40 {
		return nil, errors.New("DIB header is truncated")
	}
	headerSize := int(binary.LittleEndian.Uint32(dib[0:4]))
	if headerSize < 40 || headerSize > len(dib) {
		return nil, fmt.Errorf("invalid DIB header size %d", headerSize)
	}
	width := int(int32(binary.LittleEndian.Uint32(dib[4:8])))
	height := int(int32(binary.LittleEndian.Uint32(dib[8:12])))
	bpp := int(binary.LittleEndian.Uint16(dib[14:16]))
	compression := binary.LittleEndian.Uint32(dib[16:20])
	if width <= 0 || height == 0 || width > 32768 || height > 32768 || height == math.MinInt32 {
		return nil, errors.New("invalid DIB dimensions")
	}
	topDown := height < 0
	if topDown {
		height = -height
	}
	if compression != 0 && compression != 3 && compression != 6 {
		return nil, fmt.Errorf("unsupported DIB compression %d", compression)
	}
	offset := headerSize
	var masks [4]uint32
	maskCount := 0
	switch compression {
	case 3: // BI_BITFIELDS
		maskCount = 3
	case 6: // BI_ALPHABITFIELDS
		maskCount = 4
	}
	if maskCount > 0 {
		if headerSize >= 52 {
			if len(dib) < 40+maskCount*4 {
				return nil, errors.New("DIB color masks are truncated")
			}
			for i := 0; i < maskCount; i++ {
				masks[i] = binary.LittleEndian.Uint32(dib[40+i*4:])
			}
		} else {
			if len(dib) < offset+maskCount*4 {
				return nil, errors.New("DIB color masks are truncated")
			}
			for i := 0; i < maskCount; i++ {
				masks[i] = binary.LittleEndian.Uint32(dib[offset+i*4:])
			}
			offset += maskCount * 4
		}
	}
	paletteStart := headerSize + maskCount*4
	if headerSize >= 52 {
		paletteStart = headerSize
	}
	colorsUsed := int64(binary.LittleEndian.Uint32(dib[32:36]))
	paletteEntries := colorsUsed
	if bpp <= 8 {
		if paletteEntries == 0 {
			paletteEntries = 1 << bpp
		}
	}
	offset64 := int64(paletteStart) + paletteEntries*4
	if offset64 < 0 || offset64 > int64(len(dib)) {
		return nil, errors.New("DIB palette is truncated")
	}
	offset = int(offset64)
	rowSize64 := ((int64(width)*int64(bpp) + 31) / 32) * 4
	if rowSize64 <= 0 || int64(len(dib)-offset) < rowSize64*int64(height) {
		return nil, errors.New("DIB pixel data is truncated")
	}
	rowSize := int(rowSize64)

	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	maskColor := func(pixel uint32, mask uint32) uint8 {
		if mask == 0 {
			return 0
		}
		shift := 0
		for mask&(1<<shift) == 0 {
			shift++
		}
		max := uint32(^uint32(0)) >> (32 - bits(mask))
		return uint8((uint64(pixel&mask) >> shift) * 255 / uint64(max))
	}
	for y := 0; y < height; y++ {
		srcY := y
		if !topDown {
			srcY = height - 1 - y
		}
		row := dib[offset+srcY*rowSize:]
		for x := 0; x < width; x++ {
			var c color.NRGBA
			switch bpp {
			case 32:
				pixel := binary.LittleEndian.Uint32(row[x*4:])
				if maskCount > 0 {
					c = color.NRGBA{R: maskColor(pixel, masks[0]), G: maskColor(pixel, masks[1]), B: maskColor(pixel, masks[2]), A: 255}
					if maskCount == 4 {
						c.A = maskColor(pixel, masks[3])
					}
				} else {
					c = color.NRGBA{R: row[x*4+2], G: row[x*4+1], B: row[x*4], A: 255}
				}
			case 24:
				c = color.NRGBA{R: row[x*3+2], G: row[x*3+1], B: row[x*3], A: 255}
			case 8, 4, 1:
				index := 0
				switch bpp {
				case 8:
					index = int(row[x])
				case 4:
					index = int((row[x/2] >> (4 * (1 - uint(x)%2))) & 0x0f)
				case 1:
					index = int((row[x/8] >> (7 - uint(x)%8)) & 1)
				}
				if index >= int(paletteEntries) {
					return nil, errors.New("DIB palette index is out of range")
				}
				palette := dib[paletteStart+index*4:]
				c = color.NRGBA{R: palette[2], G: palette[1], B: palette[0], A: 255}
			default:
				return nil, fmt.Errorf("unsupported DIB bit depth %d", bpp)
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func bits(v uint32) int {
	n := 0
	for v != 0 {
		n += int(v & 1)
		v >>= 1
	}
	return n
}

func makeHDrop(paths []string) ([]byte, error) {
	if len(paths) == 0 {
		return nil, errors.New("HDROP requires at least one path")
	}
	encoded := make([][]uint16, len(paths))
	size := 20
	for i, path := range paths {
		if path == "" {
			return nil, errors.New("HDROP path is empty")
		}
		units, err := syscall.UTF16FromString(path)
		if err != nil {
			return nil, err
		}
		encoded[i] = units
		size += len(units) * 2
	}
	size += 2 // final extra NUL
	data := make([]byte, size)
	binary.LittleEndian.PutUint32(data[0:4], 20)  // DROPFILES.pFiles
	binary.LittleEndian.PutUint32(data[16:20], 1) // DROPFILES.fWide
	offset := 20
	for _, units := range encoded {
		for _, u := range units {
			binary.LittleEndian.PutUint16(data[offset:offset+2], u)
			offset += 2
		}
	}
	return data, nil
}

func utf16Decode(data []byte) string {
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(data[i*2:])
	}
	return string(utf16.Decode(units))
}

func parseHDrop(data []byte) ([]string, error) {
	if len(data) < 20 {
		return nil, errors.New("CF_HDROP header is truncated")
	}
	offset := int(binary.LittleEndian.Uint32(data[0:4]))
	wide := binary.LittleEndian.Uint32(data[16:20]) != 0
	if offset < 20 || offset >= len(data) {
		return nil, errors.New("invalid CF_HDROP file list offset")
	}
	var paths []string
	for offset+1 < len(data) {
		start := offset
		if wide {
			for offset+1 < len(data) && binary.LittleEndian.Uint16(data[offset:offset+2]) != 0 {
				offset += 2
			}
			if offset+1 >= len(data) {
				return nil, errors.New("unterminated CF_HDROP file list")
			}
			paths = append(paths, utf16Decode(data[start:offset]))
			offset += 2
		} else {
			for offset < len(data) && data[offset] != 0 {
				offset++
			}
			if offset >= len(data) {
				return nil, errors.New("unterminated CF_HDROP file list")
			}
			paths = append(paths, string(data[start:offset]))
			offset++
		}
		if len(paths) > 0 && ((wide && offset+1 < len(data) && binary.LittleEndian.Uint16(data[offset:offset+2]) == 0) || (!wide && offset < len(data) && data[offset] == 0)) {
			break
		}
	}
	if len(paths) == 0 {
		return nil, ErrNoContent
	}
	return paths, nil
}
