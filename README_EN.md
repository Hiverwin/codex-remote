# Codex Remote

[简体中文](README.md) | English

Run `codex-remote setup` on your computer, paste your SSH login command and choose a remote project directory. Complete ChatGPT authorization in the browser on first use. Run `codex-remote open` to start Codex on subsequent visits.

Use the tool where service access and SSH forwarding are permitted. OpenSSH may ask for your password. The wizard reuses your existing Codex login and asks for explicit consent if the remote host blocks the sandbox.

The wizard manages SSH tunnels and ports automatically. It checks direct connections first and then tests existing local proxies. It does not supply a proxy subscription.

## Network modes

| Probe result | Automatic plan | Local requirement |
|---|---|---|
| Remote Responses returns `401/2xx` | Run directly on the remote host | None |
| Remote unavailable, local direct returns `401/2xx` | SSH dynamic SOCKS plus the built-in HTTP adapter | Keep the local network available |
| The local computer requires a proxy | Forward the local HTTP/mixed or SOCKS5 port | Keep the proxy application running |

The built-in adapter listens only on remote `127.0.0.1`, is not exposed publicly, and does not require Mihomo.

## Requirements

Local computer:

- macOS, Linux, or Windows with OpenSSH;
- `ssh` and `curl`;
- Go 1.22 or newer only when building from source. Release binaries do not require Go.

Remote host:

- Linux x86_64 or ARM64;
- `curl`, plus remote forwarding and access to Linux `/proc` listener information for SSH tunnels;
- Python 3, available as either `python3` or `python`; common Miniconda, Anaconda, and `/opt/conda` locations are detected automatically;
- root is not required. Codex is installed under `~/.local/bin`.

## Installation

### Windows · PowerShell 5.1 or 7

Paste this line into **PowerShell on your computer** to install the v1.0.0-rc.5 preview. If you need a proxy to reach GitHub, start it first.

```powershell
Invoke-RestMethod -UseBasicParsing https://raw.githubusercontent.com/Hiverwin/codex-remote/v1.0.0-rc.5/scripts/install.ps1 | Invoke-Expression
```

