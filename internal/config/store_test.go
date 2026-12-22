package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

func TestSaveAndLoad(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "nested", "config.json")
	want := Config{
		Version:        1,
		Target:         sshcmd.Target{User: "root", Host: "example.com", Port: 14171},
		RemoteDir:      "/root/autodl-tmp",
		Plan:           route.Plan{Mode: route.ReverseHTTP, LocalProxy: "127.0.0.1:7890"},
		RemoteHTTPPort: 17891,
	}

	if err := Save(path, want); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if got := info.Mode().Perm(); runtime.GOOS != "windows" && got != 0o600 {
		t.Fatalf("config permissions = %o, want 600", got)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got != want {
		t.Fatalf("Load() = %#v, want %#v", got, want)
	}
}

func TestSaveRejectsSecretFields(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.json")
	if err := Save(path, Config{Version: 1}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	for _, field := range []string{"password", "token", "api_key", "auth.json"} {
		if strings.Contains(strings.ToLower(string(raw)), field) {
			t.Fatalf("serialized config unexpectedly contains secret-like field %q", field)
		}
	}
}
