# Rally

[English](README.md) | [简体中文](README.zh-CN.md)

**跨工具、跨账号、跨机器的 AI 编程智能体协作工具。**

Rally 让一个**将（lead）**带着多个**兵（worker）**，分处 Claude Code、Codex、Antigravity 等不同工具时，只靠一条命令行就能像小组一样并行协作。将和每个兵之间有一条**线（line）**，每条线上恰好一个**球（ball）**表示轮到谁动；空闲会话挂着 `rally wait` 等信，期间模型不动、不耗额度。

```text
   机器 A（本机 Mac）         机器 B（远端云端 Linux）       机器 C（另一台开发机）
   Claude Code · 账号 1       Claude Code / Codex            Antigravity · 账号 2
         [将 lead]                [兵 worker A]                  [兵 worker B]
             \                        |                        /
              \                       |                       /
               +----▶  Rally 服务器（内网 / VPN / Tailscale / TLS 反代）  ◀----+

   将 ── assign  （派单）──▶ 兵   （球 → 兵）
   兵 ── ask     （问）  ──▶ 将   （球 → 将）
   将 ── reply   （答复）──▶ 兵   （球 → 兵）
   兵 ── deliver （交付）──▶ 将   （球 → 将）
   将 ── accept  （验收）──▶ 兵   （球 → 兵）
```

> **现状（`v0.1.0`）**：单一 Go 可执行文件、纯 Go SQLite、明文 HTTP。有意保持极简——不做 Web 页面、不做复杂工作流引擎、不在运行时静默自动更新。设计取舍见 [docs/design.md](docs/design.md)。

## 它解决什么问题

多个 AI 智能体并行干活时，常见麻烦有三个：

- 不在同一个工具里，没有共享对话窗口可以喊话；
- 会话是回合制的，空闲时不会自己去看有没有新消息；
- 来回多了说不清现在轮到谁，容易两边干等或同时改错。

Rally 用三个最小原语解决：

1. **有类型的信**：`rally send --type ... --body-file ...` 发信，`rally read` 读信。8 种类型（`assign` / `reply` / `revise` / `accept` / `announce` / `ask` / `deliver` / `note`）决定球怎么转。
2. **每条线一个球**：服务器在存信的同一个 SQLite 事务里转球，不靠人工记状态。
3. **挂起等信**：`rally wait` 阻塞等待，直到有新信、会话结束或挂满上限。Claude Code 和 Antigravity 加 `--limit 45m` 放后台；Codex 不加 `--limit`（最长约 9 分钟）放前台。

完整词表见 [GLOSSARY.zh-CN.md](GLOSSARY.zh-CN.md)。

## 跨机器、跨账号、跨工具协作

Rally 既支持把不同工具（Claude Code、Codex、Antigravity）混搭组队，也天然支持**在不同机器、不同账号上跑的同款或不同款 Harness** 一起协作——例如你本机 Mac 上的 Claude Code 当将，同时调度远端云主机上另一个账号的 Claude Code，以及另一台开发机上的 Codex 或 Antigravity 并行干活：

- **零外部控制面**：每台机器各自独立运行会话、各自连同一台 Rally 服务器即可，不需要共享终端、不用 SSH 编排，也不用部署跨机注入 prompt 的守护进程。
- **远端机最小权限接入**：在远端机或临时机器上装机时不加 `--key-file`，机器上不留开轮口令，只能凭你发给它的单轮链接加入——开不了新轮，也看不到其他轮。
- **一条链接随处可用**：把 Rally 服务器放在内网、VPN / 组网工具（如 Tailscale / WireGuard）或受控的 HTTPS 反向代理后，将生成的链接贴到哪台机器都能直接加入。

## 2 分钟本机试用

在单独的终端中启动本地服务器（写成 IP 的本机回环地址如 `127.0.0.1` 不需要加入白名单）：

```sh
RALLY_KEY=local-dev-key rally serve --listen 127.0.0.1:8080 --data ./rally.db
```

在将所在的终端（终端 1）中，为试用口令创建独立的临时 HOME，再开一轮。不会修改已有的 `~/.config/rally/keys` 或服务器配置；临时 HOME 仅对本次 `rally open` 生效：

