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
	httpPort, err := validPort(cfg.RemoteHTTPPort, 17891)
	if err != nil {
		return "", err
	}
	socksPort, err := validPort(cfg.RemoteSOCKSPort, 17890)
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
	if cfg.RemoteDir != "" {
		dirExpression, err := remotepath.ShellExpression(cfg.RemoteDir)
		if err != nil {
			return "", err
		}
		script.WriteString("mkdir -p " + dirExpression + "\n")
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
		script.WriteString(loginAndReportScript)
	} else {
		script.WriteString(loginStatusAndReportScript)
	}
	return script.String(), nil
}

func installFile(path, marker, content string) string {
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
