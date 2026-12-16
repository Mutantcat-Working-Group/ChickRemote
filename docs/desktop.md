# 桌面客户端 / Desktop Client

## 安装 / Installation

版本 / Version: `1.1.20261215`。标识符 / Identifier: `org.mutantcat.chickreomte`。

| 平台 / Platform | 文件 / File | 要求 / Requirements |
| --- | --- | --- |
| Windows x64 | NSIS `.exe` | Windows 10/11; offline WebView2 installer included |
| Windows ARM64 | NSIS `.exe` | Windows 11 ARM; native ARM64 client and desktop app |
| macOS Intel | `macos-x64.dmg` | macOS 14+ |
| macOS Apple Silicon | `macos-arm64.dmg` | macOS 14+ |
| Linux x64 | `.AppImage` | Ubuntu 22.04-compatible glibc, GTK/WebKit environment, FUSE 2; X11 for capture |
| Linux ARM64 | `.AppImage` | ARM64 GTK/WebKit environment, FUSE 2; pure-Go `CGO_ENABLED=0` sidecar and X11 capture |

Windows 双击安装程序，macOS 打开 DMG 并将应用拖入 Applications。
Linux 首次使用需 `chmod +x ChickReomte_*.AppImage`，再启动文件；无 FUSE 时可尝试 `--appimage-extract-and-run`。

Double-click the Windows installer. On macOS, open the DMG and drag the app to Applications.
On Linux, mark the AppImage executable first; `--appimage-extract-and-run` is an alternative when FUSE is unavailable.

macOS 的应用和 DMG 均为 ad-hoc 签名，不包含 Developer ID、Hardened Runtime 时间戳或 Apple 公证，不能保证免 Gatekeeper 提示。正式分发应配置 Apple Developer ID 证书、带时间戳的 `codesign`、`xcrun notarytool submit`/`stapler`，并在 CI 中安全注入证书与凭据。
Windows 未使用商业 Authenticode 证书，可能显示 SmartScreen。正式分发应使用受信任的代码签名证书并时间戳签名。不要全局关闭系统安全保护。

Both the macOS app and DMG are ad-hoc signed, without a Developer ID, hardened-runtime timestamp, or Apple notarization. Gatekeeper may require explicit approval. Production distribution should configure an Apple Developer ID certificate, timestamped `codesign`, `xcrun notarytool submit` / `stapler`, and securely injected CI credentials.
Windows is not Authenticode-signed and may show SmartScreen. Production distribution should use a trusted code-signing certificate with timestamping. Do not disable system-wide security protections.

## 连接 / Connection

先按[部署指南](startup.md)准备中继。各设备使用不同 ID、同一中继和强随机密钥。
TLS 提供“自动判断”“强制 TLS”和“强制明文”三种模式。新配置默认自动判断；目标 ID 留空表示不生成控制规则，填写目标 ID 会创建 VNC 规则。
保存并启动后，点击“远程桌面”即可在桌面 App 内打开会话面板；需要时也可点击“在浏览器打开”。桌面端会生成随机 `dashboard.token`，入口 URL 使用 `?token=...`，内嵌页面通过 token 查询参数和同源 cookie 携带认证。关闭窗口退出应用会停止其客户端；Unix 父进程被强杀时，独立看门狗也会清理 sidecar。请在退出前关闭远程 Shell 中自行启动的后台任务。

Deploy a relay using the [startup guide](startup.md). Use unique device IDs, the same relay, and a strong per-device secret.
TLS has three modes: auto-detect, force TLS, and force plaintext. New settings default to auto-detect; an empty target creates no control rule, while a target creates a VNC rule.
Save, start, and click “远程桌面” to open the session panel inside the desktop app; “在浏览器打开” remains available. The desktop generates a random `dashboard.token`, opens `?token=...`, and embedded pages authenticate with the token query parameter and a same-origin cookie. Exiting the desktop app stops its client; on Unix, a detached watchdog also cleans up the sidecar if the parent is killed. Stop any detached background tasks you started in remote shells before exiting.

无证书直连时，在界面选择“强制明文”，或把 `settings.json` 中的 `"tls"` 改为 `"plain"`；中继同时设置 `tls.enabled: false`。不要删除 `"tls"` 字段，桌面配置使用严格反序列化，字段缺失会读取失败。旧配置中的 `"tls": true` 和 `"tls": false` 仍可读取，分别迁移为 `"tls"` 和 `"plain"`。自动模式严格校验证书，TLS 握手或证书失败不会降级为明文；关闭 TLS 后客户端与中继之间是明文 TCP，跨不可信网络请改用受信任证书或 VPN。

For certificate-free plaintext, select “Force plaintext” or set `"tls": "plain"` in `settings.json`, and set `tls.enabled: false` on the relay. Do not delete the `"tls"` field: desktop settings are deserialized strictly and a missing field fails to load. Legacy `"tls": true` and `"tls": false` remain readable and migrate to `"tls"` and `"plain"`. Auto mode verifies certificates strictly and never downgrades to plaintext after a TLS or certificate failure. Plaintext TCP is only appropriate on trusted links; use a trusted certificate or VPN across untrusted networks.

