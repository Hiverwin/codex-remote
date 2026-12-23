package launch

import (
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

func TestBuildSSHArgsForHTTPProxy(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		Target:         sshcmd.Target{User: "root", Host: "example.com", Port: 14171},
		RemoteDir:      "/root/project with space",
		Plan:           route.Plan{Mode: route.ReverseHTTP, LocalProxy: "127.0.0.1:7890"},
		RemoteHTTPPort: 17891,
	}

	args, err := BuildSSHArgs(cfg)
	if err != nil {
		t.Fatalf("BuildSSHArgs() error = %v", err)
	}
	for _, want := range []string{
		"-p", "14171", "-R", "127.0.0.1:17891:127.0.0.1:7890",
		"root@example.com",
	} {
		if !slices.Contains(args, want) {
			t.Errorf("args %q do not contain %q", args, want)
		}
	}
	remote := args[len(args)-1]
	if !strings.Contains(remote, "cd -- '/root/project with space'") {
		t.Errorf("remote command does not safely quote project path: %q", remote)
	}
	if !strings.Contains(remote, "HTTPS_PROXY='http://127.0.0.1:17891'") {
		t.Errorf("remote command does not set HTTPS_PROXY: %q", remote)
	}
	if !strings.Contains(remote, "codex --no-daemon") {
		t.Errorf("remote command does not launch Codex: %q", remote)
	}
}

func TestBootstrapCommandReusesSSHButInteractiveOpenDoesNot(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		Target: sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		Plan:   route.Plan{Mode: route.DirectRemote},
	}
	bootstrap, err := BuildSSHCommandArgs(cfg, "sh -s", false)
	if err != nil {
		t.Fatal(err)
	}
	interactive, err := BuildSSHArgs(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(bootstrap, "ControlMaster=auto") != (runtime.GOOS != "windows") {
		t.Fatalf("unexpected bootstrap connection options: %v", bootstrap)
	}
	if strings.Contains(strings.Join(interactive, " "), "ControlMaster=auto") {
		t.Fatal("interactive open would leave a persistent reverse forwarding master")
	}
}

func TestForwardingOptionsByPlatform(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		Target: sshcmd.Target{User: "root", Host: "example.com", Port: 2222},
		Plan:   route.Plan{Mode: route.ReverseSOCKS},
	}
	for _, goos := range []string{"windows", "linux", "darwin"} {
		for _, tc := range []struct {
			tty  bool
			mode connectionMode
		}{{true, attachMaster}, {false, attachMaster}, {false, reuseMaster}, {false, standaloneTunnel}} {
			args, _, _, err := connectionArgs(cfg, tc.tty, tc.mode, goos)
			if err != nil {
				t.Fatal(err)
			}
			joined := strings.Join(args, " ")
			for _, want := range []string{"-R 127.0.0.1:17890", "-p 2222", "ExitOnForwardFailure=yes", "ServerAliveInterval=30", "ServerAliveCountMax=3"} {
				if !strings.Contains(joined, want) {
					t.Errorf("%s: missing %q in %s", goos, want, joined)
				}
			}
			mux := goos != "windows" && tc.mode != standaloneTunnel
			persist := mux && tc.mode == reuseMaster
			if strings.Contains(joined, "ControlPath=") != mux ||
				strings.Contains(joined, "ControlPersist=") != persist ||
				strings.Contains(joined, "ControlMaster=") != mux ||
				slices.Contains(args, "ControlMaster=auto") != persist ||
				strings.Contains(joined, "-S none") != (goos != "windows" && tc.mode == standaloneTunnel) {
				t.Errorf("%s: unexpected forwarding options: %s", goos, joined)
			}
		}
	}
}

func TestBuildSSHArgsRejectsNonLoopbackProxy(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		Target: sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		Plan:   route.Plan{Mode: route.ReverseHTTP, LocalProxy: "192.168.1.8:7890"},
	}
	if _, err := BuildSSHArgs(cfg); err == nil {
		t.Fatal("BuildSSHArgs() error = nil, want non-loopback proxy rejection")
	}
}

func TestBuildSSHArgsAddsSandboxOverrideOnlyWhenConfigured(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		Target:             sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		Plan:               route.Plan{Mode: route.DirectRemote},
		UseSandboxOverride: true,
	}
	args, err := BuildSSHArgs(cfg)
	if err != nil {
		t.Fatalf("BuildSSHArgs() error = %v", err)
	}
	remote := args[len(args)-1]
	if !strings.Contains(remote, "--sandbox danger-full-access --ask-for-approval on-request") {
		t.Fatalf("remote command missing explicit sandbox override: %q", remote)
	}
}

