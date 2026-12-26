# Architecture and operations

`cmd/boxpilot-cli` owns signal handling. The command tree and terminal views call `internal/engine`. The engine loads one profile, processes bounded inputs, renders a candidate, runs the actual core check and uses the local authenticated Clash API for observation and control. A running process is identified by its PID plus a platform-specific identity. Starting the same configuration preserves the process. Switching modes and selectors uses the API. Other config changes can break connections.

`internal/model` defines the current schema. `internal/convert` normalizes subscriptions. `internal/rules` handles matching, presets and rule formats. `internal/singbox` compiles those inputs to outbound selectors and native rule actions. `internal/host` isolates OS operations. The manager and official sing-box are separate executables. When TProxy is active, a separate invocation of the same manager watches the core and confirmation deadline. No network-facing manager API is exposed.

## Storage

The data root resolves from `--data-dir`, `BOXPILOT_CLI_DATA_DIR`, an existing sibling `data` directory, then the user config directory under `boxpilot-cli`. On Windows the default is beneath %AppData%. On Linux and BSD it follows XDG_CONFIG_HOME or ~/.config.

- `settings.json` holds settings, API secret, sources, cached nodes, selections, structured rules and pools in one versioned transaction. `previous.json` is the previous snapshot. `CustomRule.list` has independent editor staging.
- `core/` holds the optional managed binary. `rules/` stores versioned, converted rule files. An optional `geoip/country.mmdb` supplies country hints for IP endpoints.
- `run/` contains generated config, active settings, runtime identity, logs, probe budget and approval state. Linux TProxy also keeps a host journal under `/run/boxpilot-cli`.
- Treat the entire tree as secret. Files are local plaintext. On Unix the writer creates private directories and files. On Windows use a private user ACL. Neither raw logs nor exported configuration should be shared without review.

`bp config show` hides subscription URLs, credentials and node bodies. `bp config render` omits private sections by default. `--show-secrets` includes credentials. The preview uses the 1.14 schema, while `config check` and `start` query the selected binary. Use `bp config set KEY VALUE` for scalar settings and `bp config rollback` for the previous snapshot. Stop the core and back up the data root before editing JSON by hand.

## Verification

Run `go test ./...` and `go vet ./...`. Set SING_BOX to an absolute path for a real controller test. On supported hosts add `go test -race ./...`. The Linux-only live workflow runs inside disposable network and mount namespaces. The test binds a private HTTP CONNECT fixture, requests a documentation-only destination, and verifies DNS, rollback, preservation of foreign rules and cleanup after a crash. Never run the privileged fixture on a normal host network.

Reference snapshots were BoxPilot 09646d9 and the original TUI 68286fb. New platform behavior and source formats should be tested against fresh, credential-free fixtures before release.
