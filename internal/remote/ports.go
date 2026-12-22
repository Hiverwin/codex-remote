package remote

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

// PortConflictError identifies an existing listener. A managed adapter can
// coexist with a SOCKS forward, but cannot share the HTTP forward's port.
type PortConflictError struct {
	Port           int
	Purpose        string
	ManagedAdapter bool
}

func (e *PortConflictError) Error() string {
	return fmt.Sprintf("远端端口已被占用 / Remote port in use: 127.0.0.1:%d (%s)", e.Port, e.Purpose)
}

// CheckPorts inspects the remote Linux listeners without creating, connecting
// to, or closing any of them. SSH still needs ExitOnForwardFailure for races.
func CheckPorts(ctx context.Context, cfg config.Config) error {
	return checkPorts(ctx, cfg, ExecScriptRunner{})
}

func checkPorts(ctx context.Context, cfg config.Config, runner ScriptRunner) error {
	switch cfg.Plan.Mode {
	case route.DirectRemote:
		return nil
	case route.ReverseHTTP, route.ReverseSOCKS, route.ReverseSOCKSProxy:
	default:
		return fmt.Errorf("当前没有可用的网络方案，请先运行 setup")
	}
	if err := sshcmd.Validate(cfg.Target); err != nil {
		return err
	}
	http, err := validPort(cfg.RemoteHTTPPort, config.DefaultHTTPPort)
	if err != nil {
		return err
	}
	socks, err := validPort(cfg.RemoteSOCKSPort, config.DefaultSOCKSPort)
	if err != nil {
		return err
	}
	if cfg.Plan.Mode != route.ReverseHTTP && socks == http {
		return fmt.Errorf("HTTP 和 SOCKS 端口必须不同 / HTTP and SOCKS ports must differ")
	}
	args := append(sshcmd.ConnectionOptions(), "-T", "-o", "ClearAllForwardings=yes", "-o", "ConnectTimeout=10",
		"-p", strconv.Itoa(cfg.Target.Port), cfg.Target.User+"@"+cfg.Target.Host, "sh -s")
	script := fmt.Sprintf("set -eu\nset -- %d %d %t\n", http, socks, cfg.Plan.Mode != route.ReverseHTTP) + portCheckScript
	output, err := runner.Run(ctx, "ssh", args, script, io.Discard)
	if err != nil {
		return fmt.Errorf("远端端口检查失败 / Remote port check failed: %w", err)
	}
	for _, line := range strings.Split(output, "\n") {
		switch strings.TrimSpace(line) {
		case "CODEX_REMOTE_PORTS=free":
			return nil
		case "CODEX_REMOTE_PORTS=socks":
			return &PortConflictError{Port: socks, Purpose: "socks-forward"}
		case "CODEX_REMOTE_PORTS=http", "CODEX_REMOTE_PORTS=managed":
			managed := strings.TrimSpace(line) == "CODEX_REMOTE_PORTS=managed"
			if cfg.Plan.Mode == route.ReverseHTTP {
				return &PortConflictError{Port: http, Purpose: "http-forward", ManagedAdapter: managed}
			}
			if managed {
				return nil
			}
			return &PortConflictError{Port: http, Purpose: "http-adapter"}
		case "CODEX_REMOTE_PORTS=no-python":
			return fmt.Errorf("远端端口检查需要 Python 3 / Python 3 required for remote port check")
		case "CODEX_REMOTE_PORTS=no-proc":
			return fmt.Errorf("无法读取远端监听状态 / Cannot read remote /proc/net/tcp")
		}
	}
	return fmt.Errorf("未收到端口检查结果 / Missing remote port check result")
}

const portCheckScript = pythonRuntimeScript + `
PYTHON_BIN=$(select_python3) || { echo CODEX_REMOTE_PORTS=no-python; exit 0; }
"$PYTHON_BIN" -I -B - "$@" <<'CODEX_REMOTE_PORTS_PY'
` + listenerInspection + `
try:
    print("CODEX_REMOTE_PORTS=" + check())
except (OSError, ValueError, IndexError, StopIteration):
    print("CODEX_REMOTE_PORTS=no-proc")
CODEX_REMOTE_PORTS_PY
`

const listenerInspection = `
import os, sys
from pathlib import Path

http, socks = map(int, sys.argv[1:3])
needs_socks = sys.argv[3] == "true"
home, proc = Path.home(), Path("/proc")

def owns_socket(process, inode):
    for fd in (process / "fd").iterdir():
        try:
            if os.readlink(str(fd)) == "socket:[%s]" % inode:
                return True
        except FileNotFoundError:
            continue
    return False

def owns_adapter(inode):
    try:
        pid = int((home / ".local/state/codex-remote/adapter.pid").read_text())
        process = proc / str(pid)
        if pid <= 0 or process.stat().st_uid != os.geteuid():
            return False
        args = (process / "cmdline").read_bytes().rstrip(b"\0").split(b"\0")
        expected = [str(home / ".local/share/codex-remote/adapter.py"),
                    "--listen", "127.0.0.1:%d" % http, "--socks", "127.0.0.1:%d" % socks]
        if args[1:] != [os.fsencode(arg) for arg in expected]:
            return False
        return owns_socket(process, inode)
    except (OSError, ValueError):
        pass
    return False

def check(ssh_owner=None):
    # Linux exposes each IPv4 word in host byte order on supported targets.
    hosts = {"0100007F", "00000000", "0" * 32, "0" * 16 + "FFFF00000100007F", "0" * 16 + "FFFF000000000000"}
    status = "free"
    forwarded = False
    for table in ("tcp", "tcp6"):
        try:
            stream = (proc / "net" / table).open()
        except FileNotFoundError:
            if table == "tcp6":
                continue
            raise
        with stream:
            next(stream)
            for line in stream:
                cols = line.split()
                host, port = cols[1].split(":")
                if cols[3] != "0A" or host not in hosts:
                    continue
                port = int(port, 16)
                if ssh_owner and port == (socks if needs_socks else http):
                    if forwarded or host != "0100007F" or not ssh_owner(cols[9]):
                        return "unverified"
                    forwarded = True
                    continue
                if needs_socks and port == socks:
                    return "socks"
                if port == http:
                    if status == "free" and host == "0100007F" and owns_adapter(cols[9]):
                        status = "managed"
                    else:
                        status = "http"
    return status if not ssh_owner or forwarded else "absent"
`
