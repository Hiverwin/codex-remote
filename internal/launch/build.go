package launch

import (
	"fmt"
	"net"
	"runtime"
	"strconv"
	"strings"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/remotepath"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

func BuildSSHArgs(cfg config.Config) ([]string, error) {
	codexCommand := "codex --no-daemon"
	if cfg.UseSandboxOverride {
		codexCommand += " --sandbox danger-full-access --ask-for-approval on-request"
	}
	return buildCodexSSHArgs(cfg, codexCommand, true)
}

func BuildAppServerSSHArgs(cfg config.Config) ([]string, error) {
	codexCommand := "codex app-server"
	if cfg.UseSandboxOverride {
		codexCommand = "codex --sandbox danger-full-access --ask-for-approval on-request app-server"
	}
	return buildCodexSSHArgs(cfg, codexCommand, false)
}

// BuildTunnelSSHArgs keeps a forward in the foreground without starting a
// remote shell or Codex. Direct access needs no SSH process.
func BuildTunnelSSHArgs(cfg config.Config) ([]string, error) {
	if cfg.Plan.Mode == route.DirectRemote {
		return nil, nil
	}
	args, _, _, err := connectionArgs(cfg, false, standaloneTunnel, runtime.GOOS)
	if err != nil {
		return nil, err
	}
	return append(args, "-N", cfg.Target.User+"@"+cfg.Target.Host), nil
}

func buildCodexSSHArgs(cfg config.Config, codexCommand string, tty bool) ([]string, error) {
	args, proxyURL, needsAdapter, err := connectionArgs(cfg, tty, attachMaster, runtime.GOOS)
	if err != nil {
		return nil, err
	}
	command, err := remoteCommand(cfg, proxyURL, needsAdapter, codexCommand)
	if err != nil {
		return nil, err
	}
	args = append(args, cfg.Target.User+"@"+cfg.Target.Host, command)
	return args, nil
}

// BuildSSHCommandArgs builds a non-shell local argv for an arbitrary fixed
// remote command while applying the configured reverse forwarding strategy.
func BuildSSHCommandArgs(cfg config.Config, command string, tty bool) ([]string, error) {
	if command == "" {
		return nil, fmt.Errorf("远端命令不能为空")
	}
	args, _, _, err := connectionArgs(cfg, tty, reuseMaster, runtime.GOOS)
	if err != nil {
		return nil, err
	}
	return append(args, cfg.Target.User+"@"+cfg.Target.Host, command), nil
}

type connectionMode int

const (
	attachMaster connectionMode = iota
	reuseMaster
	standaloneTunnel
)

func connectionArgs(cfg config.Config, tty bool, mode connectionMode, goos string) ([]string, string, bool, error) {
	if err := sshcmd.Validate(cfg.Target); err != nil {
		return nil, "", false, err
	}
	if !optionalPortValid(cfg.RemoteHTTPPort) || !optionalPortValid(cfg.RemoteSOCKSPort) {
		return nil, "", false, fmt.Errorf("远端代理端口必须在 1 到 65535 之间")
	}
	args := []string{
		"-o", "ServerAliveInterval=30", "-o", "ServerAliveCountMax=3",
		"-o", "ExitOnForwardFailure=yes",
	}
	switch {
	case mode == reuseMaster:
		args = append(sshcmd.ConnectionOptionsFor(goos), "-o", "ExitOnForwardFailure=yes")
	case mode == standaloneTunnel && sshcmd.SupportsControlMaster(goos):
		// Older OpenSSH clients can request a shell despite -N over a mux
		// connection. Let this foreground process own its forward directly.
		args = append(args, "-S", "none")
	case mode == attachMaster && cfg.Plan.Mode != route.DirectRemote && sshcmd.SupportsControlMaster(goos):
		// Attach to this invocation's port check if available. Do not persist
		// an interactive session or share a forward with a different process.
		args = append(args, "-o", sshcmd.ControlPathOption(), "-o", "ControlMaster=no")
	}
	if tty {
		args = append(args, "-t")
	} else {
		args = append(args, "-T")
	}
	args = append(args, "-p", strconv.Itoa(cfg.Target.Port))

	proxyURL := ""
	needsAdapter := false
	switch cfg.Plan.Mode {
	case route.DirectRemote:
	case route.ReverseHTTP:
		local, err := loopbackAddress(cfg.Plan.LocalProxy)
		if err != nil {
			return nil, "", false, err
		}
		port := cfg.HTTPPort()
		args = append(args, "-R", fmt.Sprintf("127.0.0.1:%d:%s", port, local))
		proxyURL = fmt.Sprintf("http://127.0.0.1:%d", port)
	case route.ReverseSOCKS:
		port := cfg.SOCKSPort()
		args = append(args, "-R", fmt.Sprintf("127.0.0.1:%d", port))
		proxyURL = fmt.Sprintf("http://127.0.0.1:%d", cfg.HTTPPort())
		needsAdapter = true
	case route.ReverseSOCKSProxy:
		local, err := loopbackAddress(cfg.Plan.LocalProxy)
		if err != nil {
			return nil, "", false, err
		}
		port := cfg.SOCKSPort()
		args = append(args, "-R", fmt.Sprintf("127.0.0.1:%d:%s", port, local))
		proxyURL = fmt.Sprintf("http://127.0.0.1:%d", cfg.HTTPPort())
		needsAdapter = true
	default:
		return nil, "", false, fmt.Errorf("当前没有可用的网络方案，请先运行 setup")
	}
	return args, proxyURL, needsAdapter, nil
}

func remoteCommand(cfg config.Config, proxyURL string, needsAdapter bool, codexCommand string) (string, error) {
	dir := cfg.RemoteDir
	if dir == "" {
		dir = "~"
	}
	dirExpression, err := remotepath.ShellExpression(dir)
	if err != nil {
		return "", err
	}
	prefix := "cd -- " + dirExpression + " && "
	if needsAdapter {
		prefix += "\"$HOME/.local/share/codex-remote/ensure-adapter.sh\" && "
	}
	command := `exec env PATH="$HOME/.local/bin:$PATH"`
	if proxyURL != "" {
		command += " HTTP_PROXY=" + shellQuote(proxyURL)
		command += " HTTPS_PROXY=" + shellQuote(proxyURL)
		command += " http_proxy=" + shellQuote(proxyURL)
		command += " https_proxy=" + shellQuote(proxyURL)
		command += " NO_PROXY='127.0.0.1,localhost' no_proxy='127.0.0.1,localhost'"
	}
	command += " " + codexCommand
	return prefix + command, nil
}

func loopbackAddress(address string) (string, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return "", fmt.Errorf("代理地址必须是 主机:端口: %w", err)
	}
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return "", fmt.Errorf("为避免暴露局域网服务，代理地址必须绑定在本机回环地址")
	}
	parsed, err := strconv.Atoi(port)
	if err != nil || parsed < 1 || parsed > 65535 {
		return "", fmt.Errorf("代理端口无效")
	}
	return net.JoinHostPort(host, port), nil
}

func optionalPortValid(value int) bool {
	return value == 0 || value >= 1 && value <= 65535
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

// BuildVerifySSHArgs runs the tool check in the project with the same network as open.
func BuildVerifySSHArgs(cfg config.Config) ([]string, error) {
	return buildCodexSSHArgs(cfg, "sh -s", false)
}