func TestRemoteCodexPrefersUserLocalBinary(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		Target: sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		Plan:   route.Plan{Mode: route.DirectRemote},
	}
	for name, build := range map[string]func(config.Config) ([]string, error){
		"open":       BuildSSHArgs,
		"app-server": BuildAppServerSSHArgs,
	} {
		args, err := build(cfg)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		remote := args[len(args)-1]
		if !strings.Contains(remote, `PATH="$HOME/.local/bin:$PATH"`) {
			t.Errorf("%s does not prefer ~/.local/bin: %q", name, remote)
		}
	}
}

func TestBuildSSHArgsRejectsTamperedTargetAndPort(t *testing.T) {
	t.Parallel()

	tests := []config.Config{
		{Target: sshcmd.Target{User: "-o", Host: "example.com", Port: 22}, Plan: route.Plan{Mode: route.DirectRemote}},
		{Target: sshcmd.Target{User: "root", Host: "example.com", Port: 70000}, Plan: route.Plan{Mode: route.DirectRemote}},
		{Target: sshcmd.Target{User: "root", Host: "example.com", Port: 22}, Plan: route.Plan{Mode: route.ReverseHTTP, LocalProxy: "127.0.0.1:7890"}, RemoteHTTPPort: -1},
	}
	for _, cfg := range tests {
		if _, err := BuildSSHArgs(cfg); err == nil {
			t.Errorf("BuildSSHArgs(%#v) error = nil, want rejection", cfg)
		}
	}
}

func TestReverseSOCKSStartsAdapterAndGivesCodexHTTPProxy(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		Target:          sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		RemoteDir:       "/root/project",
		Plan:            route.Plan{Mode: route.ReverseSOCKS},
		RemoteHTTPPort:  17891,
		RemoteSOCKSPort: 17890,
	}
	args, err := BuildSSHArgs(cfg)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"-R 127.0.0.1:17890",
		"$HOME/.local/share/codex-remote/ensure-adapter.sh",
		"HTTPS_PROXY='http://127.0.0.1:17891'",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("SSH args do not contain %q: %s", want, joined)
		}
	}
	if strings.Contains(joined, "socks5h://") {
		t.Fatalf("Codex was given a SOCKS proxy instead of the HTTP adapter: %s", joined)
	}
}

func TestAppServerInheritsHTTPProxyWithoutAllocatingTTY(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		Target: sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		Plan:   route.Plan{Mode: route.ReverseSOCKS},
	}
	args, err := BuildAppServerSSHArgs(cfg)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{" -T ", "HTTPS_PROXY='http://127.0.0.1:17891'", "codex app-server"} {
		if !strings.Contains(" "+joined+" ", want) {
			t.Errorf("app-server args do not contain %q: %s", want, joined)
		}
	}
	if strings.Contains(joined, "--no-daemon") {
		t.Fatalf("app-server args contain TUI-only flag: %s", joined)
	}
}

func TestAppServerInheritsConfirmedSandboxOverride(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		Target:             sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		Plan:               route.Plan{Mode: route.DirectRemote},
		UseSandboxOverride: true,
	}
	args, err := BuildAppServerSSHArgs(cfg)
	if err != nil {
		t.Fatal(err)
	}
	remote := args[len(args)-1]
	if !strings.Contains(remote, "codex --sandbox danger-full-access --ask-for-approval on-request app-server") {
		t.Fatalf("app-server did not inherit the confirmed sandbox override: %q", remote)
	}
}

func TestVerifySSHUsesSameRemoteEnvironmentWithoutTTY(t *testing.T) {
	cfg := config.Config{Target: sshcmd.Target{User: "root", Host: "example.com", Port: 22}, RemoteDir: "~/with space", Plan: route.Plan{Mode: route.ReverseSOCKS}, RemoteSOCKSPort: 18999, RemoteHTTPPort: 19000}
	args, err := BuildVerifySSHArgs(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"-T", "127.0.0.1:18999", "with space", "ensure-adapter.sh", "http://127.0.0.1:19000", " sh -s"} {
		if !strings.Contains(strings.Join(args, " "), want) {
			t.Errorf("missing %q in %q", want, args)
		}
	}
}
