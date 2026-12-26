# BoxPilot CLI

[English](README.md) · 简体中文 · [Русский](README.ru.md) · [使用手册](docs/usage.zh-CN.md)

在 SSH、服务器和 Windows 终端管理官方 [sing-box](https://github.com/SagerNet/sing-box)。用 `boxpilot-cli` 或短命令 `bp` 调用。命令行可直接用于脚本，首次配置、实时状态、选点、测速和日志提供交互界面。

**Go 重写开发版**。程序和内核分开安装，使用全新的数据目录，不读取或迁移旧版配置。请先在测试环境验证接入方式与权限。

## 快速开始

从 [Releases](https://github.com/BillBlueInnit/boxpilot-cli/releases) 下载对应平台压缩包，用同页的 `checksums.txt` 核对 SHA-256。解压后直接运行 `./boxpilot-cli`，Windows 运行 `.\boxpilot-cli.exe`。首版为预发布版，检查预发布更新用 `bp self check --prerelease`。

从源码构建需要 Go 1.27 或更高版本。已有发布包可以跳过编译。

```sh
go build -trimpath -o boxpilot-cli ./cmd/boxpilot-cli
./boxpilot-cli self install
bp
```

Windows 在 PowerShell 中运行以下命令。

```powershell
go build -trimpath -o boxpilot-cli.exe ./cmd/boxpilot-cli
.\boxpilot-cli.exe
```

首次向导可以识别 PATH 中的 sing-box，也能下载托管内核。已有本地订阅文件时，以下命令可直接初始化。`--access off` 在这组示例中只开本地端口，不改主机路由。

```sh
bp init --non-interactive --access off
bp core install
bp node import --file ./nodes.txt
bp update
bp config check
bp start
bp status --json
```

也可以用 `bp core use /绝对路径/sing-box` 选择已安装的内核。PowerShell 中可使用 `.\boxpilot-cli.exe` 替换 `bp`。`self install` 安装到用户的 `.local/bin`，Unix root 安装到 `/usr/local/bin`，不会覆盖已存在的 `bp`。请确认该目录在 PATH 中。

## 接入优先级

默认 `auto` 在启动时按当前运行身份探测。先选 Linux TProxy，条件不足时选 TUN，均不可用时只保留 HTTP/SOCKS5 混合端口。显式指定模式失败时返回错误。`off` 仅关闭透明接管。`bp mode direct` 是内核分流策略，仍会经过已启用的透明接管。

| 平台 | 目标架构 | 接入与集成 |
|---|---|---|
| Linux | amd64、arm64 | TProxy、TUN、mixed、Shell、systemd、OpenRC、Docker 服务代理 |
| Windows | amd64、arm64 | 管理员终端 TUN、mixed、PowerShell、可选当前用户手动代理、登录启动、计划任务 |
| FreeBSD、OpenBSD | amd64 | mixed、Shell、rc.d。建议指定系统 sing-box。TUN 取决于实际内核及权限，尚无 BSD 实机验证 |

**通过 SSH 首次启用 TProxy 时，请保留当前连接并从第二个会话确认。** 默认确认期为 60 秒。超时会撤销本次接管并停止对应的 sing-box。TUN 会直接改变系统路由，未提供同样的倒计时保护。详见 [TProxy 与恢复](docs/tproxy.md)。

## 主要功能

- 从标准输入、文件或订阅 URL 读取分享链接、Base64、Clash YAML 与 sing-box JSON。按订阅启停、改名、过滤、更新和查看配额。
- 支持 VLESS、VMess、Trojan、Shadowsocks、Hysteria 1/2、TUIC、AnyTLS、WireGuard、SOCKS、HTTP(S) 和 SSH 的常用格式。具体扩展字段和导出边界见[兼容性](docs/compatibility.md)。
- 规则、全局和直连模式，服务器开发、日常和自定义预设，独立兜底，文本规则、结构化条件、固定节点、独占与具名池。
- URL 延迟、独立代理槽的 HTTPS 测试、单节点下载测速和四种自动策略。带宽优先需要显式设置每日预算。
- `bp doctor`、`bp config diff`、`bp route test`、`bp connections list`、日志跟随、命令补全、JSON 和定时任务。

## 目录与验证

`cmd/boxpilot-cli` 负责启动。`internal/engine` 编排用例，`internal/singbox` 编译配置并控制内核，`internal/host` 负责各平台接入。`internal/cli` 和 `internal/tui` 共用引擎。架构、数据位置及测试边界见 [工程说明](docs/architecture.md)。

```sh
go test ./...
go vet ./...
SING_BOX=/usr/local/bin/sing-box go test -count=1 ./internal/engine
```

[MIT License](LICENSE) · [BoxPilot 桌面版](https://github.com/BillBlueInnit/boxpilot)
