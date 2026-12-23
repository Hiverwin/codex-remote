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

The one-line installers below download the published **rc.5** packages. To try the **rc.6** remote terminal launcher and `codex-remote tunnel`, [build from source](#build-from-source).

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

## First setup

This example shows rc.6. In rc.5, setup ends with a prompt to run `codex-remote open`.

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
[6/6] ✓ Configuration saved.
Run codex-remote open locally, or follow the steps below to use a remote terminal.
Keep codex-remote tunnel running locally or reuse an existing SSH forward.
In a new remote terminal, go to ~/autodl-tmp and run codex, or use codex resume to continue a session.
```

Press Enter to accept `~/autodl-tmp` or enter a path on the server. When prompted, open the URL shown by Codex and enter the one-time device code. OpenSSH handles passwords directly.

Setup checks Codex and its companion executables and attempts to repair missing components. After login it verifies the remote shell, directory access and temporary file I/O, then removes the test file. These checks require no model request or manual checklist.

```bash
codex-remote open
```

Keep the local terminal open. When a tunnel is needed, `open` manages it for the lifetime of the SSH session.

## Run Codex in a server terminal (rc.6 source build)

New installations configure Bash and Zsh during `setup`. If upgrading from an earlier version, close any connections using the forwarding ports and run `codex-remote repair` once on your computer.

1. **On your computer**, run `codex-remote tunnel` and keep the window open if the server needs your network. Skip this step for direct remote access or an existing SSH forward for this configuration. Multiple terminals can share one tunnel.
2. **On the server**, open a new SSH or VS Code remote terminal, go to your project and choose a command.

```bash
codex                # Start a conversation
codex resume         # Pick a saved conversation
codex resume --last  # Continue the most recent conversation
```

Use `codex resume SESSION_ID` for a specific conversation. Starting from your home directory opens the configured project. Other working directories are preserved. In an existing shell, run `source ~/.local/share/codex-remote/env.sh` to load the configuration. Your own aliases and functions take precedence.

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

# Share a tunnel with remote terminals (rc.6 source build)
codex-remote tunnel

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

Check for an existing `open` or `tunnel` session, VS Code Remote-SSH connection or manual tunnel. If the correct forward is already active, run `codex` on the server. To switch connections, close the previous forward first. The tool will not stop or reuse unknown listeners. Run `codex-remote doctor` to check ports. If the local proxy port changed, rerun `codex-remote setup`.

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

The remote shell applies saved compatibility options only to common `codex` and `codex resume` invocations inside the configured project and its subdirectories. Explicit sandbox, approval and working directory settings take precedence. To turn off compatibility mode, run `codex-remote repair --sandbox-override=false` locally and restart Codex.

### `workspace routing discovery timed out`

Check your network and SSH forward, then retry `codex resume` once the connection recovers. If you know the session ID, use `codex resume SESSION_ID` to select it directly. Both methods require access to the account service.

### Device-code login is unavailable

An organization administrator may have disabled Codex CLI device-code authentication. Enable it in the ChatGPT workspace policy or use another organization-approved Codex login method.



CI runs the full suite and race detection on macOS and Linux. Windows checks cover the client, native OpenSSH, curl, and both PowerShell installers. Releases include AMD64/ARM64 archives for all three platforms and `checksums.txt`. A Windows runner then verifies the public install command.

The project uses the [MIT License](LICENSE). Report security issues privately as described in [SECURITY.md](SECURITY.md); never paste credentials into a public issue.
