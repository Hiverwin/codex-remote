package remote

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/route"
)

func TestRemoteTerminalEnvironment(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, terminal, owner      string
		mode                       route.Mode
		busy, wantProxy, wantStart bool
	}{
		{"plain SSH", "ssh", "sshd", route.ReverseHTTP, false, false, false},
		{"plain SSH SOCKS", "ssh", "sshd-session", route.ReverseSOCKS, false, false, false},
		{"no tunnel", "vscode", "", route.ReverseSOCKS, false, false, false},
		{"unrelated listener", "vscode", "nc", route.ReverseHTTP, false, false, false},
		{"forwarded HTTP", "vscode", "sshd", route.ReverseHTTP, false, true, false},
		{"foreign HTTP adapter", "vscode", "sshd", route.ReverseSOCKS, true, false, false},
		{"restart adapter", "vscode", "sshd-session", route.ReverseSOCKSProxy, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			data := filepath.Join(home, ".local/share/codex-remote")
			proc := filepath.Join(home, "proc")
			for _, dir := range []string{data, filepath.Join(home, ".local/bin"), filepath.Join(proc, "net"), filepath.Join(proc, "12/fd"), filepath.Join(proc, "13/fd"), filepath.Join(home, ".local/state/codex-remote")} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if tc.owner != "" {
				if err := os.Symlink("/usr/sbin/"+tc.owner, filepath.Join(proc, "12/exe")); err != nil {
					t.Fatal(err)
				}
			}
			for pid, inode := range map[int]int{12: 42, 13: 43} {
				if err := os.Symlink(fmt.Sprintf("socket:[%d]", inode), filepath.Join(proc, fmt.Sprintf("%d/fd/3", pid))); err != nil {
					t.Fatal(err)
				}
			}
			table := "header\n"
			const listener = "  0: 0100007F:%04X 00000000:0000 0A 0:0 0:0 0 0 0 %d\n"
			if tc.owner != "" {
				port := 17890
				if tc.mode == route.ReverseHTTP {
					port++
				}
				table += fmt.Sprintf(listener, port, 42)
			}
			if tc.busy {
				table += fmt.Sprintf(listener, 17891, 44)
			}
			if err := os.WriteFile(filepath.Join(proc, "net/tcp"), []byte(table), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(proc, "13/cmdline"), []byte("python\x00"+data+"/adapter.py\x00--listen\x00127.0.0.1:17891\x00--socks\x00127.0.0.1:17890\x00"), 0600); err != nil {
				t.Fatal(err)
			}
			writeExecutable(t, filepath.Join(data, "ensure-adapter.sh"), "#!/bin/sh\necho 13 > \"$HOME/.local/state/codex-remote/adapter.pid\"\necho '"+strings.TrimSpace(fmt.Sprintf(listener, 17891, 43))+"' >> \"$HOME/proc/net/tcp\"\n")
			cfg := config.Config{Plan: route.Plan{Mode: tc.mode}}
			script := strings.ReplaceAll(shellEnvironmentScript(cfg, 17891), `Path("/proc")`, `Path.home() / "proc"`)
			script += terminalInstall(cfg, `"$HOME"`)
			cmd := exec.Command("/bin/sh", "-ic", "set -eu\n"+script+"\n. \"$DATA/env.sh\"\nprintenv HTTPS_PROXY\n")
			cmd.Env = []string{"HOME=" + home, "DATA=" + data, "PATH=" + os.Getenv("PATH"), "TERM_PROGRAM=" + tc.terminal, "HTTPS_PROXY=original"}
			out, err := cmd.Output()
			want := "original"
			if tc.wantProxy {
				want = "http://127.0.0.1:17891"
			}
			if err != nil || strings.TrimSpace(string(out)) != want {
				t.Fatalf("got %s, %v, want %s", out, err, want)
			}
			if _, err := os.Stat(filepath.Join(home, ".local/state/codex-remote/adapter.pid")); (err == nil) != tc.wantStart {
				t.Fatalf("unexpected adapter state: %v", err)
			}
			// For normal SSH the shell keeps its own environment. Codex still
			// verifies the forward and starts the adapter on demand.
			writeExecutable(t, filepath.Join(home, ".local/bin/codex"), "#!/bin/sh\necho \"$HTTPS_PROXY $*\"\n")
			if tc.wantProxy || tc.terminal == "ssh" {
				got := terminalRun(t, home, "bash", "codex resume --last", 0, "TERM_PROGRAM="+tc.terminal, "HTTPS_PROXY=original")
				if got != "http://127.0.0.1:17891 --no-daemon resume --last" {
					t.Fatalf("unexpected terminal proxy or arguments: %q", got)
				}
			} else {
				terminalRun(t, home, "bash", "codex", 1, "TERM_PROGRAM="+tc.terminal, "HTTPS_PROXY=original")
			}
		})
	}
}
