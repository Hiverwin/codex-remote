package remote

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Hiverwin/codex-remote/internal/adapter"
	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/remotepath"
	"github.com/Hiverwin/codex-remote/internal/route"
)

type BootstrapOptions struct {
	Upgrade bool
	Login   bool
}

func BootstrapScript(cfg config.Config, options BootstrapOptions) (string, error) {
	httpPort, err := validPort(cfg.RemoteHTTPPort, config.DefaultHTTPPort)
	if err != nil {
		return "", err
	}
	socksPort, err := validPort(cfg.RemoteSOCKSPort, config.DefaultSOCKSPort)
	if err != nil {
		return "", err
	}

	var script strings.Builder
	script.WriteString("#!/bin/sh\nset -eu\n")
	script.WriteString(`export PATH="$HOME/.local/bin:$PATH"
DATA="$HOME/.local/share/codex-remote"
STATE="$HOME/.local/state/codex-remote"
mkdir -p "$HOME/.local/bin" "$DATA" "$STATE"
`)
	dirExpression := `"$HOME"`
	if cfg.RemoteDir != "" {
		dirExpression, err = remotepath.ShellExpression(cfg.RemoteDir)
		if err != nil {
			return "", err
		}
		script.WriteString("mkdir -p " + dirExpression + " 2>/dev/null || { echo 'Project directory check failed: cannot create directory' >&2; exit 32; }\n")
	}
	needsAdapter := cfg.Plan.Mode == route.ReverseSOCKS || cfg.Plan.Mode == route.ReverseSOCKSProxy
	if needsAdapter {
		script.WriteString(installFile("$DATA/adapter.py", "CODEX_REMOTE_PY", adapter.PythonScript))
		ensure := strings.NewReplacer(
			"{{HTTP_PORT}}", strconv.Itoa(httpPort),
			"{{SOCKS_PORT}}", strconv.Itoa(socksPort),
		).Replace(ensureAdapterScript)
		script.WriteString(installFile("$DATA/ensure-adapter.sh", "CODEX_REMOTE_SH", ensure))
		script.WriteString("CODEX_REMOTE_RESTART=1 \"$DATA/ensure-adapter.sh\"\n")
	}
	if cfg.Plan.Mode != route.DirectRemote {
		proxy := fmt.Sprintf("http://127.0.0.1:%d", httpPort)
		script.WriteString("export HTTP_PROXY=" + proxy + " HTTPS_PROXY=" + proxy + "\n")
		script.WriteString("export http_proxy=\"$HTTP_PROXY\" https_proxy=\"$HTTPS_PROXY\"\n")
		script.WriteString("export NO_PROXY=127.0.0.1,localhost no_proxy=127.0.0.1,localhost\n")
	}
	script.WriteString("UPGRADE=" + boolNumber(options.Upgrade) + "\n")
	script.WriteString(installCodexScript)
	script.WriteString(installRipgrepScript)
	if options.Login {
		script.WriteString(loginScript)
	} else {
		script.WriteString(loginStatusScript)
	}
	script.WriteString("PROJECT_DIR=" + dirExpression + "\n")
	script.WriteString(filesystemCheckScript)
	script.WriteString(terminalInstall(cfg, dirExpression))
	script.WriteString(shellEnvironmentScript(cfg, httpPort))
	script.WriteString(reportScript)
	return script.String(), nil
}

