// code from https://github.com/go-vgo/robotgo/blob/master/clipboard/clipboard_windows.go

package clipboard

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	cfUnicodetext = 13
	cfDib         = 8
	cfHDrop       = 15
	// gmemFixed     = 0x0000
	gmemMoveable = 0x0002
)

var (
	user32             = syscall.MustLoadDLL("user32")
	openClipboard      = user32.MustFindProc("OpenClipboard")
	closeClipboard     = user32.MustFindProc("CloseClipboard")
	emptyClipboard     = user32.MustFindProc("EmptyClipboard")
	getClipboardData   = user32.MustFindProc("GetClipboardData")
	setClipboardData   = user32.MustFindProc("SetClipboardData")
	registerClipboardF = user32.MustFindProc("RegisterClipboardFormatW")

	kernel32      = syscall.NewLazyDLL("kernel32")
	globalAlloc   = kernel32.NewProc("GlobalAlloc")
	globalSize    = kernel32.NewProc("GlobalSize")
	globalFree    = kernel32.NewProc("GlobalFree")
	globalLock    = kernel32.NewProc("GlobalLock")
	globalUnlock  = kernel32.NewProc("GlobalUnlock")
	rtlMoveMemory = kernel32.NewProc("RtlMoveMemory")

	pngFormat = registerClipboardFormat("PNG")

	// retainedClipboardDirs backs the paths currently advertised through
	// CF_HDROP. A later successful write replaces and removes them.
	retainedClipboardDirs []string
)

func registerClipboardFormat(name string) uintptr {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0
	}
	r, _, _ := registerClipboardF.Call(uintptr(unsafe.Pointer(p)))
	return r
}

// waitOpenClipboard opens the clipboard, waiting for up to a second to do so.
func waitOpenClipboard() error {
	started := time.Now()
	limit := started.Add(time.Second)
	for time.Now().Before(limit) {
		r, _, _ := openClipboard.Call(0)
		if r != 0 {
			return nil
		}
		// Other applications may hold the clipboard briefly; keep waiting.
		time.Sleep(time.Millisecond)
	}
	return errors.New("timeout opening clipboard")
}

func nativeError(op string, err error) error {
	if err == nil || errors.Is(err, syscall.Errno(0)) {
		return fmt.Errorf("%s failed", op)
	}
	return fmt.Errorf("%s: %w", op, err)
}

// Get gets clipboard text. It preserves the original text-only API.
func Get() (string, error) {
	clipboardMu.Lock()
	defer clipboardMu.Unlock()
	err := waitOpenClipboard()
	if err != nil {
		return "", err
	}
	defer closeClipboard.Call()

	h, _, _ := getClipboardData.Call(cfUnicodetext)
	if h == 0 {
		return "", ErrNoContent
	}
	data, err := clipboardBytes(h)
	if err != nil {
		return "", err
	}
	return utf16BytesToString(data), nil
}

func utf16BytesToString(data []byte) string {
	data = data[:len(data)/2*2]
	text := utf16Decode(data)
	if index := strings.IndexByte(text, 0); index >= 0 {
		text = text[:index]
	}
	return text
}

// Set sets text on the clipboard. It preserves the original text-only API.
func Set(text string) error {
	return WriteAll([]Item{{Type: ItemText, Data: []byte(text)}})
}

func clipboardBytes(h uintptr) ([]byte, error) {
	size, _, callErr := globalSize.Call(h)
	if size == 0 {
		return nil, nativeError("GlobalSize", callErr)
	}
	ptr, _, callErr := globalLock.Call(h)
	if ptr == 0 {
		return nil, nativeError("GlobalLock", callErr)
	}
	defer globalUnlock.Call(h)
	data := make([]byte, int(size))
	if len(data) > 0 {
		destination := uintptr(unsafe.Pointer(&data[0]))
		_, _, _ = rtlMoveMemory.Call(destination, ptr, size)
	}
	return data, nil
}

func setClipboardBytes(format, h uintptr) error {
	if h == 0 {
		return errors.New("SetClipboardData received a null handle")
	}
	r, _, callErr := setClipboardData.Call(format, h)
	if r == 0 {
		globalFree.Call(h)
		return nativeError("SetClipboardData", callErr)
	}
	// Windows owns h after a successful SetClipboardData call.
	return nil
}

func allocBytes(data []byte) (uintptr, error) {
	size := len(data)
	if size == 0 {
		size = 1
	}
	h, _, callErr := globalAlloc.Call(gmemMoveable, uintptr(size))
	if h == 0 {
		return 0, nativeError("GlobalAlloc", callErr)
	}
	ptr, _, callErr := globalLock.Call(h)
	if ptr == 0 {
		globalFree.Call(h)
		return 0, nativeError("GlobalLock", callErr)
	}
	if len(data) > 0 {
		source := uintptr(unsafe.Pointer(&data[0]))
		_, _, _ = rtlMoveMemory.Call(ptr, source, uintptr(len(data)))
	}
	// A zero return with ERROR_SUCCESS is valid for GlobalUnlock; the handle
	// remains owned by Windows after SetClipboardData.
	globalUnlock.Call(h)
	return h, nil
}

