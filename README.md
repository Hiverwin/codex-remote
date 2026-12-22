# Codex Remote

简体中文 | [English](README_EN.md)

在本机运行 `codex-remote setup`，粘贴 SSH 登录指令，填写远端项目目录。首次使用时，按提示在浏览器中授权 ChatGPT。以后运行 `codex-remote open` 即可。

请在符合服务使用要求、允许 SSH 转发的环境中使用。已有登录会自动复用。SSH 如需密码，由系统直接询问。如果远端禁止 Codex 沙箱，向导会单独说明权限风险，等待你确认。

**无需手动建隧道，也不用提前找代理端口。** 向导优先选择可用的直连方式，必要时再检测本机已有代理。工具不提供代理服务或订阅。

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
- `ssh` 和 `curl`；
- 源码构建需要 Go 1.22 以上，下载 Release 二进制则不需要 Go。

远端容器：

- Linux x86_64 或 ARM64；
- 安装 `curl`。使用隧道时，OpenSSH 服务器需要允许远端转发，并允许读取本用户的 Linux `/proc` 监听信息；
- Python 3。命令名可以是 `python3` 或 `python`；工具也会自动检查常见的 Miniconda、Anaconda 和 `/opt/conda` 路径；
- root 不是必需的。Codex 默认安装到 `~/.local/bin`。

## 安装

### Windows · PowerShell 5.1 或 7

在**本机 PowerShell** 粘贴这一行即可安装 v1.0.0-rc.5 预发布版。若本机需要代理才能访问 GitHub，请先开启代理。

```powershell
Invoke-RestMethod -UseBasicParsing https://raw.githubusercontent.com/Hiverwin/codex-remote/v1.0.0-rc.5/scripts/install.ps1 | Invoke-Expression
```

