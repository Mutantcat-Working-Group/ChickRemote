package clipboard

// This is a deliberately small X11 selection owner. xclip and xsel each own a
// single selection target; using either one repeatedly would replace the other
// representations instead of publishing text, PNG and file URIs together.
// Requests use only core X11 protocol opcodes and therefore need no CGO or
// third-party X11 library.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	atomClipboard  = "CLIPBOARD"
	atomTargets    = "TARGETS"
	atomIncr       = "INCR"
	atomProperty   = "RT_CLIPBOARD_TRANSFER"
	atomUTF8       = "UTF8_STRING"
	propertyDelete = 1
)

type xSelectionOwner struct {
	conn       net.Conn
	root       uint32
	rootDepth  byte
	nextID     uint32
	idMask     uint32
	window     uint32
	selection  uint32
	targets    uint32
	atoms      map[uint32]string
	names      map[string]uint32
	data       map[string][]byte
	maxRequest uint16
	tempDirs   []string
	incr       map[xIncrKey]*xIncrTransfer
	closeOnce  sync.Once
}

type xIncrKey struct {
	requestor uint32
	property  uint32
}

type xIncrTransfer struct {
	requestor uint32
	property  uint32
	target    uint32
	data      []byte
	offset    int
	chunk     int
}

func newXSelectionOwner(data map[string][]byte, tempDirs []string) (*xSelectionOwner, error) {
	conn, err := dialX11()
	if err != nil {
		return nil, fmt.Errorf("connect to X11 selection: %w", err)
	}
	owner := &xSelectionOwner{conn: conn, atoms: make(map[uint32]string), names: make(map[string]uint32), data: data, tempDirs: tempDirs, incr: make(map[xIncrKey]*xIncrTransfer)}
	// A stalled or malicious X server must not make clipboard writes block
	// forever. The deadline only covers setup; serving an owned selection has
	// no I/O deadline.
	if err := conn.SetDeadline(time.Now().Add(clipboardTimeout)); err != nil {
		conn.Close()
		return nil, err
	}
	if err := owner.handshake(); err != nil {
		conn.Close()
		return nil, err
	}
	cleanup := func() {
		conn.Close()
		for _, dir := range tempDirs {
			os.RemoveAll(dir)
		}
	}
	for _, name := range []string{"ATOM", atomClipboard, atomTargets, atomIncr, atomProperty, atomUTF8, "text/plain", "text/plain;charset=utf-8", "image/png", "text/uri-list"} {
		atom, err := owner.internAtom(name)
		if err != nil {
			cleanup()
			return nil, err
		}
		owner.names[name] = atom
		owner.atoms[atom] = name
	}
	owner.selection = owner.names[atomClipboard]
	owner.targets = owner.names[atomTargets]
	// CreateWindow: InputOnly (class 2), 1x1, on the root window.
	owner.window = owner.allocID()
	// CreateWindow fields: depth 1, window id 4, parent 8, geometry follows.
	req := make([]byte, 32)
	req[0] = 1
	req[1] = 0 // InputOnly windows must use depth zero.
	binary.BigEndian.PutUint32(req[4:8], owner.window)
	binary.BigEndian.PutUint32(req[8:12], uint32(owner.root))
	binary.BigEndian.PutUint16(req[16:18], 1)
	binary.BigEndian.PutUint16(req[18:20], 1)
	binary.BigEndian.PutUint16(req[20:22], 2)
	if err := writeXRequest(conn, req); err != nil {
		cleanup()
		return nil, err
	}
	// SetSelectionOwner(owner=4, selection=8, time=12).
	req = make([]byte, 12)
	req[0] = 22
	binary.BigEndian.PutUint32(req[4:8], owner.window)
	binary.BigEndian.PutUint32(req[8:12], owner.selection)
	if err := writeXRequest(conn, req); err != nil {
		cleanup()
		return nil, err
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		cleanup()
		return nil, err
	}
	go owner.serve()
	return owner, nil
}

func dialX11() (net.Conn, error) {
	display := os.Getenv("DISPLAY")
	if display == "" {
		return nil, errors.New("DISPLAY is not set")
	}
	parts := strings.Split(display, ":")
	if len(parts) != 2 {
		return nil, fmt.Errorf("unsupported DISPLAY %q", display)
	}
	screen := strings.SplitN(parts[1], ".", 2)[0]
	if _, err := strconv.Atoi(screen); err != nil {
		return nil, fmt.Errorf("invalid DISPLAY %q", display)
	}
	host := parts[0]
	if host == "" || host == "unix" || strings.HasPrefix(host, "/") {
		socket := host
		if socket == "" || socket == "unix" {
			socket = "/tmp/.X11-unix/X" + screen
		} else {
			socket = filepath.Join(socket, "X"+screen)
		}
		return net.DialTimeout("unix", socket, clipboardTimeout)
	}
	number, _ := strconv.Atoi(screen)
	return net.DialTimeout("tcp", fmt.Sprintf("%s:%d", host, 6000+number), clipboardTimeout)
}

