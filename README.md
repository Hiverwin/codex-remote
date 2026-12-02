# Codex Remote

让本地电脑自动为 AutoDL、GPU 云容器或普通远程 Linux 配置网络、安装 Codex，并通过一条命令启动远端 Codex。

用户不需要理解 SSH 反向隧道、SOCKS5、HTTP CONNECT 或 Mihomo。向导会检测网络并选择合适方案。

## 它会自动完成什么

运行 `codex-remote setup` 后，工具会：

1. 解析 AutoDL 提供的 SSH 登录指令；
2. 使用真实 `https://api.openai.com/v1/responses` 请求检测远端、本机直连和本机代理；
3. 只接受 `401` 或 `2xx`，排除 `403`、`000`、超时、拒绝连接和 `5xx`；
4. 自动选择远端直连、本机网络出口或本机 HTTP/mixed/SOCKS5 代理；
5. 在远端独立保存适配器、PID、日志和状态；
6. 从 OpenAI 官方 GitHub Release 安装 Codex CLI，并尝试安装 `ripgrep`；
7. 在尚未登录时启动 `codex login --device-auth`；
8. 检测 Linux user namespace；只有用户确认后才启用 `danger-full-access` 兼容模式；
9. 保存非敏感配置，之后使用 `codex-remote open` 即可进入远端 Codex。

