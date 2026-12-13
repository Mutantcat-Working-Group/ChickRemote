package network

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
	"net"
	"sync"
	"time"

	"org.mutantcat.chickreomte/code/network/encoding"
	"org.mutantcat.chickreomte/code/network/encoding/proto"
)

var errTooLong = errors.New("transport: too long")
var errChecksum = errors.New("transport: invalid checksum")
var errTimeout = errors.New("transport: timeout")

// ErrIncompleteFrame means a read timed out after consuming part of a frame.
// Unlike a timeout before the first byte, this permanently desynchronizes the
// stream and must never be retried as if no bytes had been read.
var ErrIncompleteFrame = errors.New("transport: incomplete frame")

// Conn network connection
type writeItem struct {
	data     []byte
	deadline time.Time
	done     chan error
}

type Conn struct {
	c          net.Conn
	lockRead   sync.Mutex
	chWrite    chan writeItem
	codec      encoding.Codec
	compressor encoding.Compressor
	ctx        context.Context
	cancel     context.CancelFunc
	closeOnce  sync.Once
}

// NewConn create connection
func NewConn(c net.Conn) *Conn {
	ctx, cancel := context.WithCancel(context.Background())
	conn := &Conn{
		c:       c,
		chWrite: make(chan writeItem, 1024),
		codec:   proto.New(),
		ctx:     ctx,
		cancel:  cancel,
	}
	go conn.loopWrite()
	return conn
}

// SetCompressor set compressor
func (c *Conn) SetCompressor(cp encoding.Compressor) *Conn {
	c.compressor = cp
	return c
}

// SetCodec set codec
func (c *Conn) SetCodec(cc encoding.Codec) *Conn {
	c.codec = cc
	return c
}

// Close close connection
func (c *Conn) Close() {
	c.closeOnce.Do(func() {
		c.cancel()
		c.c.Close()
	})
}

type header struct {
	Size     uint16
	Checksum uint32
}

func (c *Conn) read(timeout time.Duration) ([]byte, error) {
	c.lockRead.Lock()
	defer c.lockRead.Unlock()
	c.c.SetReadDeadline(time.Now().Add(timeout))
	var rawHeader [6]byte
	n, err := io.ReadFull(c.c, rawHeader[:])
	if n == len(rawHeader) {
		err = nil
	}
	if err != nil {
		return nil, frameReadError(n, err)
	}
	hdr := header{
		Size:     binary.BigEndian.Uint16(rawHeader[:2]),
		Checksum: binary.BigEndian.Uint32(rawHeader[2:]),
	}
	buf := make([]byte, hdr.Size)
	n, err = io.ReadFull(c.c, buf)
	if n == len(buf) {
		err = nil
	}
	if err != nil {
		return nil, frameReadError(n, err)
	}
	if crc32.ChecksumIEEE(buf) != hdr.Checksum {
		return nil, errChecksum
	}
	return buf, nil
}

func frameReadError(n int, err error) error {
	if n > 0 {
		return fmt.Errorf("%w: %w", ErrIncompleteFrame, err)
	}
	return err
}

func (c *Conn) unserialize(data []byte) (*Msg, error) {
	if c.compressor != nil {
		dec, err := c.compressor.Decompress(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		defer dec.Close()
		var buffer bytes.Buffer
		_, err = io.Copy(&buffer, dec)
		if err != nil {
			return nil, err
		}
		data = buffer.Bytes()
	}
	var msg Msg
	err := c.codec.Unmarshal(data, &msg)
	if err != nil {
		return nil, err
	}
	return &msg, nil
}

// ReadMessage read message with timeout
func (c *Conn) ReadMessage(timeout time.Duration) (*Msg, uint16, error) {
	buf, err := c.read(timeout)
	if err != nil {
		return nil, 0, err
	}
	msg, err := c.unserialize(buf)
	if err != nil {
		return nil, 0, err
	}
	return msg, uint16(len(buf)), nil
}

func (c *Conn) serialize(msg *Msg) ([]byte, error) {
	data, err := c.codec.Marshal(msg)
	if err != nil {
		return nil, err
	}
	if c.compressor != nil {
		var buffer bytes.Buffer
		enc, err := c.compressor.Compress(&buffer)
		if err != nil {
			return nil, err
		}
		_, err = io.Copy(enc, bytes.NewReader(data))
		if err != nil {
			enc.Close()
			return nil, err
		}
		if err = enc.Close(); err != nil {
			return nil, err
		}
		return buffer.Bytes(), nil
	}
	return data, nil
}

func (c *Conn) write(data []byte, timeout time.Duration) error {
	if c.ctx.Err() != nil {
		return net.ErrClosed
	}
	if timeout <= 0 {
		return errTimeout
	}
	deadline := time.Now().Add(timeout)
	hdr := header{
		Size:     uint16(len(data)),
		Checksum: crc32.ChecksumIEEE(data),
	}
	var buffer bytes.Buffer
	err := binary.Write(&buffer, binary.BigEndian, hdr)
	if err != nil {
		return err
	}
	_, err = io.Copy(&buffer, bytes.NewReader(data))
	if err != nil {
		return err
	}
	item := writeItem{
		data:     buffer.Bytes(),
		deadline: deadline,
		done:     make(chan error, 1),
	}
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case c.chWrite <- item:
	case <-timer.C:
		return errTimeout
	case <-c.ctx.Done():
		return net.ErrClosed
	}
	select {
	case err := <-item.done:
		return err
	case <-timer.C:
		return errTimeout
	case <-c.ctx.Done():
		select {
		case err := <-item.done:
			return err
		default:
			return net.ErrClosed
		}
	}
}

// WriteMessage write message with timeout
func (c *Conn) WriteMessage(msg *Msg, timeout time.Duration) error {
	data, err := c.serialize(msg)
	if err != nil {
		return err
	}
	if len(data) > math.MaxUint16 {
		return errTooLong
	}
	return c.write(data, timeout)
}

// RemoteAddr get connection remote address
func (c *Conn) RemoteAddr() net.Addr {
	return c.c.RemoteAddr()
}

// LocalAddr get connection local address
func (c *Conn) LocalAddr() net.Addr {
	return c.c.LocalAddr()
}

func (c *Conn) loopWrite() {
	defer c.Close()
	for {
		select {
		case <-c.ctx.Done():
			return
		case item := <-c.chWrite:
			err := c.c.SetWriteDeadline(item.deadline)
			if err == nil {
				_, err = io.Copy(c.c, bytes.NewReader(item.data))
			}
			if err != nil {
				if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
					err = errTimeout
				}
				item.done <- err
				return
			}
			item.done <- nil
		}
	}
}
