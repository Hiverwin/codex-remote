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

func TestTunnelSSHArgsOnlyForwardSavedPorts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode           route.Mode
		proxy, forward string
	}{
		{route.DirectRemote, "", ""},
		{route.ReverseSOCKS, "", "127.0.0.1:19100"},
		{route.ReverseHTTP, "127.0.0.1:7980", "127.0.0.1:19101:127.0.0.1:7980"},
		{route.ReverseSOCKSProxy, "127.0.0.1:7981", "127.0.0.1:19100:127.0.0.1:7981"},
	} {
		t.Run(string(tc.mode), func(t *testing.T) {
			cfg := config.Config{
				Target:          sshcmd.Target{User: "user", Host: "example.invalid", Port: 2222},
				Plan:            route.Plan{Mode: tc.mode, LocalProxy: tc.proxy},
				RemoteSOCKSPort: 19100, RemoteHTTPPort: 19101,
				RemoteDir: "~/project", UseSandboxOverride: true,
			}
			args, err := BuildTunnelSSHArgs(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if tc.forward == "" {
				if len(args) != 0 {
					t.Fatalf("direct access launched ssh: %q", args)
				}
				return
			}
			for _, want := range []string{"-N", "-T", "ExitOnForwardFailure=yes", "ServerAliveInterval=30", "ServerAliveCountMax=3"} {
				if !slices.Contains(args, want) {
					t.Errorf("missing %q in %q", want, args)
				}
			}
			joined := strings.Join(args, " ")
			if !strings.Contains(joined, "-p 2222") || !strings.Contains(joined, "-R "+tc.forward+" ") ||
				args[len(args)-1] != "user@example.invalid" || slices.Contains(args, "-t") || slices.Contains(args, "-f") {
				t.Fatalf("expected a foreground tunnel without any remote command: %q", args)
			}
			if strings.Contains(joined, "-S none") != (runtime.GOOS != "windows") || strings.Contains(joined, "Control") {
				t.Fatalf("unexpected control socket options: %q", args)
			}
		})
	}
}

func TestTunnelRejectsUnsafeDestination(t *testing.T) {
	cfg := config.Config{Target: sshcmd.Target{User: "user", Host: "example.invalid", Port: 22},
		Plan: route.Plan{Mode: route.ReverseHTTP, LocalProxy: "192.168.1.20:7890"}}
	if _, err := BuildTunnelSSHArgs(cfg); err == nil {
		t.Fatal("accepted a non-loopback proxy")
	}
}