[OpenAI 官方示例](https://developers.openai.com/cookbook/examples/codex/using_goals_in_codex)使用 `npm install -g @openai/codex@latest` 安装 Codex。本工具优先使用[官方 Codex Release](https://github.com/openai/codex/releases)中的 Linux 独立二进制，避免 npm optional dependency 缺失和 Node 版本问题。远程设备代码登录使用官方实现支持的 [`codex login --device-auth`](https://github.com/openai/codex/blob/main/codex-rs/cli/src/login.rs)。

## 三种网络情况

| 检测结果 | 自动方案 | 本地要求 |
|---|---|---|
| 远端 Responses 返回 `401/2xx` | 远端直接运行 | 无 |
| 远端不可用，本机直连返回 `401/2xx` | SSH 动态 SOCKS + 内置 HTTP 适配器 | 本机网络保持可用 |
| 本机需要代理 | 转发本机 HTTP/mixed 或 SOCKS5 端口 | 代理软件保持运行 |

内置适配器只监听远端 `127.0.0.1`，不会暴露到公网，也不需要用户安装 Mihomo。

## 系统要求

本地电脑：

- macOS、Linux，或安装了 OpenSSH 的 Windows；
- `ssh`；
- 源码构建需要 Go 1.22 以上，下载 Release 二进制则不需要 Go。

远端容器：

- Linux x86_64 或 ARM64；
- OpenSSH 服务器允许 remote forwarding；
- `python3`。AutoDL 和常见机器学习容器通常已经具备；
- root 不是必需的。Codex 默认安装到 `~/.local/bin`。

## 安装

### 从源码构建

```bash
git clone https://github.com/Hiverwin/codex-remote.git
cd codex-remote
make test
make install
export PATH="$HOME/.local/bin:$PATH"
```

当前候选版本也可以直接在源码目录运行：

```bash
make build
./bin/codex-remote --version
```

### 从 GitHub Release 安装

正式发布后：

```bash
curl -fsSL https://raw.githubusercontent.com/Hiverwin/codex-remote/main/scripts/install.sh | sh
```

测试预发布版本时指定版本：

```bash
curl -fsSL https://raw.githubusercontent.com/Hiverwin/codex-remote/main/scripts/install.sh \
  | CODEX_REMOTE_VERSION=1.0.0-rc.1 sh
```

安装脚本会校验 Release 中的 SHA-256。Windows 用户可以从 Release 下载对应 `.zip`。

## 第一次使用

```bash
codex-remote setup
```

向导示例：

```text
[1/6] 粘贴 AutoDL SSH 登录指令: ssh -p 14171 root@example.com
[2/6] 远程项目目录 [~/autodl-tmp]:
[3/6] 正在检查真实 Responses 接口…
[4/6] 正在安装并检查远端 Codex、ripgrep 和网络适配器…
Codex 尚未登录。请在浏览器中完成下面的设备代码登录。
...
[6/6] ✓ 配置已保存
```

SSH 密码由系统 `ssh` 直接读取。Codex Remote 不接触、不打印、也不保存密码。

设备登录时，在本地浏览器打开 Codex 显示的网址并输入一次性代码。只有在 `codex login status` 显示未登录时，向导才会启动登录，不会覆盖已有登录态。

完成后：

```bash
# 先预览将执行的 SSH 命令
codex-remote open --dry-run

# 正式启动远端 Codex
codex-remote open
```

运行期间不要关闭这个本地终端，因为它承载 SSH 隧道。退出 Codex 后隧道会随 SSH 会话关闭。

## 命令

```bash
# 首次安装和配置
codex-remote setup

# 只读网络诊断
codex-remote doctor --ssh-command "ssh -p 14171 root@example.com"

# 查看已保存配置
codex-remote status

# 启动远端 Codex TUI
codex-remote open

# 启动继承相同网络环境的远端 app-server（stdio）
codex-remote app-server

# 修复适配器、缺失依赖或登录
codex-remote repair

# 同时更新到最新 Codex
codex-remote repair --upgrade

# 只删除本工具的适配器、状态、日志和本地配置
codex-remote uninstall
```

`uninstall` 不会删除 Codex、`ripgrep`、远端项目或 `~/.codex` 登录凭据。

## 手动指定本地代理

一般不需要。自动发现失败时，向导会询问代理地址。支持：

```text
127.0.0.1:7890
http://127.0.0.1:7890
socks5://127.0.0.1:7891
```

不写协议时按 HTTP/mixed 端口处理。为防止误用局域网服务，只接受 `localhost`、`127.0.0.0/8` 和 `::1`。

如果本机无需代理即可获得 `HTTP 401`，代理软件不需要开启；如果最终选择的是本机代理方案，使用 Codex 时代理软件必须保持运行。

## AutoDL 沙箱兼容

部分容器禁止非特权 user namespace，Codex 的 Linux 沙箱会在命令真正启动前失败。向导检测到这种情况后会解释风险并询问用户。

确认后，启动参数为：

```bash
codex --no-daemon \
  --sandbox danger-full-access \
  --ask-for-approval on-request
```

也可以显式配置：

```bash
codex-remote repair --sandbox-override
```

该模式会降低 Codex 在容器内部的隔离强度，因此不会默认开启。

## 文件位置

本地配置：

```text
macOS:  ~/Library/Application Support/codex-remote/config.json
Linux:  ~/.config/codex-remote/config.json
```

远端工具自有文件：

```text
~/.local/bin/codex                         Codex 独立二进制
~/.local/share/codex-remote/adapter.py    SOCKS→HTTP 适配器
~/.local/share/codex-remote/ensure-adapter.sh
~/.local/state/codex-remote/adapter.pid
~/.local/state/codex-remote/adapter.log
```

适配器修改前会创建时间戳备份；启动脚本通过 PID、进程命令行和原子锁防止重复进程。

## 安全边界

- 不保存 SSH 密码、代理订阅、OpenAI Token、设备代码或 `auth.json`；
- SSH 目标、端口、代理地址和远端目录都在执行前验证；
- 本地不使用 shell 拼接 SSH 参数；
- 远端用户输入使用 POSIX shell 引号；
- 代理适配器只监听回环地址；
- `danger-full-access` 必须明确确认；
- 卸载前必须输入确认文字或显式使用 `--yes`；
- 后台 PID 在复用或终止前会核对进程命令行，避免误杀其他进程。

## JSON 与退出码

所有主要命令支持全局 `--json`：

```bash
codex-remote --json doctor --ssh-command "ssh root@example.com"
codex-remote --json status
codex-remote --json open --dry-run
```

成功包络：

```json
{"ok":true,"command":"status","data":{}}
```

错误包络：

```json
{"ok":false,"error":{"code":"invalid_arguments","message":"..."}}
```

JSON 模式下 stdout 只输出 JSON，安装进度和设备登录提示发送到 stderr。输入、网络、登录或安装失败会返回非零退出码。

## 常见问题

### 明明填写了 `--ssh-command`，却说没有提供

错误：

```bash
codex-remote doctor \ --ssh-command "ssh root@example.com"
```

反斜杠后有空格。请使用一行命令，或者让 `\` 成为行末最后一个字符。最终版会直接识别并说明这个错误。

### `workspace routing discovery timed out`

先运行：

```bash
codex-remote repair
codex-remote open --dry-run
```

然后检查本地网络或代理是否仍在运行，以及远端日志：

```bash
ssh ... 'tail -n 100 ~/.local/state/codex-remote/adapter.log'
```

### 设备代码登录不可用

组织管理员可能禁用了 Codex CLI device-code authentication。请在 ChatGPT 工作区策略中允许设备代码登录，或使用组织批准的其他 Codex 登录方式。

## 开发与发布

```bash
make test
make vet
make build
go test -race ./...
```

CI 在 macOS 和 Linux 上运行测试、竞态检测、静态检查和构建。推送 `v*` 标签会生成 macOS、Linux 和 Windows 的 AMD64/ARM64 Release 文件及 `checksums.txt`。

项目采用 [MIT License](LICENSE)。安全问题请按 [SECURITY.md](SECURITY.md) 私下报告，不要在公开 Issue 中粘贴凭据。
