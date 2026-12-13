package shell

import (
	"runtime"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func isGBK(data []byte) bool {
	for i := 0; i < len(data); {
		if data[i] <= 0x7f {
			i++
			continue
		}
		if i+1 >= len(data) || data[i] < 0x81 || data[i] > 0xfe ||
			data[i+1] < 0x40 || data[i+1] > 0xfe || data[i+1] == 0xf7 {
			return false
		}
		i += 2
	}
	return true
}

func preNUm(data byte) int {
	var mask byte = 0x80
	var num int
	for i := 0; i < 8; i++ {
		if (data & mask) == mask {
			num++
			mask = mask >> 1
		} else {
			break
		}
	}
	return num
}

func isUtf8(data []byte) bool {
	return utf8.Valid(data)
}

type shellEncoding uint8

const (
	shellEncodingUnknown shellEncoding = iota
	shellEncodingUTF8
	shellEncodingGBK
	shellEncodingRaw
)

// outputDecoder preserves multibyte characters split across pipe reads. The
// encoding is selected from the first non-ASCII bytes; ASCII output can be
// emitted immediately without prematurely assuming UTF-8 on Windows shells.
type outputDecoder struct {
	encoding shellEncoding
	pending  []byte
}

func (d *outputDecoder) Decode(data []byte) []byte {
	if len(data) == 0 {
		return nil
	}
	d.pending = append(d.pending, data...)
	data = d.pending
	if d.encoding == shellEncodingUnknown {
		// Native Windows console output is still commonly GBK/OEM. UTF-8 and
		// GBK are ambiguous for some short byte sequences, so use the platform
		// default instead of guessing from the first character.
		if runtime.GOOS == "windows" {
			d.encoding = shellEncodingGBK
		} else if isASCII(data) {
			d.pending = nil
			return append([]byte(nil), data...)
		} else if utf8.Valid(data) {
			d.encoding = shellEncodingUTF8
		} else if incompleteUTF8Suffix(data) > 0 {
			return nil
		} else if isGBK(data) {
			d.encoding = shellEncodingGBK
		} else if incompleteGBKSuffix(data) {
			return nil
		} else {
			d.encoding = shellEncodingRaw
		}
	}

	complete := len(data)
	switch d.encoding {
	case shellEncodingUTF8:
		complete -= incompleteUTF8Suffix(data)
	case shellEncodingGBK:
		if incompleteGBKSuffix(data) {
			complete--
		}
	}
	out := append([]byte(nil), data[:complete]...)
	d.pending = append(d.pending[:0], data[complete:]...)
	if d.encoding == shellEncodingGBK && complete > 0 {
		decoded, err := simplifiedchinese.GBK.NewDecoder().Bytes(out)
		if err == nil {
			out = decoded
		}
	}
	return out
}

// Flush returns an incomplete trailing sequence instead of silently dropping it.
func (d *outputDecoder) Flush() []byte {
	out := append([]byte(nil), d.pending...)
	d.pending = nil
	return out
}

func isASCII(data []byte) bool {
	for _, b := range data {
		if b >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func incompleteUTF8Suffix(data []byte) int {
	for i := len(data) - 1; i >= 0 && len(data)-i <= utf8.UTFMax; i-- {
		if !utf8.RuneStart(data[i]) {
			continue
		}
		if !utf8.FullRune(data[i:]) {
			return len(data) - i
		}
		return 0
	}
	return 0
}

func incompleteGBKSuffix(data []byte) bool {
	for i := 0; i < len(data); {
		if data[i] <= 0x7f {
			i++
			continue
		}
		if i+1 == len(data) {
			return data[i] >= 0x81 && data[i] <= 0xfe
		}
		i += 2
	}
	return false
}
