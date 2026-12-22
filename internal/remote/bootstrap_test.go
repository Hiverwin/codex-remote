package remote

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

func TestBootstrapScriptInstallsAdapterCodexAndGuidesLogin(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		Target:          sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		RemoteDir:       "/root/project with space",
		Plan:            route.Plan{Mode: route.ReverseSOCKS},
		RemoteHTTPPort:  17891,
		RemoteSOCKSPort: 17890,
	}
	script, err := BootstrapScript(cfg, BootstrapOptions{Login: true})
	if err != nil {
		t.Fatalf("BootstrapScript() error = %v", err)
	}
	for _, want := range []string{
		"Loopback HTTP CONNECT to SOCKS5 adapter",
		"ensure-adapter.sh",
		"HTTP_PROXY=http://127.0.0.1:17891",
		"github.com/openai/codex/releases/$release/codex-package-",
		"codex-code-mode-host",
		"codex login status",
		"codex login --device-auth",
		"apt-get install -y ripgrep",
		"mkdir -p '/root/project with space'",
		"CODEX_REMOTE_RESULT_BEGIN",
		"$DATA/env.sh",
		"# >>> codex-remote environment >>>",
		"$HOME/.bashrc",
		"$HOME/.zshrc",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("bootstrap script does not contain %q", want)
		}
	}
	for _, forbidden := range []string{"password=", "auth.json", "OPENAI_API_KEY="} {
		if strings.Contains(script, forbidden) {
			t.Errorf("bootstrap script contains secret-like text %q", forbidden)
		}
	}
}

func TestBootstrapShellEnvironmentPersistsProxyForVSCodeTerminals(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		Target:         sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		Plan:           route.Plan{Mode: route.ReverseHTTP, LocalProxy: "127.0.0.1:7890"},
		RemoteHTTPPort: 18891,
	}
	script, err := BootstrapScript(cfg, BootstrapOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"export HTTP_PROXY=http://127.0.0.1:18891",
		"export HTTPS_PROXY=\"$HTTP_PROXY\"",
		"export PATH=\"$HOME/.local/bin:$PATH\"",
		"codex-remote environment",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("bootstrap script does not persist %q", want)
		}
	}
}

func TestBootstrapScriptHasValidPOSIXShellSyntax(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		Target: sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		Plan:   route.Plan{Mode: route.ReverseSOCKS},
	}
	script, err := BootstrapScript(cfg, BootstrapOptions{Login: true, Upgrade: true})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "bootstrap.sh")
	if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("sh", "-n", path).CombinedOutput(); err != nil {
		t.Fatalf("bootstrap shell syntax is invalid: %v\n%s", err, output)
	}
}

func TestAdapterPIDIsVerifiedBeforeReuseOrTermination(t *testing.T) {
	t.Parallel()

	for name, script := range map[string]string{
		"ensure":  ensureAdapterScript,
		"cleanup": cleanupScript,
	} {
		if !strings.Contains(script, `ps -p "$pid" -o args=`) || !strings.Contains(script, "adapter.py") {
			t.Errorf("%s script does not verify PID ownership before acting", name)
		}
	}
}

func TestBootstrapScriptDirectRouteDoesNotStartAdapter(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		Target: sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		Plan:   route.Plan{Mode: route.DirectRemote},
	}
	script, err := BootstrapScript(cfg, BootstrapOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(script, "./ensure-adapter.sh\n") {
		t.Fatal("direct route unexpectedly starts the adapter")
	}
	if strings.Contains(script, "codex login --device-auth") {
		t.Fatal("Login=false unexpectedly starts device login")
	}
}

func TestBootstrapRunsIdempotentlyWithExistingCodex(t *testing.T) {
	t.Parallel()

	home := t.TempDir()
	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	writeExecutable(t, filepath.Join(bin, "codex"), "#!/bin/sh\n"+
		"if [ \"${1:-}\" = \"--version\" ]; then echo \"codex-cli 0.173.0\"; exit 0; fi\n"+
		"if [ \"${1:-}\" = \"login\" ] && [ \"${2:-}\" = \"status\" ]; then exit 0; fi\n"+
		"exit 0\n")
	writeExecutable(t, filepath.Join(bin, "codex-code-mode-host"), "#!/bin/sh\nexit 0\n")
	writeExecutable(t, filepath.Join(bin, "codex-exec-server"), "#!/bin/sh\nexit 0\n")
	writeExecutable(t, filepath.Join(bin, "rg"), "#!/bin/sh\necho \"ripgrep 14.1.1\"\n")
	cfg := config.Config{
		Target:    sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		RemoteDir: "~/workspace", Plan: route.Plan{Mode: route.DirectRemote},
	}
	script, err := BootstrapScript(cfg, BootstrapOptions{Login: true})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "bootstrap.sh")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", path)
	cmd.Env = append(os.Environ(), "HOME="+home, "PATH="+bin+":/usr/bin:/bin")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bootstrap failed: %v\n%s", err, output)
	}
	report, err := ParseReport(string(output))
	if err != nil {
		t.Fatalf("ParseReport() error = %v\n%s", err, output)
	}
	if report.CodexVersion != "codex-cli 0.173.0" || report.Auth != "logged-in" {
		t.Fatalf("report = %#v", report)
	}
	if _, err := os.Stat(filepath.Join(home, "workspace")); err != nil {
		t.Fatalf("remote project directory was not created: %v", err)
	}
}

