package cli

import (
	"bytes"
	"context"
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
				app := App{
					In: tc.input, Out: &out, Err: &out, ConfigPath: path,
					Prober: fakeProber{remote: probe.Result{Status: 401}}, ProxyFinder: fakeProxyFinder{},
					Installer: &fakeInstaller{report: remote.Report{Auth: "logged-in", Sandbox: "blocked"}},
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
			})
		}
	}
}
