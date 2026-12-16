package conn

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"

	"org.mutantcat.chickreomte/code/client/global"
)

const plaintextProbeTimeout = 2 * time.Second

type bufferedConn struct {
	net.Conn
	reader io.Reader
}

func (c *bufferedConn) Read(p []byte) (int, error) { return c.reader.Read(p) }

// dialAuto selects the relay transport from the first bytes of the real
// connection. A plaintext relay sends its challenge immediately; a TLS relay
// waits for a ClientHello. Only the no-data timeout path attempts TLS, so a
// certificate or TLS handshake failure can never silently downgrade to plain.
func dialAuto(ctx context.Context, dialer *net.Dialer, server string, insecure bool) (net.Conn, global.SSLMode, error) {
	raw, err := dialer.DialContext(ctx, "tcp", server)
	if err != nil {
		return nil, "", err
	}
	reader := bufio.NewReader(raw)
	probeDeadline := time.Now().Add(plaintextProbeTimeout)
	if deadline, ok := ctx.Deadline(); ok && deadline.Before(probeDeadline) {
		probeDeadline = deadline
	}
	if err := raw.SetReadDeadline(probeDeadline); err != nil {
		raw.Close()
		return nil, "", err
	}
	var header [6]byte
	n, readErr := io.ReadFull(reader, header[:])
	if readErr == nil {
		size := binary.BigEndian.Uint16(header[:2])
		if size == 0 || header[0] == 0x14 || header[0] == 0x15 || header[0] == 0x16 || header[0] == 0x17 {
			raw.Close()
			return nil, "", errors.New("unsupported relay protocol")
		}
		if err := raw.SetReadDeadline(time.Time{}); err != nil {
			raw.Close()
			return nil, "", err
		}
		return &bufferedConn{
			Conn:   raw,
			reader: io.MultiReader(bytes.NewReader(header[:]), reader),
		}, global.SSLPlain, nil
	}
	var netErr net.Error
	if n != 0 || !errors.As(readErr, &netErr) || !netErr.Timeout() {
		raw.Close()
		return nil, "", fmt.Errorf("read relay greeting: %w", readErr)
	}
	if err := raw.SetReadDeadline(time.Time{}); err != nil {
		raw.Close()
		return nil, "", err
	}
	tlsConfig := &tls.Config{
		InsecureSkipVerify: insecure,
		MinVersion:         tls.VersionTLS12,
	}
	if !insecure {
		host, _, err := net.SplitHostPort(server)
		if err != nil {
			raw.Close()
			return nil, "", err
		}
		tlsConfig.ServerName = host
	}
	tlsConn := tls.Client(raw, tlsConfig)
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		raw.Close()
		return nil, "", fmt.Errorf("TLS handshake failed: %w", err)
	}
	return tlsConn, global.SSLTLS, nil
}
