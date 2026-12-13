# rdesktop

[![rdesktop](https://github.com/lwch/rdesktop/actions/workflows/build.yml/badge.svg)](https://github.com/lwch/rdesktop/actions/workflows/build.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/lwch/rdesktop.svg)](https://pkg.go.dev/github.com/lwch/rdesktop)
[![Go Report Card](https://goreportcard.com/badge/github.com/lwch/rdesktop)](https://goreportcard.com/report/github.com/lwch/rdesktop)
[![go-mod](https://img.shields.io/github/go-mod/go-version/lwch/rdesktop)](https://github.com/lwch/rdesktop)
[![license](https://img.shields.io/github/license/lwch/rdesktop)](https://opensource.org/licenses/MIT)

golang desktop controller library

- [x] screenshot
- [x] keyboard/mouse events
- [x] scroll events
- [x] clipboard get/set(text, PNG images and single files)

supported system

- [x] linux(x11)
- [x] windows
- [x] macos

## screenshot

    cli, _ := rdesktop.New()
    cli.ShowCursor(true) // show the cursor image
    img, err := cli.Screenshot()
    // use of img

## mouse

    cli, _ := rdesktop.New()
    cli.MouseMove(100, 100) // move mouse to 100,100
    cli.ToggleMouse(rdesktop.MouseLeft, true) // mouse left button press down
    cli.ToggleMouse(rdesktop.MouseLeft, false) // mouse left button press up
    cli.Scroll(0, -100) // scroll down 100 pixel

## keyboard

    cli, _ := rdesktop.New()
    cli.ToggleKey("control", true) // press down ctrl
    cli.ToggleKey("a", true) // press down a
    cli.ToggleKey("control", false) // press up ctrl
    cli.ToggleKey("a", false) // press up a

## clipboard

    cli, _ := rdesktop.New()
    cli.ClipboardSet("hello") // set "hello" text to clipboard
    data, _ := cli.ClipboardGet() // get clipboard data

### Multiple formats

```go
items := []clipboard.Item{
    {Type: clipboard.ItemText, Data: []byte("hello")},
    {Type: clipboard.ItemImage, Data: pngBytes},
    {Type: clipboard.ItemFile, Name: "report.pdf", Data: pdfBytes},
}
err := cli.ClipboardWriteAll(items)
items, err = cli.ClipboardReadAll()
```

`clipboard.Item` has `Type`, `MIME`, `Name` and `Data` fields. Text is
UTF-8 (`text/plain`), images must be PNG (`image/png`), and file `Name` is a
base filename while `Data` contains the file bytes. Native file reads are
limited to 16 MiB (`MaxFileSize`) to avoid unbounded memory use. `ReadAll` returns
`ErrNoContent` if none of these formats is available; `WriteAll` rejects an
empty list and invalid items before changing the clipboard.

Platform details:

- Windows publishes `CF_UNICODETEXT`, registered `PNG`, and `CF_HDROP`. PNG
  reads also accept `CF_DIB` (1/4/8/24/32-bit uncompressed or bitfields DIB).
- macOS uses `NSPasteboardTypeString`, `NSPasteboardTypePNG`, and
  `NSFilenamesPboardType` through CGO/AppKit.
- Linux reads `UTF8_STRING`, `image/png`, and `text/uri-list` with xclip or
  xsel under one overall three-second timeout. Writes use an in-process X11
  selection owner so all targets remain available together and no xsel
  process can block indefinitely.

File pasteboard entries refer to local paths, not inline file bytes. Writes
therefore materialize `Data` in a private `rdesktop-clipboard-*` temporary
directory and retain it on success so later pastes work; these directories
are not deleted automatically. On Windows/macOS the original base filename
is preserved. Linux X11 authentication is limited to the local user's X11
socket (or an already accessible TCP display without Xauthority). macOS
cross-compilation of the native backend requires a macOS SDK and CGO.

## cursor image

    cli, _ := rdesktop.New()
    img, err := cli.GetCursor()
    // use of img