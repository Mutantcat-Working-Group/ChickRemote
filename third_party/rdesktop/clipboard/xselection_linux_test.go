package clipboard

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"testing"
)

func readX11Request(r io.Reader) ([]byte, error) {
	header := make([]byte, 4)
	if _, err := io.ReadFull(r, header); err != nil {
		return nil, err
	}
	length := int(binary.BigEndian.Uint16(header[2:4])) * 4
	if length < 4 || length > 16<<20 {
		return nil, fmt.Errorf("invalid X11 request length %d", length)
	}
	req := make([]byte, length)
	copy(req, header)
	if length > 4 {
		if _, err := io.ReadFull(r, req[4:]); err != nil {
			return nil, err
		}
	}
	return req, nil
}

func TestX11HandshakeParsesRootAndResourceBase(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	owner := &xSelectionOwner{conn: client}
	done := make(chan error, 1)
	go func() {
		req := make([]byte, 12)
		if _, err := io.ReadFull(server, req); err != nil {
			done <- err
			return
		}
		rest := make([]byte, 80)
		binary.LittleEndian.PutUint32(rest[4:8], 0x200000)  // resource base
		binary.LittleEndian.PutUint32(rest[8:12], 0x1fffff) // resource mask
		binary.LittleEndian.PutUint16(rest[18:20], 65535)   // max request length
		binary.LittleEndian.PutUint32(rest[32:36], 42)      // root window
		rest[32+38] = 24                                    // root depth
		header := make([]byte, 8)
		header[0] = 1
		binary.LittleEndian.PutUint16(header[2:4], 11)
		binary.LittleEndian.PutUint16(header[6:8], uint16(len(rest)/4))
		_, err := server.Write(append(header, rest...))
		done <- err
	}()
	if err := owner.handshake(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if owner.root != 42 || owner.rootDepth != 24 || owner.nextID != 0x200000 || owner.idMask != 0x1fffff || owner.maxRequest != 65535 {
		t.Fatalf("unexpected setup: %+v", owner)
	}
}

func TestX11INCRStartsOnPropertyDelete(t *testing.T) {
	server, client := net.Pipe()
	owner := &xSelectionOwner{
		conn: client, selection: 10,
		names: map[string]uint32{"ATOM": 13, "INCR": 15, "RT_CLIPBOARD_TRANSFER": 12},
		atoms: map[uint32]string{14: "image/png"},
		incr: map[xIncrKey]*xIncrTransfer{
			{requestor: 99, property: 12}: {requestor: 99, property: 12, target: 14, data: []byte("abcdef"), chunk: 3},
		},
	}
	done := make(chan struct{})
	go func() {
		owner.serve()
		close(done)
	}()
	event := make([]byte, 32)
	event[0] = 28 // PropertyNotify
	event[1] = propertyDelete
	binary.BigEndian.PutUint32(event[8:12], 99)
	binary.BigEndian.PutUint32(event[12:16], 12)
	if _, err := server.Write(event); err != nil {
		t.Fatal(err)
	}
	property, err := readX11Request(server)
	if err != nil {
		t.Fatal(err)
	}
	if property[0] != 18 || binary.BigEndian.Uint32(property[8:12]) != 12 ||
		binary.BigEndian.Uint32(property[12:16]) != 14 || string(property[24:27]) != "abc" {
		t.Fatalf("invalid INCR chunk: %x", property)
	}
	if _, err := server.Write(event); err != nil {
		t.Fatal(err)
	}
	property, err = readX11Request(server)
	if err != nil {
		t.Fatal(err)
	}
	if string(property[24:27]) != "def" {
		t.Fatalf("invalid final INCR chunk: %x", property)
	}
	property, err = readX11Request(server)
	if err != nil {
		t.Fatal(err)
	}
	if property[0] != 18 || binary.BigEndian.Uint32(property[16:20]) != 0 {
		t.Fatalf("INCR transfer did not terminate: %x", property)
	}
	server.Close()
	<-done
}

func TestX11RequestForOtherSelectionIsRejected(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	owner := &xSelectionOwner{conn: client, selection: 10, targets: 11, names: map[string]uint32{"ATOM": 13}}
	done := make(chan struct{})
	go func() {
		req := make([]byte, 32)
		req[0] = 30
		binary.BigEndian.PutUint32(req[4:8], 99)
		binary.BigEndian.PutUint32(req[8:12], 12) // not our selection
		binary.BigEndian.PutUint32(req[12:16], 14)
		owner.handleRequest(req)
		close(done)
	}()
	notify, err := readX11Request(server)
	if err != nil {
		t.Fatal(err)
	}
	if notify[0] != 31 || binary.BigEndian.Uint32(notify[16:20]) != 0 {
		t.Fatalf("unexpected reply for foreign selection: %x", notify)
	}
	<-done
}

func TestX11SelectionRequestAdvertisesPNG(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	owner := &xSelectionOwner{
		conn: client, selection: 10, targets: 11,
		names:      map[string]uint32{"ATOM": 13, "TARGETS": 11, "PNG": 14, "image/png": 14, "RT_CLIPBOARD_TRANSFER": 12},
		atoms:      map[uint32]string{14: "image/png"},
		data:       map[string][]byte{"image/png": {0x89, 'P', 'N', 'G'}},
		maxRequest: 65535,
	}
	readDone := make(chan error, 1)
	go func() {
		property, err := readX11Request(server)
		if err != nil {
			readDone <- err
			return
		}
		if property[0] != 18 || binary.BigEndian.Uint32(property[12:16]) != 14 {
			readDone <- fmt.Errorf("invalid ChangeProperty: %x", property)
			return
		}
		notify, err := readX11Request(server)
		if err != nil {
			readDone <- err
			return
		}
		if notify[0] != 31 || binary.BigEndian.Uint32(notify[12:16]) != 14 || binary.BigEndian.Uint32(notify[16:20]) == 0 {
			readDone <- fmt.Errorf("invalid SelectionNotify: %x", notify)
			return
		}
		readDone <- nil
	}()
	req := make([]byte, 32)
	req[0] = 30
	binary.BigEndian.PutUint32(req[4:8], 99)   // requestor
	binary.BigEndian.PutUint32(req[8:12], 10)  // selection
	binary.BigEndian.PutUint32(req[12:16], 14) // image/png target
	owner.handleRequest(req)
	if err := <-readDone; err != nil {
		t.Fatal(err)
	}
}