func shellEnvironmentScript(cfg config.Config, httpPort int) string {
	var script string
	environment := `case ":$PATH:" in
  *":$HOME/.local/bin:"*) ;;
  *) export PATH="$HOME/.local/bin:$PATH" ;;
esac
case "$-" in *i*) ;; *) return 0 ;; esac
`
	if cfg.Plan.Mode != route.DirectRemote {
		// VS Code retains its integrated-terminal environment. Ordinary SSH
		// shells load the same verified proxy only inside each Codex process.
		// With set -e, dash can exit on a top-level return 1 in a sourced
		// file even inside "if ! . file". Test a function's status instead.
		proxy := "_codex_remote_apply_proxy() {\nif (\n" + pythonRuntimeScript + `
    PYTHON_BIN=$(select_python3) || exit 1
` + fmt.Sprintf("    \"$PYTHON_BIN\" -I -B - %d %d %t <<'CODEX_REMOTE_FORWARD'\n", httpPort, cfg.SOCKSPort(), cfg.Plan.Mode != route.ReverseHTTP) +
			listenerInspection + terminalForwardCheck +
			fmt.Sprintf("export HTTP_PROXY=http://127.0.0.1:%d\n", httpPort) + `
export HTTPS_PROXY="$HTTP_PROXY"
export http_proxy="$HTTP_PROXY" https_proxy="$HTTPS_PROXY"
export NO_PROXY=127.0.0.1,localhost no_proxy=127.0.0.1,localhost
else
  return 1
fi
}
`
		script = installFile("$DATA/proxy.sh", "CODEX_REMOTE_PROXY", proxy)
		environment += `if [ "${TERM_PROGRAM:-}" = vscode ]; then
  if [ ! -r "$HOME/.local/share/codex-remote/proxy.sh" ] ||
     ! . "$HOME/.local/share/codex-remote/proxy.sh" || ! _codex_remote_apply_proxy; then
    echo "Codex Remote: 无法确认 SSH 转发或适配器，未启用代理。请重新连接 VS Code Remote-SSH。 / Cannot verify the SSH forward or adapter. Proxy skipped. Reconnect VS Code Remote-SSH." >&2
  fi
  unset -f _codex_remote_apply_proxy
fi
`
	}
	script += installFile("$DATA/env.sh", "CODEX_REMOTE_ENV", environment+terminalFunction)
	script += `install_codex_remote_profile_hook() {
  profile="$1"
  if [ -f "$profile" ] && grep -F '# >>> codex-remote environment >>>' "$profile" >/dev/null 2>&1; then
    return 0
  fi
  if [ -s "$profile" ]; then
    cp -p "$profile" "$profile.bak.$(date +%Y%m%d%H%M%S).$$"
  fi
  cat >>"$profile" <<'CODEX_REMOTE_PROFILE'

# >>> codex-remote environment >>>
[ -f "$HOME/.local/share/codex-remote/env.sh" ] && . "$HOME/.local/share/codex-remote/env.sh"
# <<< codex-remote environment <<<
CODEX_REMOTE_PROFILE
}
install_codex_remote_profile_hook "$HOME/.bashrc"
install_codex_remote_profile_hook "$HOME/.zshrc"
# Login Bash reads just the first available login file. Do not create a
# higher-priority profile that would hide the user's existing initialization.
for login_profile in "$HOME/.bash_profile" "$HOME/.bash_login" "$HOME/.profile"; do
  if [ -f "$login_profile" ] || [ "$login_profile" = "$HOME/.profile" ]; then
    install_codex_remote_profile_hook "$login_profile"
    break
  fi
done
`
	return script
}

const terminalForwardCheck = `
def ssh_owner(inode):
    for process in proc.glob("[0-9]*"):
        try:
            if process.stat().st_uid != os.geteuid():
                continue
            exe = Path(os.readlink(str(process / "exe")))
            if exe.name in ("sshd", "sshd-session") and owns_socket(process, inode):
                return True
        except OSError:
            continue
    return False

status = check(ssh_owner)
if needs_socks and status == "free":
    import subprocess
    subprocess.run([str(home / ".local/share/codex-remote/ensure-adapter.sh")],
                   check=True, env=dict(os.environ, CODEX_REMOTE_RESTART="0"))
    status = check(ssh_owner)
sys.exit(0 if status == ("managed" if needs_socks else "free") else 1)
CODEX_REMOTE_FORWARD
  ) >/dev/null 2>&1; then
`

func installFile(path, marker, content string) string {
	// A quoted project directory can contain a newline and a delimiter.
	for strings.Contains(content, marker) {
		marker += "_"
	}
	return "tmp=\"" + path + ".tmp.$$\"\n" +
		"cat >\"$tmp\" <<'" + marker + "'\n" + content + "\n" + marker + "\n" +
		"chmod 700 \"$tmp\"\n" +
		"if [ -f \"" + path + "\" ] && ! cmp -s \"$tmp\" \"" + path + "\"; then " +
		"cp -p \"" + path + "\" \"" + path + ".bak.$(date +%Y%m%d%H%M%S).$$\"; fi\n" +
		"mv \"$tmp\" \"" + path + "\"\n"
}

func validPort(value, fallback int) (int, error) {
	if value == 0 {
		return fallback, nil
	}
	if value < 1 || value > 65535 {
		return 0, fmt.Errorf("远端代理端口必须在 1 到 65535 之间")
	}
	return value, nil
}

func boolNumber(value bool) string {
	if value {
		return "1"
	}
	return "0"
}
