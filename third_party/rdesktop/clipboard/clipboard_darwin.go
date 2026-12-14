package clipboard

/*
#cgo CFLAGS: -x objective-c -Werror=objc-method-access
#cgo LDFLAGS: -framework Cocoa
#include "clipboard_darwin.h"
#include <stdlib.h>
*/
import "C"
import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"
)

// retainedClipboardDirs are the temporary directories backing the paths that
// the current NSPasteboard file entry points at. They are replaced on the next
// successful write, when the old paths are no longer referenced.
var retainedClipboardDirs []string

func init() {
	C.clipboard_init()
}

// Set sets text on the clipboard. It preserves the original text-only API.
func Set(text string) error {
	return WriteAll([]Item{{Type: ItemText, Data: []byte(text)}})
}

// Get gets clipboard text. It preserves the original text-only API.
func Get() (string, error) {
	clipboardMu.Lock()
	defer clipboardMu.Unlock()
	str := C.get_clipboard_text()
	if str == nil {
		return "", ErrNoContent
	}
	return C.GoString(str), nil
}

func readAll() ([]Item, error) {
	var ptr *C.ClipboardItem
	count := C.clipboard_read_items(&ptr)
	if count < 0 {
		return nil, errors.New("failed to read NSPasteboard")
	}
	if count == 0 {
		return nil, ErrNoContent
	}
	defer C.clipboard_free_items(ptr, count)
	items := make([]Item, 0, int(count))
	for i := 0; i < int(count); i++ {
		native := (*C.ClipboardItem)(unsafe.Pointer(uintptr(unsafe.Pointer(ptr)) + uintptr(i)*unsafe.Sizeof(*ptr)))
		item := Item{Type: ItemText, MIME: C.GoString(native.mime)}
		path := ""
		if native.name != nil {
			path = C.GoString(native.name)
			item.Name = filepath.Base(path)
		}
		if native.data != nil && native.size > 0 {
			item.Data = C.GoBytes(native.data, C.int(native.size))
		}
		switch int(native.kind) {
		case C.CLIPBOARD_TEXT:
			item.Type = ItemText
		case C.CLIPBOARD_IMAGE:
			item.Type = ItemImage
		case C.CLIPBOARD_FILE:
			item.Type = ItemFile
			item.Data = nil
			if item.Name == "" {
				return nil, errors.New("NSPasteboard returned an empty file name")
			}
			// The pasteboard advertises paths, so load each file's bytes.
			content, err := readClipboardFile(path)
			if err != nil {
				return nil, fmt.Errorf("read clipboard file %q: %w", path, err)
			}
			item.Data = content
		}
		items = append(items, item)
	}
	return items, nil
}

func writeAll(items []Item) error {
	var text *C.char
	var image unsafe.Pointer
	imageSize := C.int(0)
	var fileNames []*C.char
	var tempDirs []string
	committed := false
	defer func() {
		if image != nil {
			C.free(image)
		}
		if text != nil {
			C.free(unsafe.Pointer(text))
		}
		for _, name := range fileNames {
			C.free(unsafe.Pointer(name))
		}
		if !committed {
			for _, dir := range tempDirs {
				os.RemoveAll(dir)
			}
		}
	}()
	for _, item := range items {
		switch item.Type {
		case ItemText:
			if len(item.Data) == 0 {
				text = C.CString("")
			} else {
				text = C.CString(string(item.Data))
			}
		case ItemImage:
			if len(item.Data) > 0 {
				image = C.CBytes(item.Data)
				imageSize = C.int(len(item.Data))
			}
		case ItemFile:
			// NSPasteboard file entries advertise local paths. Materialize the
			// supplied bytes in a private temporary directory and retain it on
			// success so a later paste still finds the file.
			dir, err := os.MkdirTemp("", "rdesktop-clipboard-")
			if err != nil {
				return fmt.Errorf("create clipboard file directory: %w", err)
			}
			tempDirs = append(tempDirs, dir)
			path := filepath.Join(dir, item.Name)
			if err := os.WriteFile(path, item.Data, 0600); err != nil {
				return fmt.Errorf("write clipboard file %q: %w", item.Name, err)
			}
			fileNames = append(fileNames, C.CString(path))
		}
	}
	if len(fileNames) > 0 {
		names := make([]*C.char, len(fileNames))
		copy(names, fileNames)
		if !C.clipboard_write_items(text, image, imageSize, &names[0], C.int(len(names))) {
			return errors.New("failed to write NSPasteboard")
		}
	} else if !C.clipboard_write_items(text, image, imageSize, nil, 0) {
		return errors.New("failed to write NSPasteboard")
	}
	for _, dir := range retainedClipboardDirs {
		os.RemoveAll(dir)
	}
	retainedClipboardDirs = tempDirs
	committed = true
	return nil
}
