# Desktop TLS auto-detection design

Date: 2026-12-15

## Goal

Add a desktop connection mode that automatically selects plaintext or TLS from the relay's actual first application bytes, while preserving strict certificate verification and backward compatibility for existing desktop and CLI configuration.

## Decisions

- Desktop offers three modes: `auto`, `tls`, and `plain`.
- New desktop installations default to `auto`.
- Existing `tls: true` and `tls: false` settings migrate to forced TLS and forced plaintext respectively.
- Auto-detection happens in the Go sidecar on the real TCP connection, not in a separate desktop preflight connection.
- Auto-detection never falls back to plaintext after a TLS handshake or certificate failure.
- The relay listener is unchanged.

## Connection algorithm

The Go client gains `ssl.mode` with values `auto`, `tls`, and `plain`.

1. Dial the relay once using the existing connection timeout.
2. For `plain`, use the raw TCP connection.
3. For `tls`, use the existing TLS path.
4. For `auto`:
   - Set a two-second read deadline and read the first six bytes, which are the ChickRemote plaintext frame header.
   - If a valid plaintext frame header arrives, select plaintext and preserve the consumed bytes with a buffered connection wrapper before the normal challenge-response handshake.
   - A valid plaintext header has a nonzero payload length and is not a TLS record type. A partial header or invalid header is rejected; it is not treated as a TLS probe timeout.
   - If the read times out before any bytes arrive, clear the deadline and attempt a TLS handshake on the same connection.
   - TLS uses system roots and SNI, with `InsecureSkipVerify` controlled only by the existing CLI `ssl.insecure` option. Desktop always writes `insecure: false`.
   - A successful TLS handshake selects TLS.
   - A certificate error, hostname mismatch, TLS alert, timeout, or any other TLS handshake error is returned to the user. It is never retried as plaintext.
   - Data that is neither a valid plaintext frame header nor TLS is rejected as an unsupported protocol.
5. Log the detected transport as `detected transport: plaintext` or `detected transport: tls`.

Only the no-data timeout path attempts TLS. This avoids an automatic downgrade after observing non-TLS bytes or after TLS certificate failure.

## Configuration compatibility

### Go YAML

```yaml
ssl:
  mode: auto
```

- `mode: auto`, `mode: tls`, and `mode: plain` are valid.
- When `mode` is absent, the existing `ssl.enabled` boolean retains its current behavior.
- When `mode` is present, it takes precedence over `ssl.enabled`.
- An unknown mode is a configuration error.
- Existing `ssl.insecure` behavior is unchanged; desktop always sets it to `false`.

### Desktop settings JSON

The existing `tls` field becomes a backward-compatible enum:

```json
"tls": "auto"
```

- New installs use `"auto"`.
- Existing JSON booleans remain accepted: `true` maps to `"tls"`, `false` maps to `"plain"`.
- Saving settings serializes the selected mode as `"auto"`, `"tls"`, or `"plain"`.
- No second `tls_mode` field is introduced.
- The desktop engine configuration emits both the legacy `ssl.enabled` value and the new `ssl.mode`; the sidecar treats `mode` as authoritative.

## Desktop UI

Replace the TLS checkbox with a select labelled `TLS 模式` / `TLS mode`:

- `auto`: 自动判断 / Auto-detect
- `tls`: 强制 TLS / Force TLS
- `plain`: 强制明文 / Force plaintext

The selected mode is saved before starting the client. There is no UI option to skip certificate verification.

## Error handling and logging

- Connection and TLS errors continue to appear in the existing engine log panel.
- Auto mode logs the detected transport.
- Certificate and hostname failures remain errors; the app does not silently downgrade.
- A delayed plaintext challenge that exceeds the two-second probe window follows the TLS path and reports the resulting handshake error rather than guessing plaintext.
- Existing forced TLS and forced plaintext behavior is unchanged.

## Testing

### Go configuration tests

- Missing `mode` with `enabled: true` selects forced TLS.
- Missing `mode` with `enabled: false` selects forced plaintext.
- Explicit `auto`, `tls`, and `plain` values select the expected mode.
- Explicit mode overrides a conflicting legacy `enabled` value.
- Invalid mode values are rejected.

### Go connection tests

- Auto mode recognizes a plaintext challenge, preserves the consumed frame header, and completes the handshake.
- Auto mode recognizes a TLS listener.
- Auto mode rejects an untrusted TLS certificate and does not open a plaintext fallback connection.
- Auto mode rejects an invalid first packet.
- Forced TLS and forced plaintext retain their existing behavior.
- The TLS handshake deadline test remains valid.

### Desktop tests

- Default settings select `auto`.
- Legacy `tls: true` and `tls: false` deserialize to forced modes.
- New string modes round-trip through settings JSON.
- Generated engine configuration contains the expected `ssl.mode` and `ssl.insecure: false`.
- Existing dashboard and validation tests continue to pass.

### Verification commands

- `go test ./... -count=1 -timeout 120s`
- `go test ./clipboard ./keycode -count=1 -timeout 120s` in `third_party/rdesktop`
- `npm test` and `npm run build` in `desktop`
- `cargo test --locked --lib` and `cargo fmt --check` in `desktop/src-tauri`

## Documentation

Update:

- `docs/startup.md` with `ssl.mode`, auto-detection behavior, and the no-downgrade rule.
- `docs/desktop.md` with the three desktop modes and legacy boolean migration.
- CLI sample configuration comments with an auto-mode example while keeping the examples explicitly plaintext.
- `CHANGELOG.md` under the next version section.

Version bump and Release publication are separate follow-up work after implementation and verification.
