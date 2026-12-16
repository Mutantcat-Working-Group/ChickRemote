# Desktop TLS auto-detection implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add backward-compatible `auto` TLS detection to the Go sidecar and a three-state desktop TLS selector.

**Architecture:** The Go sidecar detects plaintext from the relay's first frame header on the real TCP connection; only a no-data timeout proceeds to TLS. Desktop settings accept legacy booleans and new string modes, then emit `ssl.mode` to the sidecar.

**Tech Stack:** Go, Rust/Tauri 2, TypeScript, serde, Go `crypto/tls`.

---

### Task 1: Add Go SSL mode configuration

**Files:**
- Modify: `code/client/global/conf.go`
- Modify: `code/client/global/conf_test.go`

- [ ] **Step 1: Extend configuration tests**

Add `SSLMode` expectations to `TestLoadConfTLSDefaultsAndExplicitDisable` and add invalid-mode coverage:

```go
func TestLoadConfSSLModeCompatibility(t *testing.T) {
	tests := []struct {
		name string
		ssl  string
		want SSLMode
	}{
		{name: "legacy enabled", ssl: "ssl:\n  enabled: true\n", want: SSLTLS},
		{name: "legacy disabled", ssl: "ssl:\n  enabled: false\n", want: SSLPlain},
		{name: "auto", ssl: "ssl:\n  mode: auto\n", want: SSLAuto},
		{name: "tls", ssl: "ssl:\n  mode: tls\n  enabled: false\n", want: SSLTLS},
		{name: "plain", ssl: "ssl:\n  mode: plain\n  enabled: true\n", want: SSLPlain},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "client.yaml")
			data := "id: test\nsecret: strong-test-secret\ndashboard:\n  enabled: false\n" + tt.ssl
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if got := LoadConf(path).SSLMode; got != tt.want {
				t.Fatalf("SSLMode = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLoadConfRejectsInvalidSSLMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "client.yaml")
	data := "id: test\nsecret: strong-test-secret\ndashboard:\n  enabled: false\nssl:\n  mode: sometimes\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("invalid SSL mode was accepted")
		}
	}()
	LoadConf(path)
}
```

- [ ] **Step 2: Run the tests and verify failure**

Run: `go test ./code/client/global -run 'TestLoadConfSSLModeCompatibility|TestLoadConfRejectsInvalidSSLMode' -count=1`

Expected: FAIL because `SSLMode` and its constants do not exist.

- [ ] **Step 3: Implement mode parsing**

In `code/client/global/conf.go`, add:

```go
type SSLMode string

const (
	SSLAuto  SSLMode = "auto"
	SSLTLS   SSLMode = "tls"
	SSLPlain SSLMode = "plain"
)
```

Add `SSLMode SSLMode` to `Configure`, add `Mode string` to the YAML `SSL` struct, and resolve it after decoding:

```go
mode := SSLMode(cfg.SSL.Mode)
if mode == "" {
	if cfg.SSL.Enabled {
		mode = SSLTLS
	} else {
		mode = SSLPlain
	}
}
switch mode {
case SSLAuto, SSLTLS, SSLPlain:
default:
	panic(fmt.Sprintf("unsupported ssl.mode: %q", cfg.SSL.Mode))
}
```

Set `SSLMode: mode` in the returned `Configure`.

- [ ] **Step 4: Run configuration tests**

Run: `go test ./code/client/global -count=1`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add code/client/global/conf.go code/client/global/conf_test.go
git commit -m "feat(client): add SSL mode configuration"
```

### Task 2: Implement auto transport detection

**Files:**
- Create: `code/client/conn/tls_auto.go`
- Modify: `code/client/conn/conn.go`
- Create: `code/client/conn/tls_auto_test.go`

- [ ] **Step 1: Add failing connection tests**

Create `code/client/conn/tls_auto_test.go` with a plaintext relay helper and tests for plaintext auto-detection, TLS auto-detection, certificate rejection, and invalid first packets:

```go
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
	return &global.Configure{ID: "client-1", Server: server, SSLMode: mode, SSLInsecure: insecure, Hasher: hash.New("handshake-secret", 60)}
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
			From: "server",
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

