package conn

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"org.mutantcat.chickreomte/code/client/global"
	"org.mutantcat.chickreomte/code/hash"
	"org.mutantcat.chickreomte/code/network"
)

func testClientConfig(server string, mode global.SSLMode, insecure bool) *global.Configure {
	return &global.Configure{
		ID:          "client-1",
		Server:      server,
		SSLMode:     mode,
		SSLInsecure: insecure,
		Hasher:      hash.New("handshake-secret", 60),
	}
}

func startPlaintextHandshake(t *testing.T) (string, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		raw, err := listener.Accept()
		if err != nil {
			done <- err
			return
		}
		defer raw.Close()
		conn := network.NewConn(raw)
		defer conn.Close()
		nonce := []byte("0123456789abcdef0123456789abcdef")
		if err := conn.WriteMessage(&network.Msg{
			XType: network.Msg_handshake_challenge,
			From:  "server",
			Payload: &network.Msg_Hsp{Hsp: &network.HandshakePayload{
				Nonce: nonce, Protocol: network.HandshakeProtocol,
			}},
		}, time.Second); err != nil {
			done <- err
			return
		}
		msg, _, err := conn.ReadMessage(time.Second)
		if err == nil && (msg.GetXType() != network.Msg_handshake || msg.GetFrom() != "client-1") {
			err = errors.New("invalid handshake response")
		}
		done <- err
	}()
	return listener.Addr().String(), func() {
		listener.Close()
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, net.ErrClosed) {
				t.Errorf("relay: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Error("relay handshake timed out")
		}
	}
}

func selfSignedCertificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func startTLSHandshake(t *testing.T, cert tls.Certificate) (string, func(), *atomic.Int32) {
	t.Helper()
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	})
	if err != nil {
		t.Fatal(err)
	}
	var accepted atomic.Int32
	done := make(chan error, 1)
	go func() {
		raw, err := listener.Accept()
		if err != nil {
			done <- err
			return
		}
		accepted.Add(1)
		defer raw.Close()
		conn := network.NewConn(raw)
		defer conn.Close()
		nonce := []byte("0123456789abcdef0123456789abcdef")
		if err := conn.WriteMessage(&network.Msg{
			XType: network.Msg_handshake_challenge,
			From:  "server",
			Payload: &network.Msg_Hsp{Hsp: &network.HandshakePayload{
				Nonce: nonce, Protocol: network.HandshakeProtocol,
			}},
		}, 5*time.Second); err != nil {
			done <- err
			return
		}
		msg, _, err := conn.ReadMessage(2 * time.Second)
		if err == nil && (msg.GetXType() != network.Msg_handshake || msg.GetFrom() != "client-1") {
			err = errors.New("invalid TLS handshake response")
		}
		done <- err
	}()
	return listener.Addr().String(), func() {
		listener.Close()
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, net.ErrClosed) &&
				!strings.Contains(err.Error(), "use of closed") &&
				!strings.Contains(err.Error(), "tls:") {
				t.Errorf("TLS relay: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Error("TLS relay handshake timed out")
		}
	}, &accepted
}

func TestConnectAutoDetectsPlaintext(t *testing.T) {
	server, wait := startPlaintextHandshake(t)
	defer wait()
	c := &Conn{cfg: testClientConfig(server, global.SSLAuto, false)}
	if err := c.connectWithTimeout(3 * time.Second); err != nil {
		t.Fatalf("auto plaintext connect: %v", err)
	}
	c.conn.Close()
}

func TestConnectAutoDetectsTLS(t *testing.T) {
	server, wait, _ := startTLSHandshake(t, selfSignedCertificate(t))
	defer wait()
	c := &Conn{cfg: testClientConfig(server, global.SSLAuto, true)}
	if err := c.connectWithTimeout(3 * time.Second); err != nil {
		t.Fatalf("auto TLS connect: %v", err)
	}
	c.conn.Close()
}

func TestConnectAutoRejectsUntrustedCertificate(t *testing.T) {
	server, wait, accepted := startTLSHandshake(t, selfSignedCertificate(t))
	defer wait()
	c := &Conn{cfg: testClientConfig(server, global.SSLAuto, false)}
	err := c.connectWithTimeout(3 * time.Second)
	if err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("auto TLS error = %v, want certificate failure", err)
	}
	if accepted.Load() != 1 {
		t.Fatalf("accepted connections = %d, want one TLS attempt and no plaintext fallback", accepted.Load())
	}
}

func TestConnectAutoRejectsInvalidFirstPacket(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			conn.Write([]byte{0, 0, 0, 0, 0, 0})
			conn.Close()
		}
	}()
	c := &Conn{cfg: testClientConfig(listener.Addr().String(), global.SSLAuto, false)}
	if err := c.connectWithTimeout(time.Second); err == nil {
		t.Fatal("invalid first packet was accepted")
	}
}

func TestConnectAutoHonorsShortTimeout(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			accepted <- conn
		}
	}()
	c := &Conn{cfg: testClientConfig(listener.Addr().String(), global.SSLAuto, false)}
	start := time.Now()
	if err := c.connectWithTimeout(50 * time.Millisecond); err == nil {
		t.Fatal("stalled auto connect succeeded")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("auto connect ignored the caller timeout: %v", elapsed)
	}
	select {
	case conn := <-accepted:
		conn.Close()
	default:
	}
}
