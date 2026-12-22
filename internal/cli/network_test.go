package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/probe"
	"github.com/Hiverwin/codex-remote/internal/remote"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

func TestBusyPortPreventsLaunchingSecondTunnel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := config.Config{Version: 1, Target: sshcmd.Target{User: "user", Host: "example.com", Port: 22}, Plan: route.Plan{Mode: route.ReverseSOCKS}}
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(path)
	for _, args := range [][]string{{"setup", "--ssh-command", "ssh user@example.com", "--remote-dir", "~/work"}, {"repair"}, {"open"}, {"app-server"}, {"doctor", "--verify-tools"}} {
		var out bytes.Buffer
		installer := &fakeInstaller{}
		calls := 0
		app := App{Out: &out, Err: &out, ConfigPath: path, Installer: installer, Prober: fakeProber{local: map[string]probe.Result{"": {Status: 401}}},
			CheckPorts: func(context.Context, config.Config) error {
				calls++
				return &remote.PortConflictError{Port: 17890, Purpose: "socks-forward"}
			}}
		code := app.Run(context.Background(), args)
		current, _ := os.ReadFile(path)
		if code != 1 || !strings.Contains(out.String(), "17890") || !strings.Contains(out.String(), "VS Code") || installer.calls != 0 || calls != 1 || !bytes.Equal(original, current) {
			t.Errorf("args %v, calls=%d exit=%d: %s", args, calls, code, out.String())
		}
	}
}

func TestSetupCanChangeFromManagedAdapterToHTTPForward(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	var out bytes.Buffer
	app := App{Out: &out, Err: &out, ConfigPath: path, Installer: &fakeInstaller{}, Prober: fakeProber{local: map[string]probe.Result{"http://127.0.0.1:7988": {Status: 401}}},
		CheckPorts: func(_ context.Context, cfg config.Config) error {
			if cfg.HTTPPort() == 17891 {
				return &remote.PortConflictError{Port: 17891, Purpose: "http-forward", ManagedAdapter: true}
			}
			return nil
		}}
	code := app.Run(context.Background(), []string{"setup", "--ssh-command", "ssh user@example.com", "--remote-dir", "~/work", "--proxy", "7988"})
	cfg, err := config.Load(path)
	if code != 0 || err != nil || cfg.HTTPPort() != 17892 || cfg.Plan.Mode != route.ReverseHTTP || !strings.Contains(out.String(), "17892") {
		t.Errorf("exit=%d cfg=%#v err=%v: %s", code, cfg, err, out.String())
	}
}

func TestToolDiagnosticUsesSavedTargetOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := config.Save(path, config.Config{Version: 1, Target: sshcmd.Target{User: "user", Host: "example.com", Port: 22}, Plan: route.Plan{Mode: route.DirectRemote}}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	app := App{Out: &out, Err: &out, ConfigPath: path, VerifyTools: func(_ context.Context, cfg config.Config) (remote.ToolCheck, error) {
		if cfg.Target.Host != "example.com" {
			t.Fatal("wrong target")
		}
		return remote.ToolCheck{Shell: true, DirectoryRead: true, TempFileRW: true}, nil
	}}
	code := app.Run(context.Background(), []string{"--json", "doctor", "--verify-tools"})
	if code != 0 || !json.Valid(out.Bytes()) || !strings.Contains(out.String(), `"temp_file_rw": true`) {
		t.Errorf("exit=%d: %s", code, out.String())
	}
	out.Reset()
	if code := app.Run(context.Background(), []string{"doctor", "--verify-tools", "--ssh-command", "ssh user@elsewhere"}); code != 2 {
		t.Errorf("unexpected exit %d: %s", code, out.String())
	}
}

func TestDoctorDoesNotRecommendTunnelWhenSSHFailed(t *testing.T) {
	var out bytes.Buffer
	app := App{Out: &out, Err: &out, Prober: fakeProber{remote: probe.Result{Error: "exit status 255"}, local: map[string]probe.Result{"": {Status: 401}}}}
	code := app.Run(context.Background(), []string{"--json", "doctor", "--ssh-command", "ssh user@example.com"})
	if code != 1 || !json.Valid(out.Bytes()) || !strings.Contains(out.String(), "ssh_failed") || strings.Contains(out.String(), "reverse-dynamic-socks") {
		t.Fatalf("exit=%d, %s", code, out.String())
	}
}

func TestStoppedLocalProxyBlocksOpenBeforeSSH(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := config.Config{Version: 1, Target: sshcmd.Target{User: "user", Host: "example.com", Port: 22}, Plan: route.Plan{Mode: route.ReverseSOCKSProxy, LocalProxy: "127.0.0.1:7891"}}
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	p := &wizardProber{fakeProber: fakeProber{local: map[string]probe.Result{"socks5h://127.0.0.1:7891": {Status: 403}}}}
	app := App{Out: &out, Err: &out, ConfigPath: path, Prober: p, CheckPorts: func(context.Context, config.Config) error { t.Fatal("unexpected SSH"); return nil }}
	code := app.Run(context.Background(), []string{"open"})
	if code != 1 || !strings.Contains(out.String(), "7891") || !strings.Contains(out.String(), "403") || !strings.Contains(out.String(), "codex-remote setup") || len(p.urls) != 1 {
		t.Fatal(out.String())
	}
}

func TestDoctorDiagnosesSavedProxyAndOccupiedPort(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := config.Config{Version: 1, Target: sshcmd.Target{User: "user", Host: "example.com", Port: 22}, Plan: route.Plan{Mode: route.ReverseHTTP, LocalProxy: "127.0.0.1:9987"}}
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	app := App{Out: &out, Err: &out, ConfigPath: path, ProxyFinder: fakeProxyFinder{}, Prober: fakeProber{local: map[string]probe.Result{"http://127.0.0.1:9987": {Status: 401}}},
		CheckPorts: func(context.Context, config.Config) error {
			return &remote.PortConflictError{Port: 17891, Purpose: "http-forward"}
		}}
	code := app.Run(context.Background(), []string{"--json", "doctor"})
	if code != 0 || !json.Valid(out.Bytes()) || !strings.Contains(out.String(), "9987") || !strings.Contains(out.String(), "17891") || !strings.Contains(out.String(), "in_use") {
		t.Fatalf("exit=%d, %s", code, out.String())
	}
}