```sh
demo_home="$(mktemp -d "${TMPDIR:-/tmp}/rally-demo.XXXXXX")" &&
  mkdir -p "$demo_home/.config/rally" &&
  (umask 077; printf 'http://127.0.0.1:8080 local-dev-key\n' > "$demo_home/.config/rally/keys") &&
  HOME="$demo_home" rally open --server http://127.0.0.1:8080 --name lead
# 会输出 Link: http://127.0.0.1:8080/rounds/<id>
# 会输出 Credential: <lead-cred>
```

终端 2 加入（兵）：

```sh
rally join --link http://127.0.0.1:8080/rounds/<id> --name alice
# 会输出 Credential: <alice-cred>
```

派单、等信、读信、交付、看状态、关轮：

```sh
echo "Implement feature X and report test output." > /tmp/msg.txt
rally send --as <lead-cred> --type assign --to alice --body-file /tmp/msg.txt

rally wait --as <alice-cred>
rally read --as <alice-cred>

echo "Done. go test ./... passed." > /tmp/deliver.txt
rally send --as <alice-cred> --type deliver --body-file /tmp/deliver.txt

rally read --as <lead-cred>
rally status --as <lead-cred>
rally close --as <lead-cred>
```

会话重启后，用同样的链接和原来的名字再执行一次 `rally join` 即可：角色、球权和未读消息都跟着名字回来，旧凭据随即作废。

## 安装

### 支持平台

