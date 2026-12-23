package remote

import (
	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/route"
)

// Only interactive shells call this launcher. The real CLI and its adjacent
// helpers stay in place for upgrades, non-interactive SSH, and app-server.
func terminalInstall(cfg config.Config, project string) string {
	content := "#!/bin/sh\nset -eu\nproject=" + project +
		"\ncompat=" + boolNumber(cfg.UseSandboxOverride) +
		"\ntunnel=" + boolNumber(cfg.Plan.Mode != route.DirectRemote) + "\n" + terminalLauncher
	return installFile("$DATA/terminal.sh", "CODEX_REMOTE_TERMINAL", content)
}

const terminalLauncher = `
export PATH="$HOME/.local/bin:$PATH"
# Local help and login status must work even while the laptop is offline.
case "${1:-}" in
  help|completion|features|sandbox|logout) exec codex "$@" ;;
  login) if [ "${2:-}" = status ]; then exec codex "$@"; fi ;;
esac
for arg do
  case "$arg" in
    --) break ;;
    -h|--help|-V|--version|--remote|--remote=*) exec codex "$@" ;;
  esac
done
if [ "$tunnel" = 1 ]; then
  if [ ! -r "$HOME/.local/share/codex-remote/proxy.sh" ] ||
     ! . "$HOME/.local/share/codex-remote/proxy.sh" || ! _codex_remote_apply_proxy; then
    echo "Codex Remote: 无法验证 SSH 转发或适配器。请在本机运行 codex-remote tunnel 并保持窗口开启，或重新连接配置好的 SSH 主机。 / Cannot verify forwarding or the adapter. Keep codex-remote tunnel running locally or reconnect to the configured SSH host." >&2
    exit 1
  fi
fi

# Only the interactive entry points get TUI options. Leave scripts and other
# subcommands (exec, login, app-server, ...) in the caller's working directory.
case "${1:-}" in
  ''|resume) ;;
  *) exec codex "$@" ;;
esac
daemon_flag=1
default_dir=1
for arg do
  case "$arg" in
    --) break ;;
    --no-daemon) daemon_flag=0 ;;
    --last) ;;
    -C*|--cd|--cd=*) default_dir=0; compat=0 ;;
    # Never add full access alongside explicit or unknown options.
    -*) compat=0 ;;
  esac
done
if [ "$default_dir" = 1 ] && [ . -ef "$HOME" ]; then
  cd -- "$project" || exit 1
fi
if [ "$compat" = 1 ] && root=$(cd -P -- "$project" && pwd -P); then
  case "$(pwd -P)/" in
    "$root/"*) set -- --sandbox danger-full-access --ask-for-approval on-request "$@" ;;
  esac
fi
if [ "$daemon_flag" = 1 ]; then set -- --no-daemon "$@"; fi
exec codex "$@"
`

// Read the launcher afresh on each invocation so repair, tunnel restarts and
// uninstallation take effect even in an already initialized shell.
const terminalFunction = `
# Keep user-defined aliases and functions intact.
if alias codex >/dev/null 2>&1 || typeset -f codex >/dev/null 2>&1; then return 0; fi
codex() {
  if [ -f "$HOME/.local/share/codex-remote/terminal.sh" ]; then
    sh "$HOME/.local/share/codex-remote/terminal.sh" "$@"
  else
    command codex "$@"
  fi
}
`
