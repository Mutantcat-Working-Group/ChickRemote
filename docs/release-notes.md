## 小鸡远程 / ChickReomte 1.0.20261213

- 修复网络部分帧读取超时导致的协议流错位，以及 Shell UTF-8/GBK 输出跨块解析、退出末尾输出丢失和会话关闭竞态。
- 修复 VNC 畸形图像断言、JPEG 尺寸校验、WebSocket 写超时、子进程生命周期竞态和 benchmark 链路资源泄漏。
- VNC 剪贴板支持 UTF-8 文本、PNG 图片和单个文件（单项 16 MiB），具备分片重组、请求关联、超时和原生设置确认。
- VNC 新增可选自动双向文本同步；浏览器粘贴等待受控端确认后发送 Ctrl+V，macOS 使用 Command+V。
- Web Shell 支持终端选区复制与 Ctrl+V 粘贴，普通 Ctrl+C 仍作为中断信号。
- Windows、macOS、Linux 原生剪贴板统一支持文本、PNG 和单文件；修复 Linux xsel 阻塞、X11 INCR 大 payload 与文件无界读取。
- 新增网络、会话、剪贴板协议、前端和原生平台回归测试。

### 安装与升级 / Installation and Upgrade

需要自行部署中继，并为每台客户端配置独立强随机密钥（推荐 `client_secrets` / `allowed_targets`）。请按部署配置启用并匹配 TLS；桌面端默认启用，CLI 示例默认关闭。
Deploy your relay first and configure a strong independent secret for every client (preferably with `client_secrets` / `allowed_targets`). Enable matching TLS where required; the desktop enables it by default, while CLI examples disable it.

**VNC 新剪贴板协议要求控制端和受控端同步升级；旧版本只能处理单帧文本，不支持分片和设置确认。**
**The new VNC clipboard protocol requires upgrading both controlling and controlled clients. Older versions only support single-frame text without fragmentation or set acknowledgment.**

Windows x64 / ARM64 提供 NSIS 安装包；macOS 提供 Intel / Apple Silicon DMG；Linux 提供 x64 / ARM64 AppImage。macOS 使用 ad-hoc 签名，不等同于 Apple 公证；Windows 可能显示 SmartScreen 提示。Linux 需要 X11、可执行权限和 FUSE 2（或使用 `--appimage-extract-and-run`）。
Windows x64 / ARM64 use NSIS installers; macOS ships Intel / Apple Silicon DMGs; Linux ships x64 / ARM64 AppImages. macOS is ad-hoc signed, not notarized. Windows may show SmartScreen. Linux requires X11, executable permissions and FUSE 2 (or `--appimage-extract-and-run`).

浏览器自动剪贴板默认关闭，需手动开启；浏览器写入剪贴板仍需要安全上下文（HTTPS 或 localhost）、页面聚焦和用户授权。图片与文件通过手动剪贴板弹窗上传、预览或下载。
Automatic clipboard sync is opt-in. Browser clipboard writes still require a secure context (HTTPS or localhost), document focus and user permission. Images and files use the manual clipboard dialog for upload, preview or download.

请通过 `SHA256SUMS.txt` 校验安装包。构建、安装、安全和版本映射详见 `docs/desktop.md`。
Verify installers against `SHA256SUMS.txt`. See `docs/desktop.md` for build, installation, security and version-mapping details.
