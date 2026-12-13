package clipboard

// This test exercises all three representations through the actual native
// backend. It is intentionally separate from the pure conversion/protocol tests.

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestNativeReadAllWriteAll(t *testing.T) {
	if os.Getenv("RDESKTOP_NATIVE_CLIPBOARD_TEST") != "1" {
		t.Skip("set RDESKTOP_NATIVE_CLIPBOARD_TEST=1 to exercise and temporarily replace the system clipboard")
	}
	if runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" {
		t.Skip("Linux native clipboard test requires DISPLAY")
	}
	if Unsupported {
		t.Skip("clipboard backend is unavailable")
	}
	original, originalErr := ReadAll()
	fileDir := t.TempDir()
	filePath := filepath.Join(fileDir, "hello.txt")
	if err := os.WriteFile(filePath, []byte("file contents"), 0600); err != nil {
		t.Fatal(err)
	}
	items := []Item{
		{Type: ItemText, Data: []byte("hello 世界")},
		{Type: ItemImage, Data: testPNG(t)},
		{Type: ItemFile, Name: "hello.txt", Data: []byte("file contents")},
	}
	if err := WriteAll(items); err != nil {
		t.Fatal(err)
	}
	got, err := ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		// File representations use temporary paths on all platforms and cannot
		// be restored byte-for-byte through the public API. Restore text/image
		// when possible; otherwise leave a harmless text marker.
		if originalErr == nil && len(original) > 0 {
			_ = WriteAll(original)
		} else {
			_ = Set("")
		}
	}()
	if len(got) != 3 {
		t.Fatalf("got %d items, want 3: %+v", len(got), got)
	}
	if got[0].Type != ItemText || got[0].MIME != "text/plain" || !bytes.Equal(got[0].Data, items[0].Data) {
		t.Fatalf("unexpected text item: %+v", got[0])
	}
	if got[1].Type != ItemImage || got[1].MIME != "image/png" || !bytes.Equal(got[1].Data, items[1].Data) {
		t.Fatalf("unexpected image item: %+v", got[1])
	}
	if got[2].Type != ItemFile || got[2].Name != "hello.txt" || !bytes.Equal(got[2].Data, items[2].Data) {
		t.Fatalf("unexpected file item: %+v", got[2])
	}
	if reflect.DeepEqual(got, original) {
		t.Fatal("clipboard was not replaced")
	}
}
