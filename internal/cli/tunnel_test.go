package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/probe"
	"github.com/Hiverwin/codex-remote/internal/remote"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

func tunnelApp(t *testing.T, plan route.Plan) (App, *bytes.Buffer) {
	t.Helper()
	t.Setenv("PATH", t.TempDir()) // A regression must never run a real SSH client.
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := config.Config{Version: 1, Target: sshcmd.Target{User: "tester", Host: "gpu.invalid", Port: 2222}, Plan: plan}
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	return App{Out: &out, Err: &out, ConfigPath: path, Prober: fakeProber{}, Getenv: func(string) string { return "" },
		CheckPorts: func(context.Context, config.Config) error { t.Fatal("unexpected remote port check"); return nil },
	}, &out
}

func TestTunnelDryRunAndValidation(t *testing.T) {
	app, out := tunnelApp(t, route.Plan{Mode: route.ReverseHTTP, LocalProxy: "127.0.0.1:7890"})
	ctx := context.Background()
	if rc := app.Run(ctx, []string{"--json", "tunnel", "--dry-run"}); rc != 0 {
		t.Fatalf("exit %d: %s", rc, out)
	}
	var response struct {
		OK      bool
		Command string
		Data    struct {
			Executable string
			Args       []string
			Required   bool
			Executed   *bool
		}
	}
	if err := json.Unmarshal(out.Bytes(), &response); err != nil || !response.OK || response.Command != "tunnel" ||
		response.Data.Executable != "ssh" || response.Data.Executed == nil || *response.Data.Executed || !response.Data.Required ||
		!slices.Contains(response.Data.Args, "-N") || !slices.Contains(response.Data.Args, "127.0.0.1:17891:127.0.0.1:7890") {
		t.Fatalf("invalid tunnel preview: %v, %s", err, out)
	}
	out.Reset()
	if rc := app.Run(ctx, []string{"tunnel", "--dry-run"}); rc != 0 || !strings.HasPrefix(out.String(), "ssh ") ||
		!strings.HasSuffix(out.String(), "tester@gpu.invalid\n") {
		t.Fatalf("preview exit %d: %s", rc, out)
	}
	for _, args := range [][]string{{"--json", "tunnel"}, {"--json", "tunnel", "unexpected"}, {"--json", "tunnel", "--bad"}} {
		out.Reset()
		if rc := app.Run(ctx, args); rc != 2 || !json.Valid(out.Bytes()) {
			t.Errorf("args %q exit %d: %s", args, rc, out)
		}
	}
}

func TestTunnelDirectNeedsNoSSH(t *testing.T) {
	app, out := tunnelApp(t, route.Plan{Mode: route.DirectRemote})
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--lang", "zh", "tunnel"}, "无需"},
		{[]string{"--lang", "en", "tunnel", "--dry-run"}, "No SSH tunnel"},
		{[]string{"tunnel", "--json", "--dry-run"}, `"required": false`},
		{[]string{"--lang", "en", "--help"}, "tunnel [--dry-run]"},
		{[]string{"--lang", "zh", "--help"}, "tunnel [--dry-run]"},
	} {
		out.Reset()
		if rc := app.Run(context.Background(), tc.args); rc != 0 || !strings.Contains(out.String(), tc.want) || strings.Contains(out.String(), "tester@gpu.invalid") {
			t.Errorf("args %q exit %d: %s", tc.args, rc, out)
		}
	}
}

func TestTunnelChecksSavedProxyPortsAndSSHInOrder(t *testing.T) {
	app, out := tunnelApp(t, route.Plan{Mode: route.ReverseSOCKSProxy, LocalProxy: "127.0.0.1:7891"})
	run := func(want string) {
		t.Helper()
		out.Reset()
		if rc := app.Run(context.Background(), []string{"--lang", "en", "tunnel"}); rc != 1 || !strings.Contains(out.String(), want) {
			t.Fatalf("expected %q, exit %d: %s", want, rc, out)
		}
	}
	run("7891")
	app.Prober = fakeProber{local: map[string]probe.Result{"socks5h://127.0.0.1:7891": {Status: 401}}}
	app.CheckPorts = func(context.Context, config.Config) error {
		return &remote.PortConflictError{Port: 17890, Purpose: "socks-forward"}
	}
	run("17890")
	app.CheckPorts = func(context.Context, config.Config) error { return nil }
	run("Ctrl+C")
	if !strings.Contains(out.String(), "codex resume") || strings.Contains(out.String(), "established") {
		t.Fatalf("must guide the user without claiming authentication succeeded: %s", out)
	}
}

func TestTunnelClosesPreflightMasterBeforeStartingForegroundSSH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX SSH fixture exercises Unix-only master shutdown")
	}
	app, out := tunnelApp(t, route.Plan{Mode: route.ReverseSOCKS})
	app.CheckPorts = nil
	dir := os.Getenv("PATH")
	log := filepath.Join(dir, "calls")
	t.Setenv("SSH_TEST_LOG", log)
	const fakeSSH = `#!/bin/sh
case " $* " in
  *" ClearAllForwardings=yes "*)
    /bin/cat >/dev/null
    echo check >>"$SSH_TEST_LOG"
    echo CODEX_REMOTE_PORTS=free ;;
  *" -O exit "*) echo close >>"$SSH_TEST_LOG" ;;
  *" -N "*) echo forward >>"$SSH_TEST_LOG" ;;
  *) exit 17 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(fakeSSH), 0700); err != nil {
		t.Fatal(err)
	}
	rc := app.Run(context.Background(), []string{"tunnel"})
	calls, err := os.ReadFile(log)
	if rc != 0 || err != nil || string(calls) != "check\nclose\nforward\n" {
		t.Errorf("exit %d, ssh calls %q, error %v: %s", rc, calls, err, out)
	}
}