func TestConnectAutoDetectsPlaintext(t *testing.T) {
	server, wait := startPlaintextHandshake(t)
	defer wait()
	c := &Conn{cfg: testClientConfig(server, global.SSLAuto, false)}
	if err := c.connectWithTimeout(3 * time.Second); err != nil {
		t.Fatalf("auto plaintext connect: %v", err)
	}
	c.conn.Close()
}

func selfSignedCertificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{CommonName: "localhost"},
		NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames: []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func startTLSHandshake(t *testing.T, cert tls.Certificate) (string, func(), *atomic.Int32) {
	t.Helper()
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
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
			From: "server",
			Payload: &network.Msg_Hsp{Hsp: &network.HandshakePayload{
				Nonce: nonce, Protocol: network.HandshakeProtocol,
			}},
		}, time.Second); err != nil {
			done <- err
			return
		}
		msg, _, err := conn.ReadMessage(time.Second)
		if err == nil && (msg.GetXType() != network.Msg_handshake || msg.GetFrom() != "client-1") {
			err = errors.New("invalid TLS handshake response")
		}
		done <- err
	}()
	return listener.Addr().String(), func() {
		listener.Close()
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, net.ErrClosed) && !strings.Contains(err.Error(), "use of closed") && !strings.Contains(err.Error(), "tls:") {
				t.Errorf("TLS relay: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Error("TLS relay handshake timed out")
		}
	}, &accepted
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
```

- [ ] **Step 2: Run tests and verify failure**

Run: `go test ./code/client/conn -run 'TestConnectAuto' -count=1`

Expected: FAIL because auto detection is not implemented.

- [ ] **Step 3: Implement `tls_auto.go`**

```go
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