func (o *xSelectionOwner) handshake() error {
	// Setup request: little-endian byte order, protocol 11.0.
	req := make([]byte, 12)
	req[0] = 'l'
	binary.LittleEndian.PutUint16(req[2:4], 11)
	if _, err := o.conn.Write(req); err != nil {
		return err
	}
	var first [8]byte
	if _, err := io.ReadFull(o.conn, first[:]); err != nil {
		return err
	}
	if first[0] != 1 {
		return fmt.Errorf("X11 setup failed (status %d)", first[0])
	}
	additional := binary.LittleEndian.Uint16(first[6:8])
	rest := make([]byte, int(additional)*4)
	if _, err := io.ReadFull(o.conn, rest); err != nil {
		return err
	}
	if len(rest) < 32 {
		return errors.New("short X11 setup reply")
	}
	o.nextID = binary.LittleEndian.Uint32(rest[4:8])
	o.idMask = binary.LittleEndian.Uint32(rest[8:12])
	vendorLen := int(binary.LittleEndian.Uint16(rest[16:18]))
	o.maxRequest = binary.LittleEndian.Uint16(rest[18:20])
	formats := int(rest[21])
	rootOffset := 32 + ((vendorLen + 3) &^ 3) + formats*8
	if rootOffset+40 > len(rest) {
		return errors.New("short X11 screen list")
	}
	root := rest[rootOffset:]
	o.root = binary.LittleEndian.Uint32(root[0:4])
	o.rootDepth = root[38]
	return nil
}

func (o *xSelectionOwner) allocID() uint32 {
	id := o.nextID
	o.nextID++
	if o.nextID > o.idMask {
		o.nextID = (o.idMask & ^uint32(0xff)) + 1
	}
	return id
}

func (o *xSelectionOwner) internAtom(name string) (uint32, error) {
	req := make([]byte, 8+((len(name)+3)&^3))
	req[0] = 16
	binary.BigEndian.PutUint16(req[2:4], uint16(len(req)/4))
	binary.BigEndian.PutUint16(req[4:6], uint16(len(name)))
	copy(req[8:], name)
	if err := writeXRequest(o.conn, req); err != nil {
		return 0, err
	}
	reply := make([]byte, 32)
	if _, err := io.ReadFull(o.conn, reply); err != nil {
		return 0, err
	}
	if reply[0] != 1 {
		return 0, fmt.Errorf("X11 InternAtom failed (status %d)", reply[0])
	}
	return binary.BigEndian.Uint32(reply[8:12]), nil
}

func writeXRequest(w io.Writer, req []byte) error {
	if len(req) < 4 || len(req)%4 != 0 {
		return errors.New("invalid X11 request size")
	}
	binary.BigEndian.PutUint16(req[2:4], uint16(len(req)/4))
	_, err := w.Write(req)
	return err
}

func (o *xSelectionOwner) serve() {
	defer o.close()
	defer func() {
		// A malformed X server reply must not take down the whole client.
		if recovered := recover(); recovered != nil {
			fmt.Fprintf(os.Stderr, "x11 selection server: %v\n", recovered)
		}
	}()
	header := make([]byte, 32)
	for {
		if _, err := io.ReadFull(o.conn, header); err != nil {
			return
		}
		size := len(header)
		if header[0] == 1 { // Reply: extra length is a 32-bit word count.
			extra := uint64(binary.BigEndian.Uint32(header[4:8])) * 4
			if extra > 16<<20 {
				return
			}
			size += int(extra)
		}
		body := make([]byte, size)
		copy(body, header)
		if size > len(header) {
			if _, err := io.ReadFull(o.conn, body[len(header):]); err != nil {
				return
			}
		}
		switch body[0] {
		case 30: // SelectionRequest
			o.handleRequest(body)
		case 29: // SelectionClear
			return
		case 28: // PropertyNotify
			key := xIncrKey{
				requestor: binary.BigEndian.Uint32(body[8:12]),
				property:  binary.BigEndian.Uint32(body[12:16]),
			}
			if body[1] == propertyDelete && o.incr[key] != nil {
				o.sendIncrChunk(key)
			}
		}
	}
}

