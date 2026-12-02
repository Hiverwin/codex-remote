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
		"github.com/openai/codex/releases/latest/download/codex-",
		"codex login status",
		"codex login --device-auth",
		"apt-get install -y ripgrep",
		"mkdir -p '/root/project with space'",
		"CODEX_REMOTE_RESULT_BEGIN",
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

func writeExecutable(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
		t.Fatal(err)
	}
}
