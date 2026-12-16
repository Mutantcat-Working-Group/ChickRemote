# 小鸡远程（ChickReomte）更新记录

[中文 README](README.md) | [English README](README.en.md) | [当前部署指南](docs/startup.md)

## 1.1.20261216

- 桌面端新增 TLS 自动判断模式，可在自动、强制 TLS 和强制明文之间切换；自动模式严格校验证书，TLS 失败不会降级为明文，并兼容旧布尔配置。
- CLI 新增 `ssl.mode: auto | tls | plain`，未设置时继续兼容旧 `ssl.enabled` 配置。

## 1.1.20261215

- 示例配置显式加入 `tls.enabled: false` 和 `ssl.enabled: false`，支持不带证书的明文直连。
- 文档补充服务端、CLI 客户端和桌面端的 TLS 开关说明及旧配置兼容规则。
- 新增客户端 TLS 配置测试，覆盖省略、显式关闭和显式开启三种情况。
- macOS ARM64 安装包改为在 Intel runner 上交叉编译，避免 hosted ARM64 runner 排队超时导致 Release 缺少安装包。

## 1.1.20261214

- 修复中继丢帧仅标记、不关闭会话导致远端冻结，以及断开消息在丢弃窗口内被忽略、重连链接继承旧丢弃标记的问题。
- 修复 VNC 剪贴板并发写 WebSocket、响应与请求 ID 冲突、剪贴板等待阻塞输入循环、分片重组内存上限与冲突项残留。
- 修复 Linux X11 INCR 事件帧长度、跨 selection 请求、macOS NSPasteboard 方法签名、Windows DIB 越界与多文件粘贴。
- 修复 Shell 在 Windows 上强制 GBK、VNC 双粘贴、内嵌会话空 iframe、Dashboard 未就绪即打开以及 Shell resize 丢失 token。
- 握手协议升级为 v3，VNC 剪贴板响应新增 `response` 标记；新旧客户端不能混用。

## 1.1.20261213

- 桌面 App 新增内嵌远程会话面板，可直接在应用内打开 Dashboard、VNC 桌面、Shell 与 code-server，并保留系统浏览器入口。
- 修复跨站 iframe 下静态资源认证、API/WebSocket token 传递和 CSP 限制，避免内嵌页面无样式或 401。
- 修复 Windows 构建将资源符号链接当成文本占位文件的问题，确保 Dashboard/VNC/code-server 依赖资源正确嵌入。
- 修复关闭 VNC 会话时链路通道阻塞导致共享中继连接断开的问题，返回配置后 Dashboard 与客户端保持运行。
- 桌面应用图标增加轻微圆角，并同步 Windows、macOS、Linux 图标资源。

## 1.0.20261213

- 修复网络部分帧超时导致协议流错位、Shell 多字节输出跨块 panic/丢数据、会话关闭竞态与空闲误判。
- 修复 VNC 坏帧断言、JPEG 尺寸校验、WebSocket 写超时与 benchmark 链路资源泄漏。
- VNC 剪贴板支持 UTF-8 文本、PNG 图片和单文件（16 MiB），增加分片重组、请求关联、超时与原生设置确认。
- VNC 支持可选自动双向文本同步；粘贴确认后发送 Ctrl+V，macOS 使用 Command+V。Shell 支持浏览器选区复制与 Ctrl+V 粘贴。
- Windows、macOS、Linux 原生剪贴板统一支持文本/PNG/单文件；修复 Linux xsel 阻塞、X11 INCR 与原生文件无界读取。
- 新增剪贴板协议、会话、前端和原生平台回归测试。**VNC 新剪贴板协议要求控制端和受控端同步升级。**

## 1.0.20261208

