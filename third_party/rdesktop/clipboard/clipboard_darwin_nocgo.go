//go:build darwin && !cgo

package clipboard

// Set preserves the text-only API when CGO/AppKit is unavailable.
func Set(string) error { return ErrUnsupport }

// Get preserves the text-only API when CGO/AppKit is unavailable.
func Get() (string, error) { return "", ErrUnsupport }

func readAll() ([]Item, error) { return nil, ErrUnsupport }

func writeAll([]Item) error { return ErrUnsupport }
