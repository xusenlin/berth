<img src="design/icon.png" width="96" alt="Berth">

# Berth

本地桌面软件：通过 SSH 把任意 Linux 二进制部署到服务器，用服务器自带的 systemd 运行。服务器上不安装任何常驻程序。设计见 [berth-plan.md](berth-plan.md)。

## 界面

服务器上的应用、端口和资源占用。

<img src="screenshots/server.png" width="800" alt="服务器概览">

单个应用的状态、访问地址和 systemd 单元。

<img src="screenshots/app.png" width="800" alt="应用概览">

拖入新的二进制发版，或回滚到历史版本。

<img src="screenshots/release.png" width="800" alt="发版">

侧栏里启用本机 MCP，把查看、发版和只读排查交给 agent。

<img src="screenshots/agent.png" width="800" alt="Agent 接入">

## 域名管理与自动 HTTPS

使用 root 连接有 systemd 的 Linux amd64 或 arm64 服务器，在「服务器 → 域名管理」选择「安装 Caddy」。Berth 会检查 TCP 80、443 是否可用，通过 SSH 发布内置的 Caddy（含限流模块）。服务器无需下载 Caddy。首次安装不会接管已有的同名应用。

安装后，应用列表中的 `caddy` 和其他应用一样支持启停、日志、发版、回滚和备份。首次绑定后 Caddy 会监听 80、443。发布内置版本会重启服务，日常修改域名只做配置校验和热重载。配置管理使用服务器上仅 root 可访问的 Unix 套接字，不需要开放管理端口。

1. 在 DNS 服务商处把域名指向服务器公网地址，确认 A 和可选的 AAAA 记录正确，并放行公网 TCP 80、443。
2. 选择「绑定域名」，填写完整域名并选择设置了 HTTP 端口的应用。Caddy 会转发全部路径到 `127.0.0.1:应用端口`。确认管理后台等敏感路径已有访问控制，并按需限制原端口的公网访问。暂不支持通配符，国际化域名请使用 Punycode。
3. 保存后 Caddy 自动申请、续期证书并将 HTTP 重定向至 HTTPS。域名页每 30 秒通过 SSH 在服务器本地验证对应域名的 TLS 证书，显示到期日。此检查不验证公网 DNS 和防火墙。签发需要时间，遇到问题可打开 Caddy 日志。
4. 删除应用或修改其端口前，先解除相应绑定或更换目标。解除绑定不会删除 DNS 记录。删除 Caddy 应用会移除全部绑定和证书。

在「服务器 → 域名管理」点击「查看 Caddyfile」，可只读查看、刷新和复制服务器上的 `caddy/shared/Caddyfile`，包括限流规则和自定义指令。文件可能包含尚未热重载的改动。

证书和私钥位于 `caddy/shared/data/`，请妥善保管备份。域名页按 `# app: 应用名` 标记识别站点，编辑绑定时会保留站点内的附加指令和其他未标记的站点。每个托管站点使用一个域名和一条 `reverse_proxy 127.0.0.1:端口`，站点内指令需缩进。解绑会删除该站点整个配置块。服务器需要提供 `flock` 和 `sha256sum`。

### 按 IP 限流与负载均衡