配置 / Settings: Tauri `app_data_dir()/settings.json`。共享密钥和 dashboard token 以本机配置文件形式保存，不是系统钥匙串；Unix 目录权限 0700、文件 0600，已有文件也会在写入前重新收紧为 0600。
日志 / Logs: `engine.log` and `logs/` under the same directory.
请勿分享包含密钥的配置文件或带 token 的 URL。Do not share settings containing credentials or URLs containing tokens.

桌面端 HTTP 入口固定监听回环地址。远程会话默认嵌入 App 的 WebView，不授予 Tauri 原生接口；浏览器入口使用系统默认浏览器。
Local HTTP listeners bind to loopback. Remote sessions are embedded in the app WebView by default without Tauri native IPC privileges; the browser entry uses the system default browser.
中继共享密钥等同主机访问授权。The relay shared secret authorizes host access; share only with trusted peers.

## 开发 / Development

Requirements: Node.js 22, Rust stable, the latest Go 1.26 patch (at least 1.26.11), and a platform C compiler; Linux also needs WebKitGTK 4.1 development libraries. CI runs `govulncheck`; the security dependency upgrade requires the Go 1.26 language version.

```sh
cd desktop
npm ci
npm run prepare:sidecar
npm test
npm run build
cd src-tauri
cargo test --locked --lib
cd ..
npm run desktop:dev
npm run desktop:build -- --bundles dmg
```

Use `nsis` on Windows and `appimage` on Linux. Windows uses MinGW for Go CGO and MSVC for Rust.
Linux packaging requires `/usr/bin/xclip`; the AppImage bundles it for clipboard support. A directly deployed binary can also use `xsel` when `xclip` is unavailable. Linux ARM64 cross-builds use `GOOS=linux GOARCH=arm64 CGO_ENABLED=0`; the keycode package contains a pure-Go X11 keysym table and ASCII conversion rather than linking libX11.

## 发布 / Release

`desktop/package.json` 是桌面与 `build` 的默认版本源；`sh build --version` 输出当前版本，`BUILD_VERSION` 可显式覆盖。CI 的版本一致性测试同时校验 lockfile、Cargo manifest / lockfile、Tauri 配置和两个 Go main 文件。
`desktop/package.json` is the default version source for the desktop and `build`; `sh build --version` prints it and `BUILD_VERSION` can override it. CI version tests also check the lockfile, Cargo manifest / lockfile, Tauri config, and both Go main files.
Update the version consistently, commit, and push a matching version tag:

```sh
git tag v1.1.20261215
git push origin main
git push origin v1.1.20261215
```

`Desktop packages` 在 push/PR 中验证六个平台（Windows x64/ARM64、macOS x64/ARM64、Linux x64/ARM64），只有版本标签触发 Release。六个平台全部成功后统一上传桌面安装包、六平台 `chickreomte-svr` 服务端二进制及校验和；只有最高版本才设置 Release 的 `latest` 标记。
The workflow builds all six targets on push/PR; only a version tag publishes a release, after all builds succeed. Only the highest version is marked as the `latest` release.
Manual dispatch builds artifacts without publishing. Artifact retention is 14 days; release assets persist. 当前握手协议为 v3，升级桌面端时也必须同步升级中继和所有客户端，不能混用旧版二进制。The handshake protocol is v3; upgrade the relay and every client together with the desktop app.

当前公开版本是 `1.1.20261215`。Windows 的 PE/NSIS 16 位数字字段使用 `1.1.2026.1215`，Tauri 内部以 `1.1.2026+1215` 表达。
The public version is `1.1.20261215`; Windows uses this numeric mapping to avoid overflowing its 16-bit version fields.

## 容器构建可复现性 / Container Reproducibility

`docker_build` 默认从 `desktop/package.json` 读取版本，不分配 TTY，并把 `SOURCE_DATE_EPOCH` 默认设为当前提交时间。`BUILDER_IMAGE` 必须显式提供且包含 `@sha256:` digest（例如 `user/chickreomte-builder:1.26.11@sha256:...`）；可变 tag 会被拒绝。需要逐位可复现时，同时固定 `BUILD_VERSION`、`SOURCE_DATE_EPOCH` 和 Go 工具链补丁版本。

`docker_build` reads its default version from `desktop/package.json`, allocates no TTY, and defaults `SOURCE_DATE_EPOCH` to the current commit time. `BUILDER_IMAGE` is required and must include an `@sha256:` digest (for example `user/chickreomte-builder:1.26.11@sha256:...`); mutable tags are rejected. For bit-for-bit reproducibility, also fix `BUILD_VERSION`, `SOURCE_DATE_EPOCH`, and the Go toolchain patch release.
