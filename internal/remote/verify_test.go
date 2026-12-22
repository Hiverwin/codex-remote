package remote

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

// Simulate the SSH transport and the model. Run the generated verification
// command with a real shell and keep the real filesystem and JSONL boundaries.
func TestVerifyTools(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	bin := filepath.Join(home, ".local", "bin")
	project := filepath.Join(home, "private 'project' name")
	for _, dir := range []string{bin, project} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	secret := filepath.Join(project, "private-file")
	if err := os.WriteFile(secret, []byte("private-data"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("TEST_PYTHON", python)
	t.Setenv("TEST_PROJECT", project)
	writeExecutable(t, filepath.Join(bin, "ssh"), `#!/bin/sh
for last; do :; done
exec /bin/sh -c "$last"
`)
	writeExecutable(t, filepath.Join(bin, "codex"), fakeVerifyCodex)
	for _, tc := range []struct {
		mode string
		want ToolCheck
		ok   bool
	}{
		{"normal", ToolCheck{true, true, true}, true},
		{"override", ToolCheck{true, true, true}, true},
		{"only_text", ToolCheck{}, false},
		{"failed_event", ToolCheck{}, false},
		{"missing_exit", ToolCheck{}, false},
		{"missing_output", ToolCheck{true, true, false}, false},
		{"cannot_list", ToolCheck{true, false, true}, false},
		{"codex_error", ToolCheck{}, false},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			t.Setenv("TEST_MODE", tc.mode)
			record := filepath.Join(t.TempDir(), "workspace")
			t.Setenv("TEST_RECORD", record)
			cfg := config.Config{
				Target:    sshcmd.Target{User: "user", Host: "example.com", Port: 22},
				RemoteDir: project, Plan: route.Plan{Mode: route.ReverseHTTP, LocalProxy: "127.0.0.1:7800"},
				UseSandboxOverride: tc.mode == "override",
			}
			got, err := VerifyTools(context.Background(), cfg)
			if (err == nil) != tc.ok || got != tc.want {
				t.Fatalf("got %+v, %v; want %+v, ok=%v", got, err, tc.want, tc.ok)
			}
			if err != nil && strings.Contains(err.Error(), "private") {
				t.Fatalf("exposed diagnostic data: %v", err)
			}
			work, readErr := os.ReadFile(record)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if _, statErr := os.Stat(string(work)); !os.IsNotExist(statErr) {
				t.Fatalf("temporary workspace leaked: %v", statErr)
			}
			files, _ := os.ReadDir(project)
			data, _ := os.ReadFile(secret)
			if len(files) != 1 || string(data) != "private-data" {
				t.Fatal("project was changed")
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = VerifyTools(ctx, config.Config{Target: sshcmd.Target{User: "user", Host: "example.com", Port: 22}, Plan: route.Plan{Mode: route.DirectRemote}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want cancellation", err)
	}
}

const fakeVerifyCodex = `#!/bin/sh
exec "$TEST_PYTHON" - "$@" <<'PY'
import json, os, pathlib, subprocess, sys
mode = os.environ["TEST_MODE"]
args = sys.argv[1:]
assert all(arg in args for arg in ("exec", "--ephemeral", "--json", "--skip-git-repo-check"))
assert args[args.index("--sandbox") + 1] == ("danger-full-access" if mode == "override" else "workspace-write")
assert os.environ["HTTPS_PROXY"] == "http://127.0.0.1:17891"
assert "private" not in args[-1] and os.getcwd() != os.environ["TEST_PROJECT"]
pathlib.Path(os.environ["TEST_RECORD"]).write_text(os.getcwd())
if mode == "codex_error":
    sys.exit("private error")
if mode == "cannot_list":
    pathlib.Path(".project").write_text("nonexistent")
command = args[-1].splitlines()[-1]
output = subprocess.check_output(["/bin/sh", "-c", command]).decode()
assert "private" not in output
if mode == "missing_output":
    os.unlink(".answer")
item = dict(type="command_execution", status="completed", exit_code=0, command="/bin/sh -lc '" + command + "'", aggregated_output=output)
if mode == "only_text":
    item["type"] = "agent_message"
if mode == "failed_event":
    item["exit_code"] = 1
if mode == "missing_exit":
    del item["exit_code"]
print(json.dumps(dict(type="item.completed", item=item)))
print(json.dumps(dict(type="turn.completed")))
PY
`