- 修复 Linux ARM keycode 空映射，使用无 cgo 的 X11 keysym 表并覆盖 ASCII 与常用特殊键。
- Unix 桌面端增加独立父进程心跳看门狗，父进程被强杀时清理 sidecar。
- 桌面敏感文件在写入前强制为 0600；新增随机 dashboard token，并将会话面板 URL 绑定到该 token。
- `build` 默认从 `desktop/package.json` 读取版本，CI 校验桌面、Cargo、Tauri 与 Go main 版本一致。
- 发布文档与 CI 补齐六平台（含 Windows ARM64）、Linux ARM64、Go 1.26 最新补丁 / `govulncheck`、CodeQL Rust、签名与公证说明；Release 仅将最高版本标记为 `latest`。
- 为修复当前 Go 安全公告，升级 `golang.org/x/net` 及关联模块，并将最低 Go 语言版本提升到 1.26。
- `docker_build` 移除 TTY，要求 digest 固定的构建镜像，并从包版本和提交时间派生可复现构建参数。
- 握手协议升级为 v2 challenge-response，绑定客户端身份、时间与随机 nonce；新增每客户端 `client_secrets` 和 `allowed_targets` ACL，严格限制 link 端点，并校验 link ID 以避免 code-server 工作目录路径遍历。**与旧客户端不兼容，升级需同步更新中继和所有客户端。**
- Web 入口新增 token / Host / Origin / CSRF 防护、可选 pprof、HTTP 超时和会话配额；桌面端使用随机 token + 同源 cookie，Shell / VNC / code-server 会话空闲 30 分钟后关闭。
- code-server 请求按 32KiB 分片并在受控端重组，增加 64MiB、并发和缓冲上限及写错误传播；workspace 使用独立数据目录，动态规则在最后一个 link 关闭后清理。
- TLS 部分配置不再静默回退明文；客户端连接、TLS 握手和传输写入具有超时与错误传播。

## 1.0.20260920

- 使用项目 `logo.png` 统一 Windows、macOS、Linux 应用图标及桌面界面 Logo。
- 新增网页预览 favicon，移除旧图标源文件。
- 中英文 README 改为居中 Logo、编号章节、平台表格、项目结构与开发进度格式。
- 同步客户端、服务端、前端和 Tauri 版本，发布四平台安装包及 SHA-256 清单。

## 1.0.20260919

- 新增 Tauri 2 桌面客户端，内置 Go 引擎，支持中英文配置、启停和状态查看。
- 新增标签触发的四目标原生 CI：Windows NSIS、macOS 双架构 ad-hoc DMG、Linux AppImage 和 SHA-256 清单。
- macOS 截图迁移至 ScreenCaptureKit，修复新 SDK 下无法构建的问题，最低 macOS 14。

- 项目名称统一为“小鸡远程 / ChickReomte”，程序及服务名称为 `chickreomte-cli`、`chickreomte-svr`。
- Go module 与内部包路径迁移到 `org.mutantcat.chickreomte`，GitHub 仓库地址不变，Protobuf 协议包名保留。
- 重写中英文 README，同步部署、规则、架构和安全文档。
- 统一 MIT 授权说明，移除与其冲突的非商业用途限制，保留原作者版权声明。

以下为历史版本记录，按原有顺序保留。旧参数、独立 VNC 程序名及平台限制仅对应相应版本，当前使用方式以部署指南为准。

## v0.0.1

实现基本功能

## v0.1.0

1. 修改数据包头，增加crc32校验码
2. 实现连接池，支持多路IO复用
3. 新增读写超时时间配置
4. 减少单次forward数据量，提高吞吐量
5. 重构部分代码

**注：由于在包头上增加了crc32校验码，因此v0.0.1版本与v0.1.0版本的程序不能混用**

## v0.1.1

1. 去除client中的一处超时逻辑，保证收到的每个forward数据被写回本地
2. 修正client启动时并发设置的idx不正确的BUG
3. 同一个链接两端idx相同时server端获取错误client对象的问题
4. 修正connect后返回的第一条数据to_idx设置错误的问题

## v0.1.2

1. 服务端增加心跳，客户端增加超时次数判断逻辑，用以支持客户端操作系统休眠后的恢复
2. 修正客户端断开链接后的崩溃问题

## v0.2.0

1. 新增action参数用于注册系统服务，删除原有init.d启动脚本
2. 提取link_id为基础字段，修改协议数据包格式

**注：由于提取link_id作为基础字段，因此v0.2.0版本与旧版本的程序不能混用**

## v0.3.0

1. 新增shell规则的支持

## v0.4.0

1. 配置文件支持include语法
2. 通用的握手方式，支持tcp和shell

## v0.5.0