[GitHub Releases](https://github.com/DoNotBugPlz/rally/releases) 提供以下 4 个平台的预编译文件：

- `darwin-arm64`（Apple 芯片 macOS）
- `darwin-amd64`（Intel macOS）
- `linux-amd64`（x86_64 Linux）
- `linux-arm64`（arm64 Linux）

`v0.1.0` 暂不支持 Windows。

> **验证范围说明**：`darwin-arm64` 与 `linux-amd64` 经过实际运行验证；`darwin-amd64` 与 `linux-arm64` 已在 CI 中完成交叉编译与构建校验，欢迎反馈实际运行情况。

### 方式一：装机脚本（推荐，自动装三家插件）

在终端中手动运行：

```sh
git clone https://github.com/DoNotBugPlz/rally.git && cd rally
sh scripts/setup-machine.sh --server http://<你的服务器>
```

只有需要**开一轮**的机器才在对应 `--server` 后紧跟 `--key-file`（只凭链接加入的机器不加）：

```sh
sh scripts/setup-machine.sh --server http://<你的服务器> --key-file ~/rally-key.txt
```

脚本会：

1. 按 `VERSION` 从 GitHub Releases 下载对应平台的二进制与 `checksums.txt`，校验 SHA256 通过后原子安装到 `~/.local/bin/rally`（哈希不符直接失败，不动旧文件）。
2. 自动识别本机安装的 Claude Code、Codex、Antigravity CLI，安装 `rally` 插件，并先备份原配置到 `~/.config/rally/backup/<时间>/`，再添加免确认放行规则。
3. 把 `--server` 写入 `~/.config/rally/servers`，给了 `--key-file` 的以 `0600` 权限写入 `~/.config/rally/keys`。
4. 用 `rally status` 实连一次服务器，确认对面是真正的 Rally 服务。

常用参数：

- `--dry-run`：只打印操作计划，不改文件、不联网。
- `--version <ver>`：指定安装的 Release 版本。
- `--release-base <url>`：弱网或内网环境下指定镜像源。
- `--bin-file <path>`：离线安装本地已下载的二进制。

### 方式二：直接从 Releases 下载单文件

去 [Releases](https://github.com/DoNotBugPlz/rally/releases) 下载 `rally-<os>-<arch>` 和 `checksums.txt`，校验 SHA256 后放到 `~/.local/bin/rally`（确保在 `PATH` 上）。

### 方式三：源码安装（Go 1.27+）

```sh
go install github.com/DoNotBugPlz/rally/cmd/rally@latest
```

注意确保 `$(go env GOPATH)/bin` 与 `~/.local/bin/rally` 不要互相覆盖冲突。

### 升级与卸载

Rally **绝不在运行时自动联网下载或替换可执行文件**。升级请手动执行 `git pull && sh scripts/setup-machine.sh ...`，或从 Releases 手动下载新版本替换 `~/.local/bin/rally`。

卸载：

- 删除 `~/.local/bin/rally`（按需删除 `~/.config/rally/servers` 和 `~/.config/rally/keys`）。
- Claude Code：`claude plugin uninstall --scope user rally@rally`、`claude plugin marketplace remove --scope user rally`，再从 `~/.claude/settings.json` 删除 `"Bash(rally *)"`。
- Codex：`codex plugin remove rally@rally`、`codex plugin marketplace remove rally`，再从 `~/.codex/rules/rally.rules` 删除 `prefix_rule(pattern=["rally"], decision="allow")`。
- Antigravity CLI：`agy plugin uninstall rally`，再从 `~/.gemini/antigravity-cli/settings.json` 删除 `"command(rally)"`。

## 命令一览

| 命令 | 说明 |
|---|---|
| `open` | 开一轮，开的人是将（需本机配置开轮口令） |
| `join` | 凭链接和名字加入一轮（同名再加入会顶掉旧会话） |
| `send` | 发信，正文从 `--body-file` 读取 |
| `read` | 读未读消息（两阶段确认，至少投递一次） |
| `wait` | 阻塞等信，直到新信到达、会话结束或超时 |
| `status` | 查看在场成员、持球人、是否在听、读到哪和最近往来 |
| `leave` | 退出一轮（兵自己退；将用 `--for <worker>` 替兵退） |
| `clean` | 清理全部消息（`--all`）或单封消息（`--letter <id>`）（仅将） |
| `close` | 关一轮，清掉所有线和球并唤醒所有等信（仅将） |
| `serve` | 运行 Rally HTTP 服务器（SQLite 存储） |
| `version` | 输出版本号 |

参数细节看 `rally <command> -h`。

## 信的类型与转球规则

| 英文类型 | 中文含义 | 发送者 | 收件人 | 发出后球去哪 |
|---|---|---|---|---|
| `assign` | 派单 | 将 | 兵（`--to`） | 兵（`--keep-ball` 可留球） |
| `reply` | 答复 | 将 | 兵（`--to`） | 兵（`--keep-ball` 可留球） |
| `revise` | 退回修改 | 将 | 兵（`--to`） | 兵（`--keep-ball` 可留球） |
| `accept` | 验收通过 | 将 | 兵（`--to`） | 兵（`--keep-ball` 可留球） |
| `announce` | 通知 | 将 | 当前全体在场成员 | 不动 |
| `ask` | 问 | 兵 | 将 | 将（`--keep-ball` 可留球） |
| `deliver` | 交付 | 兵 | 将 | 将（`--keep-ball` 可留球） |
| `note` | 备注 | 双方 | 对方 | 不动 |

需要对方优先处理时，可在正文开头写 `URGENT` 或 `急`（协作约定，不是消息类型）。

## 安全与信任边界

1. **免确认放行与沙箱**：Codex 和 Antigravity 的沙箱默认禁网，必须将 `rally` 加入免确认放行名单才能连到服务器。
2. **服务器白名单**：由于 `rally` 在沙箱外免确认运行，它只连接写入 `~/.config/rally/servers` 的服务器（直连数字回环 IP `127.0.0.1` / `[::1]` 免列，重定向目标一律校验）。`rally` 有意不提供修改白名单的子命令。
3. **口令与链接隔离**：开轮口令（`~/.config/rally/keys`）仅 `rally open` 使用；分享的链接和会话凭据不含口令，且仅通向单轮。
4. **明文 HTTP**：`rally serve` 只走明文 HTTP。**切勿直接暴露到公网**，请在 localhost、内网/VPN（如 Tailscale/WireGuard）或套了 HTTPS 的反向代理后使用，详见 [deploy/README.zh-CN.md](deploy/README.zh-CN.md)。
5. **已知限制**：若宿主工具允许带环境变量前缀（如 `HOME=... rally ...`）命中放行规则，会绕过基于家目录的白名单；`rally serve --listen 0.0.0.0:<port>` 也是一条裸 `rally` 命令。请仅在信任宿主权限规则的环境使用。

## 兼容说明

`v0.1.x` 客户端面向 `v0.1.x` 服务器验证。服务端启动时校验 SQLite `PRAGMA user_version`，遇到不兼容的旧库会立即拒绝启动。

## 开发与许可

```sh
go test -count=1 ./...
sh scripts/build-release.sh dist
```

欢迎提交 Issue / PR，动手前请先看 [CONTRIBUTING.md](CONTRIBUTING.md) 与 [docs/design.md](docs/design.md)。安全漏洞请走 [SECURITY.md](SECURITY.md)。

本项目采用 [MIT](LICENSE) 协议，静态链接的第三方 Go 模块声明见 [THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt)。
