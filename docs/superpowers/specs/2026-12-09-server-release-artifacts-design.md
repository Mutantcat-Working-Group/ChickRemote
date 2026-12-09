# 中间服务器 Release 产物设计

## 目标

每次发布桌面客户端时，同时发布六个平台的 `chickreomte-svr` 中间服务器二进制及校验和；当前 `v1.0.20261208` 也立即补齐。

## 范围

- Windows x64 / ARM64
- macOS x64 / ARM64
- Linux x64 / ARM64
- 当前 Release 补传
- 后续所有 Release 自动包含

## 方案选择

1. **在现有六平台矩阵中构建服务端（采用）**：复用各平台 runner、Go 环境和 Windows/macOS 签名步骤，产物随现有 artifact 上传。
2. 独立 Ubuntu 矩阵交叉编译：实现简单，但 Windows/macOS 产物无法复用原生签名步骤。
3. 仅本地编译并上传：能解决当前版本，但后续 Release 仍会遗漏。

## 产物命名

- `chickreomte-svr_1.0.20261208_windows-x64.exe`
- `chickreomte-svr_1.0.20261208_windows-arm64.exe`
- `chickreomte-svr_1.0.20261208_macos-x64`
- `chickreomte-svr_1.0.20261208_macos-arm64`
- `chickreomte-svr_1.0.20261208_linux-x64`
- `chickreomte-svr_1.0.20261208_linux-aarch64`
- 每个二进制附带同名 `.sha256`

## 构建与签名

- 新增可复用脚本，根据 `ARTIFACT_PLATFORM` 映射 `GOOS`/`GOARCH`。
- 使用 `CGO_ENABLED=0`、`-trimpath`、`-buildvcs=false` 编译 `./code/server`。
- 通过 `-ldflags -X` 注入版本、git hash、提交计数和构建时间。
- Windows 服务端在现有代码签名证书创建后使用 `signtool` 签名。
- macOS 服务端使用 `codesign --sign -` 进行 ad-hoc 签名。
- Linux 服务端不签名。

## Release 流程

- 矩阵 artifact 同时包含桌面安装包和服务端二进制。
- 发布前校验六个服务端二进制及全部 `.sha256`。
- `SHA256SUMS.txt`、MD5、SHA1 汇总包含服务端产物。
- 上传步骤显式包含 `chickreomte-svr-*`，避免无扩展名文件被 glob 遗漏。

## 当前版本补传

- 从 `v1.0.20261208` tag 对应提交构建六个服务端二进制，确保版本和 git hash 与已发布桌面端一致。
- 上传到现有 Release，并重新生成汇总校验文件。

## 测试

- 脚本单元测试覆盖六平台映射、命名和校验和格式。
- 本地交叉编译六个服务端并执行 `version` 或 `file` 校验。
- CI 发布前强制检查六平台服务端产物存在且校验通过。

## 仓库本地文件忽略

- `.gitignore` 增加 `.DS_Store`、`docs/superpowers/` 以及常见 Playwright 输出目录（`playwright-report/`、`test-results/`、`blob-report/`、`.playwright/`），避免本地工具文件进入版本控制。

## 不在范围内

- 服务端安装包（MSI/DEB/RPM）。
- 服务端公证和 Dev ID 签名。
- 修改服务器协议或运行行为。