内置版额外编入 [caddy-ratelimit](https://github.com/mholt/caddy-ratelimit)，默认没有限流规则。[负载均衡](https://caddyserver.com/docs/caddyfile/directives/reverse_proxy#load-balancing)由 Caddy 自带。可让 AI 通过下方的 MCP 流程编辑 `Caddyfile`。例如，保留文件开头的全局配置，为同一个 API 的两个实例配置轮询，并限制每个客户端 IP 每分钟合计 100 次请求。

```caddyfile
# app: api
api.example.com {
    rate_limit {
        zone api_ip {
            key {client_ip}
            events 100
            window 1m
        }
    }
    reverse_proxy 127.0.0.1:18001 127.0.0.1:18002 {
        lb_policy round_robin
    }
}
```

每个独立规则使用不同的 zone 名称。若前方有 CDN 或代理，需正确设置[可信代理](https://caddyserver.com/docs/caddyfile/options#trusted-proxies)，否则多个访客可能共用代理 IP 的额度。托管站点请将标记应用的本机地址放在第一位，其他地址写在同一行。域名页只编辑第一个目标，保留其他后端和策略。

### 更新内置版本

当前固定为 [Caddy v2.11.9](https://github.com/caddyserver/caddy/releases/tag/v2.11.9) 和 [caddy-ratelimit 5625512](https://github.com/mholt/caddy-ratelimit/commit/5625512f24f6)。使用 Go 和 Python 3 运行 `scripts/build-caddy.sh`，生成 Linux amd64 和 arm64 两个压缩包，包含两个项目的许可证。更新时修改脚本中的版本，清理 `core/domains/bundle/` 下的过期包，同步更新 `core/domains/install.go` 的版本和脚本输出的 SHA-256，运行 `go test ./core/domains` 校验归档和架构。升级 Berth 后，已有服务不会自行更新。旧版 Caddy 需要在域名页「发布内置版」并重启一次才能使用限流模块。

## 应用热重载与 MCP

在应用设置的「热重载命令」填写程序和参数，例如 `myapp reload --config {{shared}}/config.yaml`。相对路径从当前发布目录解析，也可指定绝对路径。Berth 将其写入 systemd 的 `ExecReload`，参数可以使用 `{{shared}}`、`{{port}}` 和 systemd 的 `$MAINPID`。命令由 systemd 直接执行，按应用服务的用户权限运行，勿在命令中填写密钥。留空时不启用热重载。

已运行的应用可以点击「热重载」或在文件编辑器中「保存并热重载」。程序必须支持重载，具体行为由配置的命令决定。Berth 不会在失败后自动重启。修改启动参数、环境变量等仍需重启应用。

MCP 沿用 `app_action`，以 `{"server":"服务器名","app":"caddy","action":"reload"}` 调用。通过 `list_apps` 查看 `canReload`，通过 `get_app` 查看 `reloadCommand`。通用应用可在 `create_app` 或 `update_app` 中配置该字段。

内置 Caddy 已预设热重载命令。AI 可以用 `read_shared_file` 读取 `Caddyfile`，保留文件开头的全局配置，带上原来的 `modTime` 使用 `write_shared_file` 保存，再调用 `app_action reload`。Berth 在写入前执行校验，重载失败时恢复首次编辑前的主配置文件。保存和热重载是两次操作，单独保存不会立即改变运行中的服务。失败后请重新读取文件，并用 `query_logs` 查看 Caddy 和目标应用的日志。其他应用的文件回退由应用自身负责。

## 服务器定时任务

在侧栏选择服务器，打开「定时任务 → 新建任务」，可以按天或按周执行目录备份或 Shell 脚本。时间以服务器时区为准。任务由该服务器的 systemd 执行，关闭 Berth 后仍会运行。使用普通用户连接时，按服务器页提示开启 linger，即可在退出登录后和开机时继续调度。

「目录备份」默认打包登录用户的 `~/senlinApps`，也可以填写其他目录的绝对路径。归档保存在同一台服务器的 `~/berth-backups/<任务名称>-<完整的 32 位任务 ID>/`，每次成功后清理该目录中超过 7 天的归档。旧任务重新保存或任务改名后，后续备份写入新目录，已有归档保留在原处。可用 tar 解压查看和恢复文件。需要数据库一致性备份时，选择「Shell 脚本」调用数据库自己的备份工具。

有备份产物的定时任务会显示「下载最近备份」。Berth 按文件修改时间查找该任务的最近产物，包含改名前和旧 ID 目录中的归档。Shell 脚本可将文件写入 `"$BERTH_BACKUP_DIR"`（例如 `pg_dump mydb > "$BERTH_BACKUP_DIR/mydb.sql"`）；脚本成功结束后，顶层的非隐藏普通文件会发布到任务目录的 `artifacts/`，同名文件由新产物替换。已有脚本重新保存后即可使用这个变量。

## 开发

需要 Go 1.27+、Node.js 22+、pnpm 和 [Task](https://taskfile.dev)。

```sh
task dev        # 启动 Vite 和应用，改动后自动重载
task build      # 打包 macOS（universal）、Windows、Linux 三个平台到 dist/<os>-<arch>/
task            # 列出全部任务：test、e2e、check、icon、build:mac 等
```

图标源文件是 `design/icon.svg`（Windows 用去掉边距的 `design/icon-windows.svg`），修改后执行 `task icon` 重新生成同名 PNG。

## 发布签名安装包

`task build` 的 macOS 包是 ad-hoc 签名，只能在打包的这台 Mac 上运行；Windows 只有 `Berth.exe`。要分发给别人用 `task release`：

1. 在 Apple 开发者后台创建 **Developer ID Application** 证书并装进钥匙串（Apple Development / Apple Distribution 证书过不了 Gatekeeper）。
2. `task release:setup` 把公证凭据存进钥匙串（Apple ID + App 专用密码，配置名 `berth-notary`）。
3. `brew install makensis` 用于制作 Windows 安装程序；有 Windows 代码签名证书时再 `brew install osslsigncode`。
4. 复制 `.env.release.example` 为 `.env.release` 并填写，然后执行 `task release`。

产物：`dist/darwin-universal/` 中签名并公证的 `.app` 和 `.dmg`，`dist/windows-amd64/` 中的安装程序 `Berth Setup <版本>.exe`（配置了证书时会签名），`dist/linux-amd64/` 中的 `.deb`、`.tar.gz` 和 `install.sh`。

`mygo dev` 会根据 `services/` 中的 Go 代码重新生成 `frontend/src/mygo.ts`，也可以手动执行 `go tool mygo generate`。

| 目录 | 内容 |
|---|---|
| `core/` | 不依赖桌面框架的逻辑：`ssh`、`server`、`app`、`deploy`、`logs`、`config` |
| `services/` | MyGo 绑定层，只做转发和流式推送 |
| `frontend/` | React + Tailwind + shadcn/ui |
| `testdata/e2e/` | 端到端测试用的 Linux 服务器镜像和测试程序 |
| `design/` | 应用图标源文件与渲染脚本 |
| `screenshots/` | 界面截图，README 中引用 |

Agent 接入：侧栏底部的机器人图标里启用 MCP 服务，复制 `claude mcp add …` 命令即可。服务跑在应用进程内，只监听 `127.0.0.1:7789/mcp`（端口可在 config.json 的 `mcp.port` 修改），Berth 打开时可用。工具定义在 `services/mcp_tools.go`。同一处可打开「允许执行只读命令」，agent 便能用 `run_command` 在服务器上跑 cat、grep、tail、journalctl、sqlite3（自动加 `-readonly -safe`）等命令排查问题：命令按 POSIX sh 解析，只放行白名单里不能改动服务器的程序和参数（`core/readonly`），在服务器上以登录用户身份、nice 和超时运行，输出截断在 64 KiB。

环境变量 `BERTH_CONFIG` 可指定 config.json 的位置（默认在系统用户配置目录的 `Berth/` 下）。

## 测试

```sh
go test ./...                                   # 单元测试
BERTH_KEYRING_TEST=1 go test ./core/config      # 使用真实的系统钥匙串

# 端到端：一个运行 systemd + sshd 的容器，覆盖 root 和普通用户 deploy 两种模式
task e2e                                        # 构建并启动容器后运行，task e2e:stop 删除容器
```

调试构建可以从外部驱动窗口（执行 JS、截图、预设文件选择结果），不会进入正式包：

```sh
pnpm --dir frontend dev &
BERTH_CONFIG=/tmp/berth/config.json BERTH_MEMORY_SECRETS=1 \
  MYGO_DEV_URL=http://localhost:5173 go run -tags berthdebug .
curl -X POST --data 'return document.title' 127.0.0.1:7788/eval
curl 127.0.0.1:7788/capture -o shot.png
```
