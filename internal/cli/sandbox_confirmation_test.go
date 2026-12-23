package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/probe"
	"github.com/Hiverwin/codex-remote/internal/remote"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

func TestSandboxConfirmation(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"setup", "repair"} {
		for _, tc := range []struct {
			name    string
			input   io.Reader
			code    int
			message string
		}{
			{"blank_then_invalid_then_yes", strings.NewReader("\n \r\nmaybe\n YES \r\n"), 0, "y/n"},
			{"explicit_no", strings.NewReader("No\ny\n"), 3, "cancelled"},
			{"eof", strings.NewReader(""), 3, command + " --sandbox-override"},
			{"truncated", strings.NewReader("y"), 3, command + " --sandbox-override"},
			{"read_failure", iotest.ErrReader(io.ErrClosedPipe), 3, command + " --sandbox-override"},
		} {
			t.Run(command+"/"+tc.name, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "config.json")
				var out bytes.Buffer
				installer := &fakeInstaller{report: remote.Report{Auth: "logged-in", Sandbox: "blocked"}}
				app := App{
					In: tc.input, Out: &out, Err: &out, ConfigPath: path,
					Prober: fakeProber{remote: probe.Result{Status: 401}}, ProxyFinder: fakeProxyFinder{},
					Installer: installer,
				}
				if command == "setup" {
					app.In = io.MultiReader(strings.NewReader("ssh root@example.com\n~/workspace\n"), tc.input)
				} else if err := config.Save(path, config.Config{Version: 1, Plan: route.Plan{Mode: route.DirectRemote}}); err != nil {
					t.Fatal(err)
				}
				code := app.Run(context.Background(), []string{"--lang", "en", command})
				if code != tc.code || !strings.Contains(strings.ToLower(out.String()), tc.message) {
					t.Fatalf("exit %d, want %d and %q, got %s", code, tc.code, tc.message, out.String())
				}
				warning, _, _ := strings.Cut(out.String(), "[y/n]")
				if !strings.Contains(warning, "codex resume") || strings.Contains(out.String(), "codex-remote tunnel") {
					t.Fatalf("missing permission scope or unnecessary tunnel instructions: %s", out.String())
				}
				if installer.calls != 1 || (code != 0 && len(installer.terminalConfigs) != 0) {
					t.Fatalf("unexpected bootstrap or terminal calls: %+v", installer)
				}
				if command == "setup" && code != 0 {
					if _, err := os.Stat(path); !os.IsNotExist(err) {
						t.Fatalf("setup wrote a config without consent, stat error: %v", err)
					}
					return
				}
				cfg, err := config.Load(path)
				if err != nil || cfg.UseSandboxOverride != (code == 0) {
					t.Fatalf("unexpected saved config %#v, err %v", cfg, err)
				}
				if code == 0 && (len(installer.terminalConfigs) != 1 || installer.terminalConfigs[0] != cfg || installer.bootstrapConfig.UseSandboxOverride) {
					t.Fatalf("first consent was not synced once: %+v", installer)
				}
			})
		}
	}
}

func TestRepairExplicitlyRevokesSandboxOverride(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		args         []string
		wantOverride bool
	}{
		{"interactive", []string{"repair", "--sandbox-override=false"}, false},
		{"json", []string{"repair", "--json", "--sandbox-override=false"}, false},
		{"upgrade_only", []string{"repair", "--upgrade"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			cfg := config.Config{Version: 1, RemoteDir: "~/project", Plan: route.Plan{Mode: route.DirectRemote},
				Target: sshcmd.Target{Host: "example.com", User: "tester", Port: 22}, UseSandboxOverride: true}
			if err := config.Save(path, cfg); err != nil {
				t.Fatal(err)
			}
			installer := &fakeInstaller{report: remote.Report{Sandbox: "blocked", Auth: "logged-in"}}
			var out bytes.Buffer
			input := strings.NewReader("yes\n")
			app := App{In: input, Out: &out, Err: &out, ConfigPath: path, Installer: installer}
			if code := app.Run(context.Background(), tc.args); code != 0 || input.Len() != len("yes\n") {
				t.Fatalf("repair failed or prompted again: exit %d, %s", code, out.String())
			}
			saved, err := config.Load(path)
			cfg.UseSandboxOverride = tc.wantOverride
			if err != nil || saved != cfg || installer.bootstrapConfig != cfg || installer.calls != 1 || len(installer.terminalConfigs) != 0 {
				t.Fatalf("wrong local or remote permissions: saved %+v, error %v, installer %+v", saved, err, installer)
			}
			if tc.name == "json" && !json.Valid(out.Bytes()) {
				t.Fatalf("invalid JSON: %s", out.String())
			}
		})
	}
}

