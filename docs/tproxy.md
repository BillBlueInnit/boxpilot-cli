# Linux TProxy · 接入与救援

使用具有网络管理权限且能写入 `/run/boxpilot-cli` 的身份操作。需要支持 TProxy 的 Linux 内核、iproute2，以及 nftables 或 iptables 和对应的 restore 工具。混合端口为 7890，透明入口为 7893，控制器仅绑定回环地址。透明模式与 TUN 互斥。

```sh
bp doctor
bp tproxy plan --scope host
bp tproxy apply --scope host --confirm-within 60s
```

保持 SSH 会话，在另一条确认可用的管理连接中运行以下命令。所有命令使用同一身份和数据目录。

```sh
bp tproxy status
bp tproxy confirm ID
bp status --require-running
```

首次启动 `auto` 选中 TProxy 时也需要确认。ID 取自 `confirm_id` 或 `tproxy status` 的 transaction。主面板按 c 也可确认。同一份已确认的计划再次启动时会复用授权。修改端口、网卡、地址族或后端会触发重新确认。仅在有明确网关需求时选择 `--scope gateway --lan-if br0`，同时接管本机和指定入口。

## 行为与恢复

- 优先 nft，缺少支持时尝试 iptables。检查流量标记、路由优先级、自有链和表的冲突。优先级与表号为 20165，自身出站标记 0x1ed4，接管标记 0x1ed5。冲突会报错。只删除按计划创建的项目。
- 排除回复方向、回环和本机服务。私网 TCP/UDP 53 先于一般地址段绕过。防火墙脚本和第三方 NAT 的执行顺序会影响实际接管结果。既有连接跟踪规则、路由策略或云平台网络策略仍可能影响管理连接。
- 监护进程在变更前独立启动，监控确认时限和 sing-box 身份。超时或内核异常会撤销接管。超时也会停止本次内核。原先直连的网络可以恢复直连。不会重建已经断开的 TCP 会话。
- `bp stop` 停止当前实例。`bp tproxy rollback` 撤销接管、停止 TProxy 实例并将接入改为 off。`bp tproxy repair` 查看本实例的恢复计划，`--yes` 执行。不要手动清空全局路由表。未验证归属的冲突应先检查 `ip rule`、`ip -6 rule` 和防火墙现状。
- 如果失去所有 SSH 通道，请等待倒计时结束，必要时使用主机控制台。超时保护依赖监护进程能继续运行和保有相应权限。TUN 没有相同的超时回滚，建议先在带外控制台测试。

## English quick recovery

Use the same account and data directory throughout. Start with `bp doctor` and `bp tproxy plan`. Confirm a new plan from a working second session with `bp tproxy confirm ID` within 60 seconds. If confirmation expires the guard removes owned hooks and stops that core. `bp tproxy repair` previews cleanup, `bp tproxy repair --yes` applies it. TUN changes routes without this deadline. Keep an independent management channel available.
