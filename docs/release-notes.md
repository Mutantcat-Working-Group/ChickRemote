## 小鸡远程 / ChickReomte 1.1.20261215

- 示例配置显式加入 `tls.enabled: false` 和 `ssl.enabled: false`，支持不带证书的明文直连；省略 `tls` 时仍保留按证书文件自动探测的兼容行为。
- 文档补充服务端、CLI 客户端和桌面端的 TLS 开关、兼容规则，以及通过 FRP TCP 端口映射暴露中继的说明。
- 新增客户端 TLS 配置回归测试，覆盖省略、显式关闭和显式开启三种情况。
- macOS ARM64 安装包改为在 Intel runner 上交叉编译，避免 hosted ARM64 runner 排队超时导致 Release 缺少安装包。
- 桌面 App 现在可以直接进入内嵌远程会话面板，无需跳转系统浏览器；仍保留“在浏览器打开”入口。
- Dashboard、VNC、Shell 和 code-server 的静态资源、API 与 WebSocket 均支持跨站 iframe 的 token 认证和 CSP 嵌入。
- 修复 Windows 构建时资源符号链接占位文件导致 jQuery、Bootstrap、Font Awesome 等依赖未正确嵌入的问题。
- 修复关闭 VNC 会话后链路通道阻塞、共享中继连接断开的问题；返回配置后 Dashboard 和客户端继续运行。
- 修复中继丢帧冻结、断开竞态、VNC 剪贴板并发与 ID 冲突、Linux/macOS/Windows 原生剪贴板边界、Windows Shell 编码、VNC 双粘贴和内嵌会话空 iframe。
- 握手协议升级为 v3（VNC 剪贴板响应新增 `response` 标记），中继与所有客户端需同步升级。
- 桌面应用图标增加轻微圆角。

### 安装与升级 / Installation and Upgrade

需要自行部署中继，并为每台客户端配置独立强随机密钥（推荐 `client_secrets` / `allowed_targets`）。请按部署配置启用并匹配 TLS；桌面端默认启用，CLI 示例默认关闭。
Deploy your relay first and configure a strong independent secret for every client (preferably with `client_secrets` / `allowed_targets`). Enable matching TLS where required; the desktop enables it by default, while CLI examples disable it.

Windows x64 / ARM64 提供 NSIS 安装包；macOS 提供 Intel / Apple Silicon DMG；Linux 提供 x64 / ARM64 AppImage。macOS 使用 ad-hoc 签名，不等同于 Apple 公证；Windows 可能显示 SmartScreen 提示。Linux 需要 X11、可执行权限和 FUSE 2（或使用 `--appimage-extract-and-run`）。
Windows x64 / ARM64 use NSIS installers; macOS ships Intel / Apple Silicon DMGs; Linux ships x64 / ARM64 AppImages. macOS is ad-hoc signed, not notarized. Windows may show SmartScreen. Linux requires X11, executable permissions and FUSE 2 (or use `--appimage-extract-and-run`).

请通过 `SHA256SUMS.txt` 校验安装包。构建、安装、安全和版本映射详见 `docs/desktop.md`。
Verify installers against `SHA256SUMS.txt`. See `docs/desktop.md` for build, installation, security and version-mapping details.
