package remote

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

func TestCheckPortsTransport(t *testing.T) {
	t.Parallel()
	cfg := config.Config{Plan: route.Plan{Mode: route.DirectRemote}}
	if err := CheckPorts(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	cfg.Target = sshcmd.Target{Host: "example.com", User: "root", Port: 2222}
	cfg.Plan.Mode = route.ReverseSOCKS
	runner := &fakeScriptRunner{output: "login banner\nCODEX_REMOTE_PORTS=socks\n"}
	err := checkPorts(context.Background(), cfg, runner)
	var conflict *PortConflictError
	if !errors.As(err, &conflict) || conflict.Port != 17890 || conflict.Purpose != "socks-forward" {
		t.Fatalf("unexpected conflict: %v", err)
	}
	args := strings.Join(runner.args, " ")
	for _, want := range []string{"-T", "ClearAllForwardings=yes", "ConnectTimeout=10", "-p 2222", "root@example.com", "sh -s"} {
		if !strings.Contains(args, want) {
			t.Fatalf("missing %q in %s", want, args)
		}
	}
	if strings.Contains(args, "ControlMaster=auto") != (runtime.GOOS != "windows") {
		t.Fatalf("unexpected SSH control options: %s", args)
	}
	if strings.Contains(args, "-R ") || strings.Contains(args, "-O ") {
		t.Fatalf("unexpected tunnel or control operation: %s", args)
	}
	for _, output := range []string{"unrecognized output", "CODEX_REMOTE_PORTS=no-python", "CODEX_REMOTE_PORTS=no-proc"} {
		runner.output = output
		if err := checkPorts(context.Background(), cfg, runner); err == nil || errors.As(err, &conflict) {
			t.Fatalf("indeterminate port state must fail without claiming a conflict: %s, %v", output, err)
		}
	}
	cfg.RemoteHTTPPort = 17890
	if err := checkPorts(context.Background(), cfg, nil); err == nil {
		t.Fatal("overlapping SOCKS and HTTP ports accepted")
	}
}

func TestCheckPortsLinuxListeners(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                                     string
		mode                                     route.Mode
		address, state, inode, upstream, purpose string
		managed                                  bool
	}{
		{"free", route.ReverseSOCKS, "0100007F:4E22", "06", "42", "20001", "", false},
		{"other IP", route.ReverseSOCKS, "0200007F:4E22", "0A", "42", "20001", "", false},
		{"socks", route.ReverseSOCKSProxy, "00000000:4E21", "0A", "42", "20001", "socks-forward", false},
		{"dual stack wildcard", route.ReverseSOCKS, strings.Repeat("0", 32) + ":4E21", "0A", "42", "20001", "socks-forward", false},
		{"http only", route.ReverseHTTP, "0100007F:4E21", "0A", "42", "20001", "", false},
		{"wrong socket", route.ReverseSOCKS, "0100007F:4E22", "0A", "99", "20001", "http-adapter", false},
		{"wrong upstream", route.ReverseSOCKS, "0100007F:4E22", "0A", "42", "20003", "http-adapter", false},
		{"our adapter", route.ReverseSOCKS, "0100007F:4E22", "0A", "42", "20001", "", false},
		{"old adapter blocks HTTP", route.ReverseHTTP, "0100007F:4E22", "0A", "42", "20001", "http-forward", true},
		{"foreign HTTP", route.ReverseHTTP, "00000000:4E22", "0A", "99", "20001", "http-forward", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Config{Target: sshcmd.Target{Host: "example.com", User: "root", Port: 22},
				Plan: route.Plan{Mode: tc.mode}, RemoteSOCKSPort: 20001, RemoteHTTPPort: 20002}
			home := t.TempDir()
			for _, name := range []string{"proc/net", "proc/123/fd", ".local/state/codex-remote"} {
				if err := os.MkdirAll(filepath.Join(home, name), 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink("socket:[42]", filepath.Join(home, "proc/123/fd/3")); err != nil {
				t.Fatal(err)
			}
			files := map[string]string{
				"proc/net/tcp":                          "header\n",
				".local/state/codex-remote/adapter.pid": "123\n",
				"proc/123/cmdline":                      "python\x00" + home + "/.local/share/codex-remote/adapter.py\x00--listen\x00127.0.0.1:20002\x00--socks\x00127.0.0.1:" + tc.upstream + "\x00",
			}
			table := "proc/net/tcp"
			if strings.IndexByte(tc.address, ':') == 32 {
				table += "6"
			}
			files[table] = "header\n  0: " + tc.address + " 00000000:0000 " + tc.state + " 0:0 0:0 0 0 0 " + tc.inode + "\n"
			for name, content := range files {
				if err := os.WriteFile(filepath.Join(home, name), []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			runner := &fakeScriptRunner{output: "CODEX_REMOTE_PORTS=free"}
			if err := checkPorts(context.Background(), cfg, runner); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("sh", "-s")
			cmd.Dir = home
			cmd.Env = append(os.Environ(), "HOME="+home)
			cmd.Stdin = strings.NewReader(strings.ReplaceAll(runner.script, `Path("/proc")`, `Path("proc")`))
			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("probe script failed: %v %s", err, output)
			}
			runner.output = string(output)
			err = checkPorts(context.Background(), cfg, runner)
			if tc.purpose == "" && err == nil {
				return
			}
			var conflict *PortConflictError
			if !errors.As(err, &conflict) || conflict.Purpose != tc.purpose || conflict.ManagedAdapter != tc.managed {
				t.Fatalf("unexpected check result: %v (%s)", err, output)
			}
		})
	}
}