func TestTerminalConfigurationAfterBootstrap(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"setup", "repair"} {
		for _, scenario := range []string{"sync_failure", "explicit", "saved", "json_unconfirmed", "supported"} {
			if command == "setup" && scenario == "saved" {
				continue
			}
			t.Run(command+"/"+scenario, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "config.json")
				cfg := config.Config{Version: 1, RemoteDir: "~/my project", Plan: route.Plan{Mode: route.ReverseSOCKS},
					Target: sshcmd.Target{Host: "example.com", User: "tester", Port: 22}, UseSandboxOverride: scenario == "saved"}
				args := []string{"--lang", "zh", command}
				if command == "setup" {
					args = append(args, "--ssh-command", "ssh tester@example.com", "--remote-dir", cfg.RemoteDir)
				} else if err := config.Save(path, cfg); err != nil {
					t.Fatal(err)
				}
				before, _ := os.ReadFile(path)
				installer := &fakeInstaller{report: remote.Report{Sandbox: "blocked", Auth: "logged-in"}}
				var out bytes.Buffer
				app := App{In: strings.NewReader("y\n"), Out: &out, Err: &out, ConfigPath: path, Installer: installer,
					Prober:     fakeProber{local: map[string]probe.Result{"": {Status: 401}}},
					CheckPorts: func(context.Context, config.Config) error { return nil }}
				wantCode, wantSync := 0, 0
				switch scenario {
				case "sync_failure":
					installer.terminalErr = io.ErrClosedPipe
					wantCode, wantSync = 1, 1
				case "explicit":
					args = append(args, "--sandbox-override")
				case "json_unconfirmed":
					args = append(args, "--json")
					wantCode = 3
				case "supported":
					installer.report.Sandbox = "supported"
				}
				code := app.Run(context.Background(), args)
				if code != wantCode || installer.calls != 1 || len(installer.terminalConfigs) != wantSync ||
					installer.bootstrapConfig.UseSandboxOverride != (scenario == "explicit" || scenario == "saved") {
					t.Fatalf("exit %d, calls %+v, output %s", code, installer, out.String())
				}
				if code != 0 {
					after, _ := os.ReadFile(path)
					if !bytes.Equal(before, after) || strings.Contains(out.String(), "配置已保存") || strings.Contains(out.String(), "修复完成") {
						t.Fatalf("unsynced config saved or reported success: %s", out.String())
					}
					if wantSync == 1 && (!installer.terminalConfigs[0].UseSandboxOverride || !strings.Contains(out.String(), "codex resume") || !strings.Contains(out.String(), io.ErrClosedPipe.Error())) {
						t.Fatalf("missing consent warning or sync failure: %s", out.String())
					}
					if scenario == "json_unconfirmed" && (!json.Valid(out.Bytes()) || !strings.Contains(out.String(), "sandbox_confirmation_required")) {
						t.Fatalf("expected structured confirmation error: %s", out.String())
					}
					return
				}
				for _, want := range []string{"codex-remote open", "codex-remote tunnel", "codex resume"} {
					if !strings.Contains(out.String(), want) {
						t.Errorf("missing %s in %s", want, out.String())
					}
				}
			})
		}
	}
}