func TestBootstrapDoesNotTreatCodexWithoutCodeModeHostAsComplete(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		Target: sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		Plan:   route.Plan{Mode: route.DirectRemote},
	}
	script, err := BootstrapScript(cfg, BootstrapOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(script, `codex_helper_ready "$cli_dir/codex-code-mode-host"`) {
		t.Fatal("bootstrap still considers a bare codex executable a complete installation")
	}
}

func TestBootstrapVerifiesRemoteFilesystemAfterLogin(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ mode, wantErr string }{
		{"ok", ""}, {"no_device_login", ""}, {"sh", "shell check"},
		{"ls", "directory check"}, {"mktemp", "temporary file check"}, {"readback", "temporary file check"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			home := t.TempDir()
			bin := filepath.Join(home, ".local", "bin")
			project := filepath.Join(home, "private 'project'")
			scratch := filepath.Join(home, "private scratch")
			for _, dir := range []string{bin, project, scratch} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(project, "private-file"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			for _, tool := range []string{"codex-code-mode-host", "codex-exec-server", "rg"} {
				writeExecutable(t, filepath.Join(bin, tool), "#!/bin/sh\nexit 0\n")
			}
			writeExecutable(t, filepath.Join(bin, "codex"), `#!/bin/sh
case "$*" in
  --version) echo codex-cli 0.179.0 ;;
  "login status") touch "$HOME/logged-in" ;;
  *) echo 'unexpected Codex call' >&2; exit 1 ;;
esac
`)
			writeExecutable(t, filepath.Join(bin, "mktemp"), `#!/bin/sh
test -f "$HOME/logged-in" || exit 1
touch "$HOME/checked"
exec /usr/bin/mktemp "$HOME/private scratch/check.XXXXXXXX"
`)
			switch tc.mode {
			case "sh", "ls", "mktemp":
				writeExecutable(t, filepath.Join(bin, tc.mode), "#!/bin/sh\necho 'private error' >&2\nexit 1\n")
			case "readback":
				writeExecutable(t, filepath.Join(bin, "cat"), `#!/bin/sh
case "$*" in *"private scratch"*) echo corrupt ;; *) exec /bin/cat "$@" ;; esac
`)
			}
			script, err := BootstrapScript(config.Config{
				Plan: route.Plan{Mode: route.DirectRemote}, RemoteDir: "~/private 'project'",
			}, BootstrapOptions{Login: tc.mode != "no_device_login"})
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("/bin/sh", "-s")
			cmd.Stdin = strings.NewReader(script)
			cmd.Env = []string{"HOME=" + home, "PATH=" + bin + ":/usr/bin:/bin"}
			out, err := cmd.CombinedOutput()
			if strings.Contains(string(out), "private") || (err == nil) != (tc.wantErr == "") {
				t.Fatalf("unexpected output or status: %v, %s", err, out)
			}
			if tc.wantErr == "" {
				if _, err := os.Stat(filepath.Join(home, "checked")); err != nil {
					t.Fatal("temporary file check did not run after login")
				}
			} else if !strings.Contains(strings.ToLower(string(out)), tc.wantErr) || strings.Contains(string(out), "CODEX_REMOTE_RESULT_BEGIN") {
				t.Fatalf("expected failure before success report: %s", out)
			}
			if _, err := os.Stat(filepath.Join(home, ".bashrc")); tc.wantErr != "" && !os.IsNotExist(err) {
				t.Fatal("failed installation changed the shell profile")
			}
			if files, err := os.ReadDir(scratch); err != nil || len(files) != 0 {
				t.Fatal("temporary file leaked")
			}
			if files, err := os.ReadDir(project); err != nil || len(files) != 1 || files[0].Name() != "private-file" {
				t.Fatal("project contents changed")
			}
		})
	}
}

func TestPythonRuntimeSelectionFallsBackToPythonCommand(t *testing.T) {
	t.Parallel()

	python3, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is required to verify the fallback selector")
	}
	bin := t.TempDir()
	writeExecutable(t, filepath.Join(bin, "python"), "#!/bin/sh\nexec \"$REAL_PYTHON\" \"$@\"\n")
	cmd := exec.Command("/bin/sh", "-c", pythonRuntimeScript+"\nselect_python3")
	cmd.Env = []string{"PATH=" + bin, "HOME=" + t.TempDir(), "REAL_PYTHON=" + python3}
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("selector did not accept a Python 3 `python` command: %v\n%s", err, output)
	}
	if got := strings.TrimSpace(string(output)); got != filepath.Join(bin, "python") {
		t.Fatalf("selected runtime = %q, want %q", got, filepath.Join(bin, "python"))
	}
}

func TestRemoteScriptsUseSelectedPythonRuntime(t *testing.T) {
	t.Parallel()

	for name, script := range map[string]string{
		"adapter":   ensureAdapterScript,
		"installer": installCodexScript,
	} {
		if !strings.Contains(script, "select_python3") || !strings.Contains(script, `"$PYTHON_BIN"`) {
			t.Errorf("%s script does not use the selected Python 3 runtime", name)
		}
	}
}

func writeExecutable(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
		t.Fatal(err)
	}
}
