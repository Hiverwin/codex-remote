package probe

import (
	"context"
	"errors"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

func TestExecRunnerDoesNotConsumeWizardInput(t *testing.T) {
	if os.Getenv("CODEX_REMOTE_TEST_ECHO_STDIN") == "1" {
		_, _ = io.Copy(os.Stdout, os.Stdin)
		os.Exit(0)
	}
	t.Setenv("CODEX_REMOTE_TEST_ECHO_STDIN", "1")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	input, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	if _, err := writer.WriteString("y\n"); err != nil {
		t.Fatal(err)
	}
	writer.Close()
	original := os.Stdin
	os.Stdin = input
	defer func() { os.Stdin = original }()

	output, err := (ExecRunner{}).Run(context.Background(), self, "-test.run=^TestExecRunnerDoesNotConsumeWizardInput$")
	if err != nil || output != "" {
		t.Fatalf("probe inherited wizard input %q, err %v", output, err)
	}
}

type fakeRunner struct {
	output string
	err    error
	name   string
	args   []string
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) (string, error) {
	f.name = name
	f.args = append([]string(nil), args...)
	return f.output, f.err
}

func TestLocalUsesResponsesEndpointAndProxy(t *testing.T) {
	t.Parallel()

	runner := &fakeRunner{output: "401"}
	p := Prober{Runner: runner}
	got := p.Local(context.Background(), "http://127.0.0.1:7890")
	if got.Status != 401 || got.Error != "" {
		t.Fatalf("Local() = %#v", got)
	}
	joined := strings.Join(runner.args, " ")
	if runner.name != "curl" || !strings.Contains(joined, ResponsesURL) {
		t.Fatalf("curl invocation = %s %s", runner.name, joined)
	}
	if !strings.Contains(joined, "--proxy http://127.0.0.1:7890") {
		t.Fatalf("curl invocation missing proxy: %s", joined)
	}
	if !strings.Contains(joined, "--noproxy  --proxy") {
		t.Fatalf("curl invocation does not override NO_PROXY: %s", joined)
	}
}

func TestCurlDiscardsResponseOnLocalPlatform(t *testing.T) {
	t.Parallel()
	for _, proxy := range []string{"", "http://127.0.0.1:7890", "socks5://127.0.0.1:7891"} {
		runner := &fakeRunner{output: "401"}
		(Prober{Runner: runner}).Local(context.Background(), proxy)
		if !strings.Contains(strings.Join(runner.args, " "), "-o "+os.DevNull+" -w %{http_code}") {
			t.Fatalf("incorrect local curl output: %q", runner.args)
		}
	}
}

func TestRemoteUsesSSHWithoutLocalShell(t *testing.T) {
	t.Parallel()

	runner := &fakeRunner{output: "204"}
	p := Prober{Runner: runner}
	got := p.Remote(context.Background(), sshcmd.Target{User: "root", Host: "example.com", Port: 14171})
	if got.Status != 204 {
		t.Fatalf("Remote() = %#v", got)
	}
	if runner.name != "ssh" {
		t.Fatalf("runner name = %q, want ssh", runner.name)
	}
	joined := strings.Join(runner.args, " ")
	for _, want := range []string{"ControlMaster=auto", "ControlPersist=120", "ControlPath=~/.ssh/codex-remote-%C"} {
		if strings.Contains(joined, want) != (runtime.GOOS != "windows") {
			t.Errorf("unexpected SSH option %q on %s: %s", want, runtime.GOOS, joined)
		}
	}
	if !strings.Contains(joined, "-o /dev/null -w %{http_code}") {
		t.Fatalf("remote curl must use the Linux null device: %s", joined)
	}
	if strings.Contains(strings.Join(runner.args, " "), ";") {
		t.Fatal("SSH probe unexpectedly contains command separator")
	}
}

func TestCommandFailureReturnsStatusZero(t *testing.T) {
	t.Parallel()

	runner := &fakeRunner{err: errors.New("timeout")}
	got := (Prober{Runner: runner}).Local(context.Background(), "")
	if got.Status != 0 || !strings.Contains(got.Error, "timeout") {
		t.Fatalf("Local() = %#v", got)
	}
}

func TestLocalProbeMatchesAdapterDNS(t *testing.T) {
	runner := &fakeRunner{output: "401"}
	(Prober{Runner: runner}).Local(context.Background(), "socks5://127.0.0.1:5199")
	if !strings.Contains(strings.Join(runner.args, " "), "--proxy socks5h://127.0.0.1:5199") {
		t.Fatalf("expected SOCKS remote DNS: %q", runner.args)
	}
}
