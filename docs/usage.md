# Using BoxPilot CLI

[简体中文](usage.zh-CN.md) · [Русский](usage.ru.md) · [README](../README.md)

## First run

Run `bp` to open setup. Choose a core, routing preset, fallback, intake and source. The wizard asks separately before saving and starting. Existing profiles are preserved. For scripts, use `bp init --non-interactive --access off`. Point the program at an installed core with `bp core use PATH` or install a verified official asset with `bp core install`.

```sh
bp sub add --stdin --name Home < private-url.txt
bp node import --file nodes.txt
bp update
bp config check
bp start
bp status --json
bp node pick
bp mode rule
bp logs --follow
```

Subscription input is a URL. Node input is the document itself. `node share ID` writes real credentials. Do not publish its output. `bp update` caches regional rules when enabled and reports partial failures with exit code 5. Run `bp update` before relying on regional or ad-block rules. Without regional cache, only a .cn fallback is available.

## Controls

Use 1 to start or stop, 2 to change modes, 3 to select nodes and 9 for logs. Use j/k to navigate, / to filter, t/T to test URL or fresh HTTPS latency and s to download up to 12 MB through one node. Press q to leave the panel, or Q then y to stop the core.

```sh
bp preset set server --fallback direct
bp rule add 'DOMAIN-SUFFIX,example.org,direct'
bp rule edit
bp pool set jp '{"region":"JP"}'
bp rule priority '{"match":{"domain":"example.net"},"target":"pool:jp"}'
bp route test example.net --port 443
bp connections list
bp auto set steady --region JP
bp auto run
```

An empty strict pool rejects its route. Automatic region preference may fall back. Offline route simulation reports estimates when a rule set cannot be evaluated. Verify actual behavior with the connections command.

## System integration

By default, `auto` selects Linux TProxy, then TUN, then mixed only. Check `bp doctor` before changing host routing. See [TProxy recovery](tproxy.md). Explicit `off` keeps HTTP/SOCKS5 on localhost. Rule, global and direct are separate routing policies.

On Unix, `eval "$(bp env)"` applies the local proxy to your current shell. For Fish use `bp env --shell fish | source`. On Windows use `.\boxpilot-cli.exe env --shell powershell | Invoke-Expression`. Only evaluate output from a trusted binary. Append `--unset` to remove variables.

Windows TUN requires an elevated session. `bp system-proxy enable --yes` opts into the current user's manual WinINET proxy. Stop normally or run `bp system-proxy disable` to restore the saved settings. Sign-in uses a non-elevating Run entry. On Linux, preview Docker changes with `bp docker plan` and explicitly select `--restart-docker` to restart an active service.

`bp service plan` previews startup. `bp maintenance enable` configures periodic updates and automatic picks under systemd or Windows Task Scheduler. Elsewhere use `bp maintenance plan` for cron. The CLI does not run these jobs continuously when the panel closes.

## Recovery

Back up the entire private profile. `bp config rollback` restores the previous settings snapshot. Text rules are a separate file. Disable installed services, scheduled jobs, Docker and shell integrations separately before resetting. Review `bp reset --dry-run`, then use `bp reset --yes` if intended. Add `--all` to remove the managed binary. Use `bp --help` for all commands.