func readAll() ([]Item, error) {
	if err := waitOpenClipboard(); err != nil {
		return nil, err
	}
	defer closeClipboard.Call()

	var items []Item
	h, _, _ := getClipboardData.Call(cfUnicodetext)
	if h != 0 {
		data, err := clipboardBytes(h)
		if err != nil {
			return nil, err
		}
		items = append(items, Item{Type: ItemText, MIME: "text/plain", Data: []byte(utf16BytesToString(data))})
	}
	if pngFormat != 0 {
		if h, _, _ := getClipboardData.Call(pngFormat); h != 0 {
			data, err := clipboardBytes(h)
			if err != nil {
				return nil, err
			}
			items = append(items, Item{Type: ItemImage, MIME: "image/png", Data: data})
		}
	}
	if len(items) == 0 {
		if h, _, _ := getClipboardData.Call(cfDib); h != 0 {
			data, err := clipboardBytes(h)
			if err != nil {
				return nil, err
			}
			png, err := dibToPNG(data)
			if err != nil {
				return nil, fmt.Errorf("convert CF_DIB to PNG: %w", err)
			}
			items = append(items, Item{Type: ItemImage, MIME: "image/png", Data: png})
		}
	}
	if h, _, _ := getClipboardData.Call(cfHDrop); h != 0 {
		data, err := clipboardBytes(h)
		if err != nil {
			return nil, err
		}
		paths, err := parseHDrop(data)
		if err != nil {
			return nil, err
		}
		for _, path := range paths {
			content, err := readClipboardFile(path)
			if err != nil {
				return nil, fmt.Errorf("read clipboard file %q: %w", path, err)
			}
			items = append(items, Item{Type: ItemFile, MIME: "application/octet-stream", Name: filepath.Base(path), Data: content})
		}
	}
	if len(items) == 0 {
		return nil, ErrNoContent
	}
	return items, nil
}

func writeAll(items []Item) error {
	// CF_HDROP can advertise paths, not inline file bytes. Materialize supplied
	// file data in a private temporary directory before clearing the clipboard.
	// Successful writes intentionally retain that directory: deleting it would
	// invalidate the paths for applications that paste later.
	var tempDirs []string
	var filePaths []string
	committed := false
	defer func() {
		if !committed {
			for _, dir := range tempDirs {
				os.RemoveAll(dir)
			}
		}
	}()
	for i := range items {
		item := &items[i]
		if item.Type == ItemFile {
			dir, err := os.MkdirTemp("", "rdesktop-clipboard-")
			if err != nil {
				return fmt.Errorf("create clipboard file directory: %w", err)
			}
			tempDirs = append(tempDirs, dir)
			path := filepath.Join(dir, item.Name)
			if err := os.WriteFile(path, item.Data, 0600); err != nil {
				return fmt.Errorf("write clipboard file %q: %w", item.Name, err)
			}
			filePaths = append(filePaths, path)
		}
	}
	if err := waitOpenClipboard(); err != nil {
		return err
	}
	defer closeClipboard.Call()
	if r, _, callErr := emptyClipboard.Call(0); r == 0 {
		return nativeError("EmptyClipboard", callErr)
	}
	for i := range items {
		item := &items[i]
		switch item.Type {
		case ItemText:
			data, err := syscall.UTF16FromString(string(item.Data))
			if err != nil {
				return err
			}
			h, err := allocBytes(unsafe.Slice((*byte)(unsafe.Pointer(&data[0])), len(data)*2))
			if err != nil {
				return err
			}
			if err := setClipboardBytes(cfUnicodetext, h); err != nil {
				return err
			}
		case ItemImage:
			if pngFormat == 0 {
				return errors.New("RegisterClipboardFormatW(PNG) failed")
			}
			h, err := allocBytes(item.Data)
			if err != nil {
				return err
			}
			if err := setClipboardBytes(pngFormat, h); err != nil {
				return err
			}
		case ItemFile:
			// All file items share one CF_HDROP entry; setting it per item
			// would leave only the last path on the clipboard.
		}
	}
	if len(filePaths) > 0 {
		data, err := makeHDrop(filePaths)
		if err != nil {
			return err
		}
		h, err := allocBytes(data)
		if err != nil {
			return err
		}
		if err := setClipboardBytes(cfHDrop, h); err != nil {
			return err
		}
	}
	for _, dir := range retainedClipboardDirs {
		os.RemoveAll(dir)
	}
	retainedClipboardDirs = tempDirs
	committed = true
	return nil
}
