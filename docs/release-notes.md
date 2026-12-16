## 小鸡远程 / ChickReomte 1.1.20261216

- 桌面端新增 TLS“自动判断 / 强制 TLS / 强制明文”三态模式，新配置默认自动判断。
- 自动判断在真实 TCP 连接上读取中继首先发送的协议帧头；仅在两秒无数据时尝试 TLS，并保留已读取的明文帧头。
- TLS 自动判断使用系统根证书和 SNI，严格验证证书与主机名；TLS 握手或证书失败不会自动降级为明文。
- CLI 新增 `ssl.mode: auto | tls | plain`，未设置时继续兼容旧 `ssl.enabled` 配置。
- 桌面 `settings.json` 的 `tls` 字段支持 `"auto"`、`"tls"`、`"plain"`，并继续读取旧 `true` / `false` 配置。
- 修复自动判断探测未遵循更短连接超时的问题，并补充明文、TLS、证书拒绝、无效协议和超时回归测试。
- 更新部署指南、桌面指南、示例配置与版本标记。

### 安装与升级 / Installation and Upgrade

需要自行部署中继，并为每台客户端配置独立强随机密钥（推荐 `client_secrets` / `allowed_targets`）。桌面端新安装默认自动判断 TLS；CLI 示例仍默认关闭 TLS。跨不可信网络请使用受信任证书或 VPN。
Deploy your relay first and configure a strong independent secret for every client (preferably with `client_secrets` / `allowed_targets`). New desktop settings default to TLS auto-detection; CLI examples remain plaintext by default. Use a trusted certificate or VPN across untrusted networks.

Windows x64 / ARM64 提供 NSIS 安装包；macOS 提供 Intel / Apple Silicon DMG；Linux 提供 x64 / ARM64 AppImage。macOS 使用 ad-hoc 签名，不等同于 Apple 公证；Windows 可能显示 SmartScreen 提示。Linux 需要 X11、可执行权限和 FUSE 2（或使用 `--appimage-extract-and-run`）。
Windows x64 / ARM64 use NSIS installers; macOS ships Intel / Apple Silicon DMGs; Linux ships x64 / ARM64 AppImages. macOS is ad-hoc signed, not notarized. Windows may show SmartScreen. Linux requires X11, executable permissions and FUSE 2 (or use `--appimage-extract-and-run`).

请通过 `SHA256SUMS.txt` 校验安装包。构建、安装、安全和版本映射详见 `docs/desktop.md`。
Verify installers against `SHA256SUMS.txt`. See `docs/desktop.md` for build, installation, security and version-mapping details.
