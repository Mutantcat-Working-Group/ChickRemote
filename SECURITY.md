# 小鸡远程安全说明 / ChickReomte Security

[中文 README](README.md) | [English README](README.en.md)

## 部署注意事项

- CLI 的管理面板、Shell、VNC 和 code-server 入口默认没有独立登录认证；桌面端会生成随机 dashboard token 并使用同源 cookie。任何入口都不应直接暴露到公网。绑定回环地址，或使用 VPN / 带认证的反向代理并限制直连入口。
- 更换示例共享密钥，仅向可信参与者分发；推荐在中继使用 `client_secrets` 为每台客户端分配独立密钥，并用 `allowed_targets` 限制目标。未配置时回退全局密钥和允许所有目标，仅用于旧部署兼容。
- 跨不可信网络时启用中继 TLS 并验证证书。`ssl.insecure: true` 会跳过证书校验，生产环境应保持 `false`。
- 中继 TLS 不提供浏览器入口的 HTTPS，也不是客户端间端到端加密。中继必须可信，浏览器入口需单独保护。
- 仅以必要权限运行，保护配置、日志和工作目录，并仅连接已获授权的设备。

## 报告安全问题

桌面端只向本机界面开放有限的 Tauri 命令，远程会话使用系统浏览器，HTTP 入口固定为回环地址。回环地址不等于身份认证；桌面端额外使用随机 dashboard token，但同一用户下的其他进程仍可能读取配置或 token。Unix 父进程被强杀时，独立看门狗会尝试清理 sidecar。
共享密钥和 dashboard token 保存在当前用户应用数据目录中的配置文件，而非系统钥匙串。Unix 目录权限为 0700、文件为 0600，已有文件也会在写入前重新收紧；Windows 依赖用户配置目录 ACL。不要共享配置、未脱敏日志或带 token 的 URL。
macOS ad-hoc 签名不代表 Apple 公证，Windows 安装包也未做 Authenticode 签名。下载后应核对 Release 中的 SHA-256，且不要关闭全局系统安全策略。

请勿在公开 Issue 或 PR 中发布有效密钥、可直接利用的攻击细节或第三方主机信息。优先检查仓库 [Security 页面](https://github.com/Mutantcat-Working-Group/ChickRemote/security)是否提供私密漏洞报告入口；若未提供，可先提交不包含敏感细节的 Issue 请求维护者建立私密沟通渠道。

报告应包含受影响的提交或版本、运行平台、影响范围和脱敏复现步骤。当前未承诺固定安全响应时限或历史版本维护周期。

## Deployment Precautions

- CLI dashboard, Shell, VNC, and code-server endpoints have no independent login authentication by default; the desktop generates a random dashboard token and uses a same-origin cookie. Do not expose any endpoint directly to the internet. Bind to loopback, or use a VPN / authenticated reverse proxy and restrict direct access.
- Replace the example shared secret and distribute it only to trusted participants. Prefer per-client `client_secrets` and `allowed_targets` ACLs on the relay; omitted maps retain the global-secret and allow-all compatibility behavior.
- Enable relay TLS and validate certificates across untrusted networks. `ssl.insecure: true` skips certificate verification; keep it `false` in production.
- Relay TLS neither provides HTTPS for browser endpoints nor end-to-end encryption between clients. Trust the relay and protect browser endpoints separately.
- Run with only necessary privileges, protect configuration, logs, and workspace data, and connect only to authorized devices.

## Reporting Vulnerabilities

The desktop exposes narrow Tauri commands only to its local UI. Remote sessions use the system browser and HTTP listeners bind to loopback. Loopback is not authentication; the desktop adds a random dashboard token, but other processes running as the same user may still read configuration or tokens. A detached watchdog attempts to clean up the sidecar if the Unix parent is killed.
Shared secrets and dashboard tokens live in configuration files in the current user's app-data directory, not the OS keychain. Unix directories use mode 0700 and files 0600, including normalization of existing files before writes; Windows relies on user-profile ACLs. Do not share configuration, unsanitized logs, or token-bearing URLs.
Ad-hoc macOS signatures are not Apple notarization; Windows installers are not Authenticode-signed. Verify release SHA-256 checksums and do not disable system-wide security controls.

Do not publish active credentials, actionable exploit details, or third-party host information in public issues or pull requests. Check the repository's [Security page](https://github.com/Mutantcat-Working-Group/ChickRemote/security) for a private reporting option first. If none is available, open an issue without sensitive details to request a private communication channel from the maintainers.

Include the affected commit or version, platform, impact, and sanitized reproduction steps. No fixed security response time or historical-version support period is currently promised.

## 许可证 / License

本项目采用 [MIT License](LICENSE)，允许商业使用。以上为安全使用建议，不为 MIT 增加用途限制；第三方依赖保留各自许可证。

This project uses the [MIT License](LICENSE), which permits commercial use. These security recommendations do not add use restrictions to MIT. Third-party dependencies retain their own licenses.