脚本自动选择 x64 或 ARM64 安装包，校验 SHA-256，解压到 `%LOCALAPPDATA%\Programs\codex-remote`，并加入当前窗口和用户的 PATH。无需管理员权限。可先[查看安装脚本](https://github.com/Hiverwin/codex-remote/blob/v1.0.0-rc.5/scripts/install.ps1)。

在同一窗口运行 `codex-remote setup`，配置完成后运行 `codex-remote open`。如果提示缺少 `ssh.exe`，在 Windows「可选功能」中安装「OpenSSH 客户端」。Windows 版会为网络检查、安装和启动分别建立 SSH 连接，使用密码登录时可能需要输入多次。已有的 ChatGPT 授权会复用。

### macOS / Linux

在 Mac 或 Linux 的本机终端运行以下命令。脚本会校验安装包的 SHA-256。

```bash
curl -fsSL https://raw.githubusercontent.com/Hiverwin/codex-remote/v1.0.0-rc.5/scripts/install.sh | CODEX_REMOTE_VERSION=1.0.0-rc.5 sh
export PATH="$HOME/.local/bin:$PATH"
codex-remote --version
```

各平台也可从[预发布页面](https://github.com/Hiverwin/codex-remote/releases/tag/v1.0.0-rc.5)手动下载安装包。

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

## 语言

CLI 会读取 `LC_ALL`、`LC_MESSAGES` 和 `LANG` 自动选择中文或英文；无法判断时默认使用中文。也可以显式指定：

```bash
codex-remote --lang zh setup
codex-remote --lang en setup
```

如需长期固定语言：

```bash
export CODEX_REMOTE_LANG=zh  # 或 en
```

PowerShell 当前窗口可用 `$env:CODEX_REMOTE_LANG = 'zh'` 或 `'en'`。

语言选项只改变面向用户的提示。`--json` 的字段名、错误码和退出码保持稳定。

## 第一次使用

```bash
codex-remote setup
```

```text
[1/6] 粘贴 AutoDL SSH 登录指令: ssh -p 14171 root@example.com
[2/6] 远程项目目录 [~/autodl-tmp]:
[3/6] 正在检查真实 Responses 接口…
使用本机网络，自动建立 SSH 隧道，无需填写代理。
[4/6] 正在安装并检查远端 Codex、ripgrep 和网络适配器…
...
[6/6] ✓ 配置已保存。运行 codex-remote open 即可启动。
```

目录一栏直接回车会使用 `~/autodl-tmp`。请填写服务器上的路径。首次登录时，打开远端 Codex 给出的网址并输入一次性设备代码。工具不保存 SSH 密码或 ChatGPT 凭据。

安装时会检查 Codex 及配套执行程序，缺失时尝试修复。登录后自动检查远端 Shell、项目目录读取和临时文件读写，测试文件随后删除。基础检查不调用模型，也不需要手工验收。

```bash
codex-remote open
```

需要隧道时，`open` 自动建立转发。保持本地窗口开启，退出 Codex 后隧道随会话关闭。

## 在 VS Code 中打开远端目录

`codex-remote open` 适合直接使用终端界面；如果希望 VS Code 同时浏览和编辑服务器文件，运行：

```bash
codex-remote vscode --alias autodl-codex
```

该命令会在修改前备份 `~/.ssh/config`，然后写入一个受管的 Remote-SSH Host。配置包含当前 SSH 地址、端口和网络方案所需的反向转发；重复运行只会更新同一受管块。

随后在 VS Code 中：

1. 安装 Microsoft `Remote - SSH` 扩展；
2. 运行 `Remote-SSH: Connect to Host...`；
3. 选择 `autodl-codex`；
4. 打开 setup 时填写的远端项目目录；
5. 在 VS Code 的远端终端中运行 Codex。

远端 VS Code 集成终端会检查 SSH 转发，再按需启动适配器并加载代理。如果容器限制读取进程信息，工具会提示无法验证转发，保留原代理设置。请勿同时运行 `codex-remote open` 和 VS Code 连接，否则两者会争用同一个远端转发端口。使用旧版本完成过 setup 的用户，升级后先运行一次 `codex-remote repair`。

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

# 配置 VS Code Remote-SSH，并在 VS Code 中浏览远端目录
codex-remote vscode --alias autodl-codex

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

## 网络与代理

向导依次检查远端直连、本机直连和本机代理。检测向 `https://api.openai.com/v1/responses` 发送不含密钥的空请求。`401` 表示接口可达，`2xx` 也通过。`403`、`000`、`5xx`、超时或连接失败均不通过。网络可达性与账号授权、工具操作能力分别检查。

如果没有可用连接，向导只显示两项。失败后仍可重新选择。

```text
  1) 自动查找本机代理
  2) 手动输入本机代理 URL
请选择 [1/2，回车自动查找]
```

1. **自动查找**。打开已有的本机代理软件，回车重试。工具重新检查本机直连、代理环境变量、系统手动代理和常用端口，通过实际请求验证。支持 macOS、Windows 当前用户设置和 Linux GNOME，不执行 PAC 脚本。
2. **手动输入**。在本机代理软件的设置中找“混合端口（Mixed）”“HTTP”或“SOCKS5”。例如混合端口显示 `7890`，填写 `http://127.0.0.1:7890`。SOCKS5 端口为 `7891` 时可填 `socks5h://127.0.0.1:7891`。只填端口号或 `127.0.0.1:端口` 时，会依次尝试 HTTP 和 SOCKS5。以软件实际显示的值为准。

只接受本机回环地址，不要输入订阅链接、密码或 SSH 登录端口。若没有本机代理，请检查可用网络。脚本可用 `setup --proxy URL` 在直连不可用时指定候选，`--json` 模式不会显示交互菜单。

| 位置 | 地址示例 | 用途 |
|---|---|---|
| 本机代理 | `http://127.0.0.1:7890` | 由本机代理软件提供，仅选用代理模式时需要 |
| 远端 SOCKS5 | `127.0.0.1:17890` | SSH 自动监听，使用本机网络或转发本机 SOCKS5 |
| 远端 HTTP | `127.0.0.1:17891` | 供 Codex 使用。SOCKS5 模式使用 HTTP 适配器，HTTP 模式由 SSH 直接转发 |

`127.0.0.1` 指当前这台机器。远端的 `17890` 不需要填到本机代理输入框。运行 `codex-remote status` 查看实际地址和端口。切换到 HTTP 模式时，如原适配器仍占用默认 HTTP 端口，工具会检查备用端口 `17892`。

### 提示端口已占用

请先确认是否已在使用 `open`、VS Code Remote-SSH 或手动隧道。退出相应连接后再试。程序不会关闭或复用身份不明的服务。运行 `codex-remote doctor` 查看网络检测结果、代理来源及已保存的远端端口是否占用。正在使用的隧道会显示为占用，这不影响当前连接。若本机代理端口发生变化，重新运行 `codex-remote setup`。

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

兼容模式允许 Codex 以 SSH 用户的权限修改项目外的文件。使用 root 时尤其需要注意。`on-request` 由 Codex 决定何时询问，不保证每条命令都需要批准。

向导只接受明确的 `y` 或 `yes` 授权。空行或无效输入会重新询问，输入中断会保留原有本地配置。成功保存后，`open` 和 `repair` 会沿用选择。

### 能聊天，但查看目录时工具启动失败

按 F2 查看 Codex 警告。如果提示缺少 `codex-code-mode-host` 或 `codex-exec-server`，先退出当前 Codex，在本地依次运行 `codex-remote repair` 和 `codex-remote open`。修复会检查主程序实际所在目录中的两个辅助程序。缺少组件且可识别已装版本时，会下载该版本的官方包，核对 SHA-256 并备份原程序。需要升级时再加 `--upgrade`。

需要确认 Codex 自身的工具能否工作时，关闭正在占用隧道的会话，在本机运行 `codex-remote doctor --verify-tools`。它使用已保存的目标和权限，发起一次会消耗额度的临时 Codex 会话，核对真实命令执行记录、目录访问和临时文件读写结果。检查命令丢弃目录列表，不向模型提供项目文件内容。普通 `doctor` 和 `setup` 不发起此模型调用。

## 文件位置

本地配置：

```text
macOS:  ~/Library/Application Support/codex-remote/config.json
Linux:  ~/.config/codex-remote/config.json
Windows: %APPDATA%\codex-remote\config.json
```

远端工具自有文件：

```text
~/.local/bin/codex                         Codex 独立二进制
~/.local/bin/codex-code-mode-host          Codex 命令执行辅助程序
~/.local/bin/codex-exec-server             Codex 执行服务
~/.local/share/codex-remote/adapter.py    SOCKS→HTTP 适配器
~/.local/share/codex-remote/ensure-adapter.sh
~/.local/share/codex-remote/env.sh         远端终端代理环境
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

CI 在 macOS 和 Linux 上运行全量测试和竞态检测，在 Windows 上检查客户端、原生 OpenSSH、curl 和两版 PowerShell 的安装流程。发布时生成三个平台的 AMD64/ARM64 安装包及 `checksums.txt`，随后在 Windows 上验证公开安装命令。

项目采用 [MIT License](LICENSE)。安全问题请按 [SECURITY.md](SECURITY.md) 私下报告，不要在公开 Issue 中粘贴凭据。
