// Package clipboard provides native clipboard access for text, PNG images and files.
package clipboard

import (
	"bytes"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// ItemText identifies UTF-8 text. Its MIME type is text/plain.
	ItemText = "text"
	// ItemImage identifies PNG-encoded image data. Its MIME type is image/png.
	ItemImage = "image"
	// ItemFile identifies one local file. Data contains the file bytes.
	ItemFile = "file"
	// MaxFileSize bounds native file reads to the VNC transfer limit.
	MaxFileSize = 16 * 1024 * 1024
)

const clipboardTimeout = 3 * time.Second

var (
	// Unsupported reports whether the current platform has no usable backend.
	Unsupported bool
	// ErrUnsupport indicates that the current platform has no usable backend.
	ErrUnsupport = errors.New("unsupported")
	// ErrNoContent indicates that the clipboard contains none of the supported formats.
	ErrNoContent = errors.New("clipboard contains no supported content")
	// ErrEmptyItems indicates that WriteAll was called without any items.
	ErrEmptyItems = errors.New("clipboard item list is empty")
)

// Item is one clipboard representation. Type is one of ItemText, ItemImage or
// ItemFile. Text and images are read as UTF-8 and PNG respectively. A file's
// Name is its base filename and Data contains its bytes; MIME may be empty.
type Item struct {
	Type string
	MIME string
	Name string
	Data []byte
}

// Native clipboard calls are serialized because clipboard access is global and
// some backends transfer ownership of the system selection.
var clipboardMu sync.Mutex

// ReadAll reads all supported representations from the system clipboard.
// Text is returned before images, and files are returned in clipboard order.
// ErrNoContent is returned when none of the supported representations exist.
func ReadAll() ([]Item, error) {
	if Unsupported {
		return nil, ErrUnsupport
	}
	clipboardMu.Lock()
	defer clipboardMu.Unlock()
	return readAll()
}

// WriteAll replaces the system clipboard contents with all supported
// representations in items. Validation is completed before the clipboard is
// modified. File contents are read before modifying the clipboard as well.
func WriteAll(items []Item) error {
	if len(items) == 0 {
		return ErrEmptyItems
	}
	if Unsupported {
		return ErrUnsupport
	}
	items = append([]Item(nil), items...)
	if err := validateItems(items); err != nil {
		return err
	}
	clipboardMu.Lock()
	defer clipboardMu.Unlock()
	return writeAll(items)
}

func readClipboardFile(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxFileSize {
		return nil, fmt.Errorf("clipboard file exceeds %d bytes", MaxFileSize)
	}
	return data, nil
}

func validateItems(items []Item) error {
	for i := range items {
		item := &items[i]
		switch item.Type {
		case ItemText:
			item.MIME = "text/plain"
			if strings.IndexByte(string(item.Data), 0) >= 0 {
				return fmt.Errorf("clipboard item %d: text cannot contain NUL", i)
			}
			if !utf8.Valid(item.Data) {
				return fmt.Errorf("clipboard item %d: text is not valid UTF-8", i)
			}
		case ItemImage:
			item.MIME = "image/png"
			if _, err := png.DecodeConfig(bytes.NewReader(item.Data)); err != nil {
				return fmt.Errorf("clipboard item %d: invalid PNG data: %w", i, err)
			}
		case ItemFile:
			if item.Name == "" || item.Name == "." || item.Name == ".." || strings.ContainsAny(item.Name, `/\:`) {
				return fmt.Errorf("clipboard item %d: invalid file name %q", i, item.Name)
			}
			if item.MIME == "" {
				item.MIME = "application/octet-stream"
			}
		default:
			return fmt.Errorf("clipboard item %d: unsupported type %q", i, item.Type)
		}
	}
	return nil
}
