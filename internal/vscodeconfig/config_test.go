package vscodeconfig

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

func TestRenderReverseSOCKSHost(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		Target:          sshcmd.Target{User: "root", Host: "connect.example.com", Port: 14171},
		Plan:            route.Plan{Mode: route.ReverseSOCKS},
		RemoteSOCKSPort: 17890,
	}

	block, err := Render(cfg, "autodl-codex")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Host autodl-codex",
		"HostName connect.example.com",
		"Port 14171",
		"User root",
		"RemoteForward 127.0.0.1:17890",
		"ExitOnForwardFailure yes",
		"ServerAliveInterval 30",
		"ServerAliveCountMax 3",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("rendered block does not contain %q:\n%s", want, block)
		}
	}
	if strings.Contains(block, "ControlMaster auto") != (runtime.GOOS != "windows") {
		t.Fatalf("unexpected local connection options:\n%s", block)
	}
}

func TestRenderForwardingByPlatform(t *testing.T) {
	t.Parallel()
	cfg := config.Config{
		Target: sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		Plan:   route.Plan{Mode: route.ReverseHTTP, LocalProxy: "127.0.0.1:7890"},
	}
	for _, goos := range []string{"windows", "linux", "darwin"} {
		block, err := render(cfg, "gpu", goos)
		if err != nil {
			t.Fatal(err)
		}
		for _, option := range []string{"ControlMaster", "ControlPersist", "ControlPath"} {
			if strings.Contains(block, option) != (goos != "windows") {
				t.Errorf("%s: unexpected %s in config:\n%s", goos, option, block)
			}
		}
		if !strings.Contains(block, "RemoteForward 127.0.0.1:17891 127.0.0.1:7890") ||
			!strings.Contains(block, "ExitOnForwardFailure yes") {
			t.Errorf("%s: forwarding options missing:\n%s", goos, block)
		}
	}
}

func TestRenderReverseHTTPHost(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		Target:         sshcmd.Target{User: "ubuntu", Host: "gpu.example.com", Port: 22},
		Plan:           route.Plan{Mode: route.ReverseHTTP, LocalProxy: "127.0.0.1:7890"},
		RemoteHTTPPort: 17891,
	}

	block, err := Render(cfg, "gpu-codex")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(block, "RemoteForward 127.0.0.1:17891 127.0.0.1:7890") {
		t.Fatalf("rendered block has the wrong forwarding rule:\n%s", block)
	}
}

func TestRenderRejectsUnsafeAlias(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		Target: sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		Plan:   route.Plan{Mode: route.DirectRemote},
	}
	if _, err := Render(cfg, "bad alias\nProxyCommand evil"); err == nil {
		t.Fatal("Render() error = nil, want unsafe alias rejection")
	}
}

func TestInstallPreservesUserConfigAndIsIdempotent(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "ssh", "config")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	original := "Host existing\n    HostName existing.example.com\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	block := "Host autodl-codex\n    HostName connect.example.com\n"

	first, err := Install(path, block)
	if err != nil {
		t.Fatal(err)
	}
	if !first.Changed || first.BackupPath == "" {
		t.Fatalf("first install result = %#v", first)
	}
	backup, err := os.ReadFile(first.BackupPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(backup) != original {
		t.Fatalf("backup = %q, want %q", backup, original)
	}

	second, err := Install(path, block)
	if err != nil {
		t.Fatal(err)
	}
	if second.Changed {
		t.Fatalf("second install unexpectedly changed config: %#v", second)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(raw), beginMarker) != 1 || !strings.Contains(string(raw), original) {
		t.Fatalf("installed config duplicated or replaced user content:\n%s", raw)
	}
}

func TestManagedBlockPreservesCRLF(t *testing.T) {
	t.Parallel()
	original := "Host personal\r\n    User me\r\n"
	block := "Host remote\n    User test\n"
	first, err := replaceManaged(original, block)
	if err != nil || !strings.HasPrefix(first, original) || strings.Contains(strings.ReplaceAll(first, "\r\n", ""), "\n") {
		t.Fatalf("unexpected SSH config: %q, %v", first, err)
	}
	next, err := replaceManaged(first, block)
	if err != nil || next != first {
		t.Fatalf("repeat install changed SSH config: %q, %v", next, err)
	}
}

func TestInstallReplacesOnlyManagedBlock(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config")
	existing := "Host before\n" + managed("Host old\n") + "Host after\n"
	if err := os.WriteFile(path, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(path, "Host new\n"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	if strings.Contains(got, "Host old") || !strings.Contains(got, "Host before") ||
		!strings.Contains(got, "Host new") || !strings.Contains(got, "Host after") {
		t.Fatalf("managed replacement damaged config:\n%s", got)
	}
}