func (o *xSelectionOwner) handleRequest(req []byte) {
	requestor := binary.BigEndian.Uint32(req[4:8])
	selection := binary.BigEndian.Uint32(req[8:12])
	target := binary.BigEndian.Uint32(req[12:16])
	property := binary.BigEndian.Uint32(req[16:20])
	if selection != o.selection {
		o.notify(requestor, target, 0)
		return
	}
	if property == 0 {
		property = target
	}
	if target == o.targets {
		atoms := []uint32{o.targets}
		for name := range o.data {
			if atom := o.names[name]; atom != 0 {
				atoms = append(atoms, atom)
			}
		}
		raw := make([]byte, len(atoms)*4)
		for i, atom := range atoms {
			binary.BigEndian.PutUint32(raw[i*4:], atom)
		}
		o.changeProperty(requestor, property, o.names["ATOM"], raw)
	} else {
		data, ok := o.data[o.atoms[target]]
		if !ok && target == o.names[atomUTF8] {
			data, ok = o.data[atomUTF8]
		}
		if !ok {
			o.notify(requestor, target, 0)
			return
		}
		max := int(o.maxRequest) * 4
		if max < 4096 {
			max = 4096
		}
		if len(data) > max {
			// Listen for the requester deleting each INCR property chunk.
			selectInput := make([]byte, 12)
			selectInput[0] = 2 // XSelectInput
			binary.BigEndian.PutUint32(selectInput[4:8], requestor)
			binary.BigEndian.PutUint32(selectInput[8:12], 1<<22) // PropertyChangeMask
			_ = writeXRequest(o.conn, selectInput)
			// INCR announces the total size as one format-32 property value.
			o.changeProperty(requestor, property, o.names[atomIncr], uint32Bytes(uint32(len(data))))
			if o.incr == nil {
				o.incr = make(map[xIncrKey]*xIncrTransfer)
			}
			key := xIncrKey{requestor: requestor, property: property}
			o.incr[key] = &xIncrTransfer{requestor: requestor, property: property, target: target, data: data, chunk: max / 2}
			o.notify(requestor, target, property)
			return
		}
		o.changeProperty(requestor, property, target, data)
	}
	o.notify(requestor, target, property)
}

func (o *xSelectionOwner) sendIncrChunk(key xIncrKey) {
	transfer := o.incr[key]
	if transfer == nil {
		return
	}
	end := transfer.offset + transfer.chunk
	if end >= len(transfer.data) {
		end = len(transfer.data)
	}
	o.changeProperty(transfer.requestor, transfer.property, transfer.target, transfer.data[transfer.offset:end])
	transfer.offset = end
	if end == len(transfer.data) {
		// ICCCM: a zero-length property marks the end of an INCR transfer.
		o.changeProperty(transfer.requestor, transfer.property, transfer.target, nil)
		delete(o.incr, key)
	}
}

func uint32Bytes(v uint32) []byte {
	data := make([]byte, 4)
	binary.BigEndian.PutUint32(data, v)
	return data
}

func (o *xSelectionOwner) changeProperty(window, property, kind uint32, data []byte) {
	req := make([]byte, 24+((len(data)+3)&^3))
	req[0] = 18 // ChangeProperty
	req[1] = 8
	binary.BigEndian.PutUint32(req[4:8], window)
	binary.BigEndian.PutUint32(req[8:12], property)
	binary.BigEndian.PutUint32(req[12:16], kind)
	binary.BigEndian.PutUint32(req[16:20], uint32(len(data)))
	if kind == o.names[atomIncr] || kind == o.names["ATOM"] {
		req[1] = 32
		binary.BigEndian.PutUint32(req[16:20], uint32(len(data)/4))
	}
	copy(req[24:], data)
	_ = writeXRequest(o.conn, req)
}

func (o *xSelectionOwner) notify(requestor, target, property uint32) {
	req := make([]byte, 32)
	req[0] = 31 // SelectionNotify
	binary.BigEndian.PutUint32(req[4:8], requestor)
	binary.BigEndian.PutUint32(req[8:12], o.selection)
	binary.BigEndian.PutUint32(req[12:16], target)
	binary.BigEndian.PutUint32(req[16:20], property)
	_ = writeXRequest(o.conn, req)
}

func (o *xSelectionOwner) close() {
	o.closeOnce.Do(func() {
		o.conn.Close()
		for _, dir := range o.tempDirs {
			os.RemoveAll(dir)
		}
	})
}