The [installer](https://github.com/Hiverwin/codex-remote/blob/v1.0.0-rc.5/scripts/install.ps1) selects x64 or ARM64, verifies SHA-256, extracts the executable to `%LOCALAPPDATA%\Programs\codex-remote`, and updates PATH for the current window and your user account. No administrator privileges are required.

Run `codex-remote setup` in the same window, then `codex-remote open`. If `ssh.exe` is missing, install **OpenSSH Client** under Windows Optional Features. Windows opens separate SSH connections for checks, setup and launch. Password authentication can prompt more than once. Your existing ChatGPT login is reused.

### macOS / Linux

Run these commands on your Mac or Linux computer. The installer checks the SHA-256 digest of the download.

```bash
curl -fsSL https://raw.githubusercontent.com/Hiverwin/codex-remote/v1.0.0-rc.5/scripts/install.sh | CODEX_REMOTE_VERSION=1.0.0-rc.5 sh
export PATH="$HOME/.local/bin:$PATH"
codex-remote --version
```

Manual downloads for all platforms are available on the [preview release page](https://github.com/Hiverwin/codex-remote/releases/tag/v1.0.0-rc.5).

### Build from source

```bash
git clone https://github.com/Hiverwin/codex-remote.git
cd codex-remote
make test
make install
export PATH="$HOME/.local/bin:$PATH"
```

Run a release candidate directly from the source directory:

```bash
make build
./bin/codex-remote --version
```

## Language

The CLI checks `LC_ALL`, `LC_MESSAGES`, and `LANG` to select Chinese or English. It falls back to Chinese when the locale is inconclusive. Override it for one command:

```bash
codex-remote --lang en setup
codex-remote --lang zh setup
```

Set a persistent preference:

```bash
export CODEX_REMOTE_LANG=en  # or zh
```

In PowerShell, use `$env:CODEX_REMOTE_LANG = 'en'` or `'zh'` for the current window.

Language selection changes human-facing text only. JSON field names, error codes, and exit codes remain stable.

## First setup

```bash
codex-remote --lang en setup
```

```text
[1/6] Paste the AutoDL SSH command: ssh -p 14171 root@example.com
[2/6] Remote project directory [~/autodl-tmp]:
[3/6] Checking the real Responses endpoint…
Using this computer’s network. SSH builds the tunnel automatically. No proxy input needed.
[4/6] Installing and checking remote Codex, ripgrep, and the network adapter…
...
[6/6] ✓ Configuration saved. Run codex-remote open to start.
```

Press Enter to accept `~/autodl-tmp` or enter a path on the server. When prompted, open the URL shown by Codex and enter the one-time device code. OpenSSH handles passwords directly.

Setup checks Codex and its companion executables and attempts to repair missing components. After login it verifies the remote shell, directory access and temporary file I/O, then removes the test file. These checks require no model request or manual checklist.

```bash
codex-remote open
```

Keep the local terminal open. When a tunnel is needed, `open` manages it for the lifetime of the SSH session.

## Open the remote directory in VS Code

Use `codex-remote open` for a terminal-only session. To browse and edit the server files in VS Code, run:

```bash
codex-remote vscode --alias autodl-codex
```

The command backs up `~/.ssh/config` before adding an idempotent managed Remote-SSH host with the required reverse forwarding. Install Microsoft's `Remote - SSH` extension, connect to `autodl-codex`, and open the remote project directory selected during setup.

VS Code integrated terminals check the SSH forward, start the adapter if needed and then load proxy settings. If the container blocks process inspection, the terminal displays a warning and keeps the existing settings. Do not run `codex-remote open` at the same time as the VS Code connection because both would claim the same remote forwarding port. After upgrading an installation configured by an older release, run `codex-remote repair` once.

## Commands

```bash
# Initial setup
codex-remote setup

# Read-only network diagnosis
codex-remote doctor --ssh-command "ssh -p 14171 root@example.com"

# Display saved configuration
codex-remote status

# Launch the remote Codex TUI
codex-remote open

# Configure VS Code Remote-SSH for the remote directory
codex-remote vscode --alias autodl-codex

# Launch a remote app-server over stdio with the same network environment
codex-remote app-server

# Repair the adapter, missing dependencies, or login
codex-remote repair

# Also upgrade Codex
codex-remote repair --upgrade

# Remove only this tool's adapter, state, logs, and local configuration
codex-remote uninstall
```

`uninstall` preserves Codex, `ripgrep`, remote projects, and `~/.codex` login credentials.

## Network and proxy setup

Setup checks direct access from the server, then direct access from this computer and finally local proxies. It submits an empty JSON request without credentials to `https://api.openai.com/v1/responses`. Only `401` or `2xx` indicates reachability. A successful network probe says nothing about account authorization or tool execution.

If no route works, the wizard offers two choices and returns to them after a failed attempt.

```text
  1) Find a local proxy automatically
  2) Enter a local proxy URL
Choose [1/2, Enter for automatic]
```

1. **Automatic discovery**. Start your existing proxy app, then press Enter. The wizard rechecks local connectivity, environment variables, manual system settings and common ports. It tests actual requests. Supported system settings include macOS, Windows per-user settings and GNOME on Linux. PAC scripts are not executed.
2. **Manual entry**. In your local proxy app settings, find the Mixed, HTTP or SOCKS5 port. For example, enter `http://127.0.0.1:7890` for a mixed port of `7890` or `socks5h://127.0.0.1:7891` for a SOCKS5 port of `7891`. A port alone or `127.0.0.1:PORT` tries HTTP first and then SOCKS5.

Use loopback addresses only. Keep credentials, subscription URLs and SSH ports out of this field. Scripts can use `setup --proxy URL` to set a candidate when direct access fails. JSON mode never displays the menu.

| Location | Example | Purpose |
|---|---|---|
| Local proxy app | `http://127.0.0.1:7890` | Needed only if the selected route uses an existing proxy |
| Remote SOCKS5 listener | `127.0.0.1:17890` | SSH dynamic forwarding or a forward to the local SOCKS5 app |
| Remote HTTP endpoint | `127.0.0.1:17891` | The adapter for SOCKS5 routes or a direct SSH forward for HTTP proxies |

Loopback refers to the machine where the address is used. Leave remote port `17890` out of the local proxy prompt. Run `codex-remote status` for actual values. When switching to HTTP forwarding, setup checks port `17892` if the previous managed adapter still owns the default HTTP port.

### Port already in use

Close the previous `open` session, VS Code Remote-SSH connection or manual tunnel and retry. The tool will not stop or reuse unknown listeners. Run `codex-remote doctor` to check routes, proxy sources and saved remote ports. An active tunnel normally appears as a busy port. If the local proxy port changed, rerun `codex-remote setup`.

## AutoDL sandbox compatibility

Some containers prohibit unprivileged user namespaces, causing the Codex Linux sandbox to fail before a command starts. The guide explains the risk and asks for confirmation when this condition is detected.

After confirmation, Codex starts with:

```bash
codex --no-daemon \
  --sandbox danger-full-access \
  --ask-for-approval on-request
```

You can also configure it explicitly:

```bash
codex-remote repair --sandbox-override
```

Compatibility mode lets Codex modify files outside the project with the SSH user's permissions. Take particular care when using root. With `on-request`, Codex decides when to ask for approval.

The wizard requires an explicit `y` or `yes`. It asks again on blank or invalid input and leaves the local configuration unchanged if input ends unexpectedly. After saving, `open` and `repair` reuse your choice.

### Chat works but directory tools fail to start

Press F2 to view the Codex warning. If `codex-code-mode-host` or `codex-exec-server` is missing, exit the session and run `codex-remote repair` followed by `codex-remote open` locally. Repair checks both helpers alongside the resolved CLI executable. When a helper is missing and the installed version is recognized, repair downloads the matching official package, verifies its SHA-256 checksum and backs up the existing binaries. Use `--upgrade` to request a newer release.

For a live tool check, close any session using the tunnel and run `codex-remote doctor --verify-tools` locally. This uses the saved target and permissions and spends one ephemeral Codex session against your allowance. The diagnostic checks actual shell execution events, directory access and temporary file I/O. Its command discards the directory listing and does not supply project files to the model. Ordinary `doctor` and `setup` do not make this model request.

## File locations

Local configuration:

```text
macOS:  ~/Library/Application Support/codex-remote/config.json
Linux:  ~/.config/codex-remote/config.json
Windows: %APPDATA%\codex-remote\config.json
```

Tool-owned remote files:

```text
~/.local/bin/codex                         Standalone Codex binary
~/.local/bin/codex-code-mode-host          Codex command-execution companion
~/.local/bin/codex-exec-server             Codex execution server
~/.local/share/codex-remote/adapter.py    SOCKS-to-HTTP adapter
~/.local/share/codex-remote/ensure-adapter.sh
~/.local/share/codex-remote/env.sh         Remote terminal proxy environment
~/.local/state/codex-remote/adapter.pid
~/.local/state/codex-remote/adapter.log
```

The adapter is backed up before modification. PID validation, process-command checks, and an atomic lock prevent duplicate helpers and accidental termination of unrelated processes.

## Security boundaries

- SSH passwords, proxy subscriptions, OpenAI tokens, device codes, and `auth.json` are never stored.
- SSH targets, ports, proxy addresses, and remote directories are validated before execution.
- Local SSH arguments are not assembled through a shell.
- Remote user input is POSIX-shell quoted.
- The proxy adapter listens only on loopback.
- `danger-full-access` requires explicit confirmation.
- Uninstall requires typed confirmation or `--yes`.
- A background PID is checked against its process command before reuse or termination.

## JSON and exit codes

All major commands support the global `--json` option:

```bash
codex-remote --json doctor --ssh-command "ssh root@example.com"
codex-remote --json status
codex-remote --json open --dry-run
```

Success envelope:

```json
{"ok":true,"command":"status","data":{}}
```

Error envelope:

```json
{"ok":false,"error":{"code":"invalid_arguments","message":"..."}}
```

In JSON mode, stdout contains JSON only. Installation progress and device-login guidance go to stderr. Invalid input, network failures, login failures, and installation failures return non-zero exit codes.

## Troubleshooting

### `--ssh-command` appears to be missing

Incorrect:

```bash
codex-remote doctor \ --ssh-command "ssh root@example.com"
```

The backslash is followed by a space. Use a single line, or make `\` the final character on the continued line. The CLI detects this mistake and explains it directly.

### `workspace routing discovery timed out`

Run:

```bash
codex-remote repair
codex-remote open --dry-run
```

Then check whether the selected local network or proxy is still available and inspect the remote log:

```bash
ssh ... 'tail -n 100 ~/.local/state/codex-remote/adapter.log'
```

### Device-code login is unavailable

An organization administrator may have disabled Codex CLI device-code authentication. Enable it in the ChatGPT workspace policy or use another organization-approved Codex login method.

## Development and release

```bash
make test
make vet
make build
go test -race ./...
```

CI runs the full suite and race detection on macOS and Linux. Windows checks cover the client, native OpenSSH, curl, and both PowerShell installers. Releases include AMD64/ARM64 archives for all three platforms and `checksums.txt`. A Windows runner then verifies the public install command.

The project uses the [MIT License](LICENSE). Report security issues privately as described in [SECURITY.md](SECURITY.md); never paste credentials into a public issue.