func dialAuto(ctx context.Context, dialer *net.Dialer, server string, insecure bool) (net.Conn, global.SSLMode, error) {
	raw, err := dialer.DialContext(ctx, "tcp", server)
	if err != nil {
		return nil, "", err
	}
	reader := bufio.NewReader(raw)
	if err := raw.SetReadDeadline(time.Now().Add(plaintextProbeTimeout)); err != nil {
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
		return &bufferedConn{Conn: raw, reader: io.MultiReader(bytes.NewReader(header[:]), reader)}, global.SSLPlain, nil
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
	tlsConfig := &tls.Config{InsecureSkipVerify: insecure, MinVersion: tls.VersionTLS12}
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
```

- [ ] **Step 4: Wire auto mode into `conn.go`**

Add a helper that preserves existing tests and callers using `UseSSL`:

```go
func (conn *Conn) sslMode() global.SSLMode {
	if conn.cfg.SSLMode != "" {
		return conn.cfg.SSLMode
	}
	if conn.cfg.UseSSL {
		return global.SSLTLS
	}
	return global.SSLPlain
}
```

Replace the `if conn.cfg.UseSSL { ... } else { ... }` block with:

```go
switch conn.sslMode() {
case global.SSLAuto:
	var mode global.SSLMode
	dial, mode, err = dialAuto(ctx, dialer, conn.cfg.Server, conn.cfg.SSLInsecure)
	if err == nil {
		logging.Info("detected transport: %s", mode)
	}
case global.SSLTLS:
	tlsConfig := &tls.Config{InsecureSkipVerify: conn.cfg.SSLInsecure}
	if conn.cfg.SSLInsecure {
		var rawConn net.Conn
		rawConn, err = dialer.DialContext(ctx, "tcp", conn.cfg.Server)
		if err == nil {
			tlsConn := tls.Client(rawConn, tlsConfig)
			if handshakeErr := tlsConn.HandshakeContext(ctx); handshakeErr != nil {
				rawConn.Close()
				err = handshakeErr
			} else {
				dial = tlsConn
			}
		}
	} else {
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: tlsConfig}
		dial, err = tlsDialer.DialContext(ctx, "tcp", conn.cfg.Server)
	}
default:
	dial, err = dialer.DialContext(ctx, "tcp", conn.cfg.Server)
}
```

- [ ] **Step 5: Run connection tests**

Run: `go test ./code/client/conn -count=1`

Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add code/client/conn/conn.go code/client/conn/tls_auto.go code/client/conn/tls_auto_test.go
git commit -m "feat(client): auto-detect relay TLS transport"
```

### Task 3: Add backward-compatible desktop TLS mode

**Files:**
- Modify: `desktop/src-tauri/src/config.rs`

- [ ] **Step 1: Replace desktop tests with mode-aware tests**

Update `valid()` to use `TlsMode::Tls`, and add:

```rust
#[test]
fn default_tls_mode_is_auto() {
	assert_eq!(Settings::default().tls, TlsMode::Auto);
}

#[test]
fn legacy_boolean_tls_values_migrate() {
	let tls: Settings = serde_json::from_value(json!({
		"id": "local", "server": "localhost:6154", "secret": "a sufficiently long secret",
		"target": "remote", "tls": true, "dashboard_port": 8080
	})).unwrap();
	assert_eq!(tls.tls, TlsMode::Tls);
	let plain: Settings = serde_json::from_value(json!({
		"id": "local", "server": "localhost:6154", "secret": "a sufficiently long secret",
		"target": "remote", "tls": false, "dashboard_port": 8080
	})).unwrap();
	assert_eq!(plain.tls, TlsMode::Plain);
}

#[test]
fn string_tls_modes_round_trip() {
	for mode in [TlsMode::Auto, TlsMode::Tls, TlsMode::Plain] {
		let mut settings = valid();
		settings.tls = mode;
		let value = serde_json::to_value(&settings).unwrap();
		assert_eq!(value["tls"], mode.as_str());
		let decoded: Settings = serde_json::from_value(value).unwrap();
		assert_eq!(decoded.tls, mode);
	}
}

#[test]
fn generated_config_contains_tls_mode() {
	let mut settings = valid();
	settings.tls = TlsMode::Auto;
	let value = settings.engine_config(std::path::Path::new("/tmp"));
	assert_eq!(value["ssl"]["mode"], "auto");
	assert_eq!(value["ssl"]["insecure"], false);
}
```

- [ ] **Step 2: Run Rust tests and verify failure**

Run from `desktop`: `cargo test --locked --lib --manifest-path src-tauri/Cargo.toml`

Expected: FAIL because `TlsMode` does not exist.

- [ ] **Step 3: Implement the enum and config serialization**

At the top of `desktop/src-tauri/src/config.rs`:

```rust
#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize)]
#[serde(rename_all = "lowercase")]
pub enum TlsMode {
	Auto,
	Tls,
	Plain,
}

impl Default for TlsMode {
	fn default() -> Self { Self::Auto }
}

impl TlsMode {
	pub fn as_str(self) -> &'static str {
		match self {
			Self::Auto => "auto",
			Self::Tls => "tls",
			Self::Plain => "plain",
		}
	}
}

impl<'de> Deserialize<'de> for TlsMode {
	fn deserialize<D>(deserializer: D) -> Result<Self, D::Error>
	where D: serde::Deserializer<'de> {
		#[derive(Deserialize)]
		#[serde(untagged)]
		enum Wire { Bool(bool), Mode(String) }
		match Wire::deserialize(deserializer)? {
			Wire::Bool(true) => Ok(Self::Tls),
			Wire::Bool(false) => Ok(Self::Plain),
			Wire::Mode(mode) => match mode.as_str() {
				"auto" => Ok(Self::Auto),
				"tls" => Ok(Self::Tls),
				"plain" => Ok(Self::Plain),
				_ => Err(serde::de::Error::custom(format!("unsupported TLS mode: {mode}"))),
			},
		}
	}
}
```

Change `Settings.tls` to `TlsMode`, default it to `TlsMode::Auto`, and update `engine_config`:

```rust
"ssl":{"enabled":self.tls != TlsMode::Plain,"insecure":false,"mode":self.tls.as_str()},
```

- [ ] **Step 4: Run Rust tests and formatting**

```bash
cargo fmt --manifest-path src-tauri/Cargo.toml
cargo test --locked --lib --manifest-path src-tauri/Cargo.toml
```

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add desktop/src-tauri/src/config.rs
git commit -m "feat(desktop): add backward-compatible TLS modes"
```

### Task 4: Replace the desktop checkbox with a three-state selector

**Files:**
- Modify: `desktop/src/main.ts`

- [ ] **Step 1: Update TypeScript settings and labels**

```ts
type TlsMode = 'auto' | 'tls' | 'plain';
type Settings = { id: string; server: string; secret: string; target: string; tls: TlsMode; dashboard_port: number; dashboard_token: string };
```

Add `tlsMode`, `auto`, `forceTls`, and `forcePlain` labels to both language dictionaries. Default settings use `tls: 'auto'`.

- [ ] **Step 2: Replace checkbox markup and form binding**

Replace:

```html
<label class="toggle"><input id="tls" type="checkbox"><span>${t.tls}</span></label>
```

with:

```html
<label>${t.tlsMode}<select id="tls"><option value="auto">${t.auto}</option><option value="tls">${t.forceTls}</option><option value="plain">${t.forcePlain}</option></select></label>
```

Replace checkbox binding with:

```ts
$<HTMLSelectElement>('#tls').value = settings.tls;
```

Replace `readForm()` TLS value with:

```ts
tls: $<HTMLSelectElement>('#tls').value as TlsMode
```

- [ ] **Step 3: Build frontend**

Run from `desktop`: `npm run build`

Expected: PASS.

- [ ] **Step 4: Commit**

```bash
git add desktop/src/main.ts
git commit -m "feat(desktop): add TLS mode selector"
```

### Task 5: Document auto mode and update examples

**Files:**
- Modify: `conf/local.yaml`
- Modify: `conf/remote.yaml`
- Modify: `docs/startup.md`
- Modify: `docs/desktop.md`
- Modify: `CHANGELOG.md`

- [ ] **Step 1: Add commented CLI example while keeping examples plaintext**

Under each `ssl` block add:

```yaml
  # mode: auto                # 自动判断明文/TLS；设置后优先于 enabled
```

- [ ] **Step 2: Update startup documentation**

Document:

```yaml
ssl:
  mode: auto
```

Explain that `auto` reads the first plaintext frame header, tries TLS only after a no-data timeout, uses system roots and SNI, and never falls back to plaintext after a TLS or certificate failure. Keep the existing `enabled` compatibility note.

- [ ] **Step 3: Update desktop documentation**

Document the three UI modes, the new `"auto"` default, and migration from `tls: true/false`. State that desktop certificate verification remains strict.

- [ ] **Step 4: Add changelog entry**

Add an `## Unreleased` section above `1.1.20261215` with:

```markdown
- 桌面端新增 TLS 自动判断模式，可在自动、强制 TLS 和强制明文之间切换；自动模式严格校验证书，TLS 失败不会降级为明文，并兼容旧布尔配置。
```

- [ ] **Step 5: Commit**

```bash
git add conf/local.yaml conf/remote.yaml docs/startup.md docs/desktop.md CHANGELOG.md
git commit -m "docs: document TLS auto-detection"
```

### Task 6: Full verification

- [ ] **Run Go tests**

```bash
go test ./... -count=1 -timeout 120s
(cd third_party/rdesktop && go test ./clipboard ./keycode -count=1 -timeout 120s)
```

Expected: PASS, except the known local macOS Screen Recording limitation if the full rdesktop suite is invoked; the scoped command above is the supported local command.

- [ ] **Run desktop tests and builds**

```bash
cd desktop
npm test
npm run build
cargo fmt --check --manifest-path src-tauri/Cargo.toml
cargo test --locked --lib --manifest-path src-tauri/Cargo.toml
```

Expected: PASS.

- [ ] **Review diff and commit any fixes**

Run: `git diff --check && git status --short`

Expected: clean working tree after all changes are committed.
