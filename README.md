# BoxPilot CLI

English · [简体中文](README.zh-CN.md) · [Русский](README.ru.md) · [User guide](docs/usage.md)

Manage [sing-box](https://github.com/SagerNet/sing-box) from a shell or an interactive terminal. This Go rewrite is a development build. It uses a fresh profile and leaves older BoxPilot installations alone.

## Quick start

Download your platform archive and verify it against `checksums.txt` on the [Releases page](https://github.com/BillBlueInnit/boxpilot-cli/releases). Extract it and run `./boxpilot-cli` or `.\boxpilot-cli.exe`. For the optional short command, run `boxpilot-cli self install` from that directory. The first release is a preview. Use `bp self check --prerelease` to check for preview updates.

Build with Go 1.27 or newer. On Windows, use `go build -o boxpilot-cli.exe ./cmd/boxpilot-cli` and run `.\boxpilot-cli.exe` in PowerShell.

```sh
go build -trimpath -o boxpilot-cli ./cmd/boxpilot-cli
./boxpilot-cli self install
bp
```

The first run offers a setup wizard. The optional install command creates a short `bp` alias in `~/.local/bin` or `/usr/local/bin` for Unix root. Make sure that directory is on PATH. You can also run the binary directly.

For a first session that only listens on loopback, use the following commands. Skip `core install` if a compatible core is already on PATH.

```sh
bp init --non-interactive --access off
bp core install
bp node import --file ./nodes.txt
bp update
bp config check
bp start
bp status --json
```

## Features

- Import plain and Base64 share links, Clash YAML and sing-box JSON, filter subscriptions offline and share individual nodes.
- Apply server, daily and custom routing profiles with independent fallbacks, text rules, named pools and exclusive nodes.
- Inspect connections and routes. Compare URL or HTTPS delay without moving the active node. Download speed tests are limited to a single node and automatic bandwidth selection requires a daily budget.
- Use a short-lived CLI, a compact Bubble Tea dashboard, shell completions and JSON output. Leaving the panel keeps the core alive.

## Platforms

| System | Builds | Integration |
|---|---|---|
| Linux | amd64, arm64 | TProxy, TUN, local proxy, Shell, Docker, systemd, OpenRC |
| Windows | amd64, arm64 | Elevated TUN, local proxy, PowerShell, optional per-user WinINET proxy, sign-in and scheduled jobs |
| FreeBSD / OpenBSD | amd64 | Local proxy, Shell, rc.d adapters. Bring your own core. Runtime verification pending |

Automatic intake prefers Linux TProxy, then TUN, then local HTTP/SOCKS. Starting the core can change host routing. **Confirm a new TProxy plan from a second SSH session within 60 seconds.** TUN has no equivalent timer. See [recovery](docs/tproxy.md) and [compatibility](docs/compatibility.md).

## Development

```sh
go test ./...
go vet ./...
SING_BOX=/usr/local/bin/sing-box go test -count=1 ./internal/engine
```

See [architecture and storage](docs/architecture.md) and [the desktop reference](https://github.com/BillBlueInnit/boxpilot). The release workflow creates drafts. The core is distributed separately. [MIT](LICENSE).
