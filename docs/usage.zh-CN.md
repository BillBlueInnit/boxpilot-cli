# BoxPilot CLI 使用手册

[English](usage.md) · 简体中文 · [Русский](usage.ru.md) · [返回](../README.zh-CN.md)

## 1. 准备

第一次在有 TTY 的终端运行 `bp`，依次选择语言、内核、预设、兜底、接入和节点来源。链接以隐藏方式读取，最后分别确认保存与启动。重复运行 `bp init` 会保留现有配置。脚本可用 `bp init --non-interactive --file setup.json`，文件为要覆盖的 JSON 设置字段。

```json
{
  "access": "auto",
  "mixed_port": 7890,
  "preset": "server",
  "fallback": "bypass-cn",
  "language": "zh-CN"
}
```

启动前先看 `bp doctor`。`auto` 优先 TProxy，再尝试 TUN，最后只开 mixed。透明接管与普通本地端口并存。`bp access set off` 只关闭透明接管并启动或重启内核。停机用 `bp stop`。`bp config set access off` 可在没有节点时预设接入。

## 2. 订阅与节点

```sh
bp sub add --stdin --name Home < private-url.txt
bp sub list --json
bp sub edit ID --include 'HK|JP' --exclude 'test' --interval 360
bp sub update ID
bp node import --file ./nodes.txt
bp node list --filter JP
bp node pick
bp node select ID
bp node country ID
bp node test --kind https
bp node speed ID
bp auto set steady --region HK
bp auto run
```

`bp node country ID` 通过单独的探针访问 Cloudflare trace 服务，按出口地区更新本地提示。该操作会对外发起请求。具名池可用 `strategy` 指定 fastest、steady 或 ordered，执行 `auto run` 时独立选点。

`sub add --stdin` 读取订阅 URL，`node import --stdin` 读取实际节点内容。链接可能含密码。`node share ID` 会输出原始凭据，`--copy` 通过 OSC 52 发送给兼容终端。测速最多下载 12 MB。`bp auto set bandwidth --budget-mb 24` 允许自动策略按 UTC 日计算下载预算，每个候选预扣 6 MB，每轮最多三个。

`bp update` 刷新已启用的远程来源和规则。首次更新会按兜底和广告设置补充相应的地区与广告规则集。没有缓存时大陆分流仅有 .cn 域名近似覆盖，不能替代完整地区规则。请检查更新输出。`--via proxy` 的订阅在内核未运行时失败，`--via auto` 可以回退为直连。

## 3. 常用操作

```sh
bp start
bp mode global
bp mode rule
bp watch
bp connections list
bp logs --follow --filter error
bp config diff
bp config apply
bp stop
```

面板中按 1 启停，2 切换模式，3 选点，4 查看订阅，5 到 8 查看规则、接入、内核和设置，9 查看日志。方向键或 j/k 移动，斜线筛选，回车选点，t/T 测延迟，s 测单节点带宽，Esc 取消。主菜单 q 只退出界面，Q 再按 y 停机。按 u 更新来源，按 c 确认正在倒计时的 TProxy 事务。

## 4. 分流

```sh
bp preset set server --fallback direct
bp rule add 'DOMAIN-SUFFIX,example.org,direct'
bp rule edit
bp ruleset import --file ./work.list --target proxy
bp ruleset import-ini ./services.ini
bp pool set jp '{"region":"JP","protocol":"vless","strategy":"steady"}'
bp rule priority '{"match":{"domain-suffix":"example.net","port":"443"},"target":"pool:jp"}'
bp route test www.example.net --port 443
```

结构化规则按数组顺序匹配，`priority` 在开头插入。默认满足全部条件，`"any":true` 表示满足任一条件。`node:ID` 固定节点，搭配 `"exclusive":true` 将该节点从公共组移除。严格池没有候选时拒绝连接。Auto 的地区偏好允许回退。后续顺序为未分组文本、文本分组、手动规则集、服务预设、广告和地区、兜底。系统规则与代理模式优先。

`bp route test` 模拟流量进入内核后的规则顺序，二进制规则集等不确定条件显示 estimate。用实际连接记录判断最终路径。

## 5. 平台集成

**Windows**　普通终端可用本地端口，管理员终端可选择 TUN。PowerShell 临时环境变量只影响当前会话。

```powershell
.\boxpilot-cli.exe env --shell powershell | Invoke-Expression
.\boxpilot-cli.exe env --shell powershell --unset | Invoke-Expression
.\boxpilot-cli.exe system-proxy status
.\boxpilot-cli.exe system-proxy enable --yes
.\boxpilot-cli.exe system-proxy disable
```

只执行自己信任的本地二进制生成的脚本。系统代理是当前用户的手动代理，不修改 PAC 和 WinHTTP。已存在的手动代理不会被替换。正常停止时尝试恢复。异常退出后可再次执行 disable。Windows 登录启动使用当前用户 Run 项，不会自动提权。需要管理员权限才能启动的 TUN 请单独规划启动方式。

**Linux / BSD**　`eval "$(bp env)"` 设置当前 Shell，`eval "$(bp env --unset)"` 撤销。`bp shell install` 维护用户配置中的加载块，`bp shell remove` 卸载。新 Shell 只在内核可用时导出代理。Linux Docker 先执行 `bp docker plan`，再按需执行 `bp docker enable --restart-docker`。省略重启选项只写配置并让 systemd 重读。`bp stop` 不会删除 Docker 配置，需要时用 `bp docker disable --restart-docker`。

**服务与维护**　`bp service plan` 查看启动项，`enable` 启用，`disable` 停用，`remove` 清除。systemd 与 Windows 可执行 `bp maintenance enable`，每五分钟检查到期来源与自动选点。其他平台使用 `bp maintenance plan` 生成 cron 示例。请使用相同身份和数据目录。仅关闭面板不会持续运行选点和更新任务，需配置定时维护。

## 6. 恢复与清理

先备份数据目录。`bp config rollback` 恢复前一个设置快照，自定义规则文件需单独备份。`bp core rollback` 尝试回到上一托管内核。`bp reset --dry-run` 预览，`bp reset --yes` 清除本实例的设置及运行文件，`--all` 同时移除托管内核。外部服务、Shell 加载块、定时器和 Docker 集成请在重置前单独卸载。

运行 `bp --help` 查看完整命令。`--json` 提供机器输出。退出码 0 为成功，2 为参数问题，3 为前置条件问题，4 为执行失败，5 为部分更新失败。使用 `bp status --require-running` 进行健康检查。更多网络排障见 [TProxy](tproxy.md)。