1. 新增dashboard和统一的终端管理页面

## v0.6.0

1. 新增vnc规则支持

## v0.6.1

1. 修正vnc规则的fps参数上限不起作用的问题
2. vnc页面增加全屏功能

## v0.6.2

1. vnc页面支持滚动
2. go版本升级到1.17.3
3. 文档补全

## v0.7.0

1. bootstrap降版到4.6.1
2. dashboard页面支持规则类型筛选
3. **为遵守中国法律，移除内网穿透功能**，保留shell和vnc功能不变

## v0.7.1

1. vnc页面支持远程设置或读取剪贴板（仅支持文本内容）

## v0.7.2

1. 截屏库统一抽取到https://github.com/lwch/rdesktop
2. 修正windows下的错误日志显示格式问题
3. 修正windows下的配置文件include问题
4. 支持linux远程桌面

**注：linux受控端需使用chickreomte-cli.vnc程序进行启动，且目前无法以systemd等系统服务方式运行**

## v0.7.3

1. vnc支持\键
2. 全面迁移到[https://github.com/lwch/rdesktop](https://github.com/lwch/rdesktop)，并去除robotgo库的依赖
3. linux下统一到同一个可执行文件，并支持systemd方式启动
4. 简化部署流程

## v0.8.0

1. 支持非tls加密连接
2. 修改go.mod中的项目名称
3. 简化部署流程

## v0.8.1

1. 升级go版本到1.17.6
2. 简化打包docker镜像
3. 优化性能

## v0.8.2

1. 去除连接池的支持

## v0.8.3

1. 修正连接失败时无法正常运行的问题
2. 升级go版本到1.17.7

## v0.8.4

1. 升级go版本到1.18.1
2. 支持arm环境编译

## v0.8.5

1. 升级go版本到1.18.3
2. 修正连接失败时的panic问题

## v0.8.6

1. 升级rdesktop库，支持libx11库的静态连接

## v0.9.0

1. 远程桌面支持macos系统
2. 修改部署文档

## v0.9.1

1. 修正客户端在断网后会假死的问题

## v0.10.0

1. go版本升级到1.18.4
2. 新增code-server支持
3. 优化disconnect处理逻辑

## v0.10.1

1. 修改客户端配置文件，新增ssl的insecure支持

## v0.10.2

1. go版本升级到1.19
2. 修正windows下服务无法启动的问题
3. 修正code-server无法全屏问题

## v0.10.3

1. 修正code-server中剪贴板无法使用的问题

## v0.10.4

1. 修正windows下连接异常无法正常退出的问题

## v0.10.5

1. 修改注册系统服务时的配置项
2. 升级第三方库

## v0.11.0

1. 修改握手时的签名算法
2. go版本升级到1.19.1
3. AdminLTE库升级到3.2.0
4. bootstrap库升级到4.6.2
5. jquery库升级到3.6.1
6. xterm.js库升级到5.0.0
7. fontawesome库升级到6.2.0
8. 去除go1.16的支持

## v0.11.1

1. go版本升级到1.19.2
2. 实现actions自动打包

## v0.11.2

1. 修正windows下日志文件无法rotate的问题
2. 增加未配置项的默认配置

## v0.11.3

1. go版本升级到1.19.4
2. 升级第三方库

## v0.11.4

1. go版本升级到1.19.5
2. fontawesome升级到6.2.1
3. jquery升级到3.6.3
4. xterm.js升级到5.1.0
5. 升级第三方库

## v0.12.0

1. 命令行交互切换到cobra库
2. 新增start、stop、restart、status命令行交互命令
3. 升级第三方库
4. 补充代码注释

## v0.12.1

1. 启动时增加logo输出
2. 重写网络数据编码逻辑
3. go版本升级到1.20.1
4. 补充代码注释
5. 更新第三方库

## v0.12.2

1. 修正macos下的鼠标位置无法显示问题
2. 修正macos下的鼠标位置问题 #34
3. go版本升级到1.20.2
4. 更新第三方库
5. 去除go1.17版本支持

## v0.12.3

1. go版本升级到1.20.3
2. 更新第三方库

## v0.13.0

1. 支持自动生成local_port
2. 更新第三方库
3. go版本升级到1.20.11
