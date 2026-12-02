package remote

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

type fakeScriptRunner struct {
	name   string
	args   []string
	script string
	output string
	err    error
}

type fakeCloser struct{ calls int }

func (f *fakeCloser) Close(context.Context, sshcmd.Target) error {
	f.calls++
	return nil
}

func (f *fakeScriptRunner) Run(_ context.Context, name string, args []string, script string, _ io.Writer) (string, error) {
	f.name, f.args, f.script = name, append([]string(nil), args...), script
	return f.output, f.err
}

func TestInstallerBootstrapsThroughConfiguredTunnelAndParsesReport(t *testing.T) {
	t.Parallel()

	runner := &fakeScriptRunner{output: `progress
CODEX_REMOTE_RESULT_BEGIN
CODEX_REMOTE_CODEX=codex-cli 0.173.0
CODEX_REMOTE_RG=ripgrep 14.1.1
CODEX_REMOTE_AUTH=logged-in
CODEX_REMOTE_SANDBOX=blocked
CODEX_REMOTE_RESULT_END
`}
	cfg := config.Config{
		Target:          sshcmd.Target{User: "root", Host: "example.com", Port: 14171},
		Plan:            route.Plan{Mode: route.ReverseSOCKS},
		RemoteHTTPPort:  17891,
		RemoteSOCKSPort: 17890,
	}
	report, err := (Installer{Runner: runner}).Bootstrap(context.Background(), cfg, BootstrapOptions{Login: true}, io.Discard)
	if err != nil {
		t.Fatalf("Bootstrap() error = %v", err)
	}
	if report.CodexVersion != "codex-cli 0.173.0" || report.Auth != "logged-in" || report.Sandbox != "blocked" {
		t.Fatalf("Bootstrap() report = %#v", report)
	}
	joined := strings.Join(runner.args, " ")
	for _, want := range []string{"-T", "-p 14171", "-R 127.0.0.1:17890", "root@example.com", "sh -s"} {
		if !strings.Contains(joined, want) {
			t.Errorf("SSH args do not contain %q: %s", want, joined)
		}
	}
	if runner.name != "ssh" || !strings.Contains(runner.script, "codex login --device-auth") {
		t.Fatalf("runner invocation was not a bootstrap: %#v", runner)
	}
}

func TestInstallerClosesReusedMasterAfterBootstrap(t *testing.T) {
	t.Parallel()

	runner := &fakeScriptRunner{output: `CODEX_REMOTE_RESULT_BEGIN
CODEX_REMOTE_CODEX=codex-cli 0.173.0
CODEX_REMOTE_RG=ripgrep 14.1.1
CODEX_REMOTE_AUTH=logged-in
CODEX_REMOTE_SANDBOX=supported
CODEX_REMOTE_RESULT_END`}
	closer := &fakeCloser{}
	cfg := config.Config{
		Target: sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		Plan:   route.Plan{Mode: route.DirectRemote},
	}
	_, err := (Installer{Runner: runner, Closer: closer}).Bootstrap(
		context.Background(), cfg, BootstrapOptions{}, io.Discard,
	)
	if err != nil {
		t.Fatal(err)
	}
	if closer.calls != 1 {
		t.Fatalf("Close() calls = %d, want 1", closer.calls)
	}
}

func TestParseReportRejectsMissingMarkers(t *testing.T) {
	t.Parallel()

	if _, err := ParseReport("ordinary output only"); err == nil {
		t.Fatal("ParseReport() error = nil, want missing marker error")
	}
}

func TestCleanupRemovesOnlyToolOwnedRemoteState(t *testing.T) {
	t.Parallel()

	runner := &fakeScriptRunner{}
	cfg := config.Config{
		Target: sshcmd.Target{User: "root", Host: "example.com", Port: 14171},
		Plan:   route.Plan{Mode: route.ReverseSOCKS},
	}
	if err := (Installer{Runner: runner}).Cleanup(context.Background(), cfg, io.Discard); err != nil {
		t.Fatalf("Cleanup() error = %v", err)
	}
	joined := strings.Join(runner.args, " ")
	if strings.Contains(joined, " -R ") {
		t.Fatalf("cleanup unexpectedly opened a tunnel: %s", joined)
	}
	for _, want := range []string{".local/share/codex-remote", ".local/state/codex-remote"} {
		if !strings.Contains(runner.script, want) {
			t.Errorf("cleanup script does not contain %q", want)
		}
	}
	for _, forbidden := range []string{"rm -rf \"$HOME/.codex", "rm -f \"$HOME/.local/bin/codex", "ripgrep"} {
		if strings.Contains(runner.script, forbidden) {
			t.Errorf("cleanup script contains destructive target %q", forbidden)
		}
	}
}
