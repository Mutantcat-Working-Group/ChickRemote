// code from https://github.com/go-vgo/robotgo/blob/master/clipboard/clipboard_unix.go

package clipboard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	xsel  = "xsel"
	xclip = "xclip"
)

var (
	copyArgs, pasteArgs []string

	xselCopyArgs  = []string{xsel, "--input", "--clipboard"}
	xselPasteArgs = []string{xsel, "--output", "--clipboard", "--target"}

	xclipCopyArgs  = []string{xclip, "-in", "-selection", "clipboard"}
	xclipPasteArgs = []string{xclip, "-out", "-selection", "clipboard", "-target"}
)

func init() {
	if _, err := exec.LookPath(xclip); err == nil {
		copyArgs = xclipCopyArgs
		pasteArgs = xclipPasteArgs
		return
	}
	if _, err := exec.LookPath(xsel); err == nil {
		copyArgs = xselCopyArgs
		pasteArgs = xselPasteArgs
		return
	}
	Unsupported = true
}

// Set sets text on the clipboard. Unlike the old xsel implementation it uses a
// background X11 selection owner and cannot block while the selection is held.
func Set(text string) error {
	return WriteAll([]Item{{Type: ItemText, Data: []byte(text)}})
}

// Get gets clipboard text. It preserves the original text-only API.
func Get() (string, error) {
	if Unsupported {
		return "", ErrUnsupport
	}
	clipboardMu.Lock()
	defer clipboardMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), clipboardTimeout)
	defer cancel()
	data, err := readTargetContext(ctx, "UTF8_STRING")
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func readTargetContext(ctx context.Context, target string) ([]byte, error) {
	args := append(append([]string(nil), pasteArgs...), target)
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("clipboard read %s: %w", target, ctx.Err())
		}
		return nil, fmt.Errorf("clipboard read %s: %w: %s", target, err, strings.TrimSpace(stderr.String()))
	}
	return data, nil
}

func readAll() ([]Item, error) {
	ctx, cancel := context.WithTimeout(context.Background(), clipboardTimeout)
	defer cancel()
	var items []Item
	var lastErr error
	if data, err := readTargetContext(ctx, "UTF8_STRING"); err == nil {
		items = append(items, Item{Type: ItemText, MIME: "text/plain", Data: data})
	} else {
		lastErr = err
	}
	if data, err := readTargetContext(ctx, "image/png"); err == nil {
		items = append(items, Item{Type: ItemImage, MIME: "image/png", Data: data})
	} else {
		lastErr = err
	}
	if data, err := readTargetContext(ctx, "text/uri-list"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			u, err := url.Parse(line)
			if err != nil || u.Scheme != "file" || (u.Host != "" && u.Host != "localhost") {
				if err == nil {
					err = errors.New("not a local file URI")
				}
				return nil, fmt.Errorf("invalid clipboard file URI %q: %w", line, err)
			}
			path := u.Path // URL.Parse has already percent-decoded Path.
			content, err := readClipboardFile(path)
			if err != nil {
				return nil, fmt.Errorf("read clipboard file %q: %w", path, err)
			}
			items = append(items, Item{Type: ItemFile, MIME: "application/octet-stream", Name: filepath.Base(path), Data: content})
		}
	} else {
		lastErr = err
	}
	if len(items) == 0 {
		if lastErr != nil {
			return nil, fmt.Errorf("%w: %v", ErrNoContent, lastErr)
		}
		return nil, ErrNoContent
	}
	return items, nil
}

func writeAll(items []Item) error {
	// xclip/xsel cannot publish several distinct MIME targets in one process.
	// A native X11 owner advertises all targets simultaneously; xclip/xsel are
	// still used for reads. This also avoids xsel's blocking Set behavior.
	representations := make(map[string][]byte)
	var tempDirs []string
	for _, item := range items {
		switch item.Type {
		case ItemText:
			representations["UTF8_STRING"] = append([]byte(nil), item.Data...)
			representations["text/plain;charset=utf-8"] = append([]byte(nil), item.Data...)
			representations["text/plain"] = append([]byte(nil), item.Data...)
		case ItemImage:
			representations["image/png"] = append([]byte(nil), item.Data...)
		case ItemFile:
			dir, err := os.MkdirTemp("", "rdesktop-clipboard-")
			if err != nil {
				for _, created := range tempDirs {
					os.RemoveAll(created)
				}
				return fmt.Errorf("create clipboard file directory: %w", err)
			}
			tempDirs = append(tempDirs, dir)
			path := filepath.Join(dir, item.Name)
			if err := os.WriteFile(path, item.Data, 0600); err != nil {
				for _, created := range tempDirs {
					os.RemoveAll(created)
				}
				return fmt.Errorf("write clipboard file %q: %w", item.Name, err)
			}
			u := url.URL{Scheme: "file", Path: path}
			line := u.String() + "\n"
			representations["text/uri-list"] = append(representations["text/uri-list"], []byte(line)...)
		}
	}
	owner, err := newXSelectionOwner(representations, tempDirs)
	if err != nil {
		for _, dir := range tempDirs {
			os.RemoveAll(dir)
		}
		return err
	}
	if currentSelection != nil {
		currentSelection.close()
	}
	currentSelection = owner
	return nil
}

var currentSelection *xSelectionOwner
