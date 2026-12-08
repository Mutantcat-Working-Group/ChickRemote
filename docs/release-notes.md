## 小鸡远程 / ChickReomte 1.0.20261208

- 握手升级为 v2 challenge-response，绑定客户端身份、时间与随机 nonce；新增每客户端 `client_secrets`、`allowed_targets` ACL、严格 link 端点与 link ID 校验。
- Web 入口增加 token / Host / Origin / CSRF / CSP 防护、可选 pprof、HTTP 超时、会话配额和 30 分钟空闲清理；桌面端使用随机 dashboard token 与同源 cookie。
- code-server 请求按 32KiB 分片并在受控端受限重组，修复大请求静默丢失；workspace 使用独立数据目录，动态规则在最后一个 link 关闭后清理。
- 修复 TLS 部分配置静默回退、连接/写入超时与错误传播、动态规则和会话资源泄漏、VNC 统计竞态及 Linux ARM 键码空映射。
- Unix 桌面端增加父进程看门狗，敏感配置强制 0600；发布流程覆盖 Windows x64/ARM64、macOS Intel/Apple Silicon、Linux x64/ARM64 六平台。
- 为修复当前 Go 安全公告，升级 `golang.org/x/net` 及关联模块，最低 Go 语言版本提升到 1.26，工具链固定为 1.26.11；`govulncheck` 调用路径为 0 漏洞。

### 安装与升级 / Installation and Upgrade

需要自行部署中继，并为每台客户端配置独立强随机密钥（推荐 `client_secrets` / `allowed_targets`）。请按部署配置启用并匹配 TLS；桌面端默认启用，CLI 示例默认关闭。
Deploy your relay first and configure a strong independent secret for every client (preferably with `client_secrets` / `allowed_targets`). Enable matching TLS where required; the desktop enables it by default, while CLI examples disable it.

**握手 v2 与旧客户端不兼容。中继和所有客户端必须同步升级，不能混用旧版二进制。**
**Handshake v2 is incompatible with older clients. Upgrade the relay and every client together; do not mix old and new binaries.**

Windows x64 / ARM64 提供 NSIS 安装包；macOS 提供 Intel / Apple Silicon DMG；Linux 提供 x64 / ARM64 AppImage。macOS 使用 ad-hoc 签名，不等同于 Apple 公证；Windows 可能显示 SmartScreen 提示。Linux 需要 X11、可执行权限和 FUSE 2（或使用 `--appimage-extract-and-run`）。
Windows x64 / ARM64 use NSIS installers; macOS ships Intel / Apple Silicon DMGs; Linux ships x64 / ARM64 AppImages. macOS is ad-hoc signed, not notarized. Windows may show SmartScreen. Linux requires X11, executable permissions and FUSE 2 (or `--appimage-extract-and-run`).

旧 code-server 数据位于 `codedir/<规则名>` 时不会自动迁移到新的 `codedir/<规则名>/<会话 ID>` 目录；如需保留设置或扩展，请在升级前备份并手动迁移。
Existing code-server data under `codedir/<rule>` is not automatically migrated to `codedir/<rule>/<session ID>`; back up and migrate it manually if settings or extensions must be preserved.

请通过 `SHA256SUMS.txt` 校验安装包。构建、安装、安全和版本映射详见 `docs/desktop.md`。
Verify installers against `SHA256SUMS.txt`. See `docs/desktop.md` for build, installation, security and version-mapping details.
