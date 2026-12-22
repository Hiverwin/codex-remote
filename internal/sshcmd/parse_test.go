package sshcmd

import (
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestParseLoginCommand(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   string
		want    Target
		wantErr bool
	}{
		{
			name:  "AutoDL command",
			input: "ssh -p 14171 root@gpu.example.com",
			want: Target{
				User: "root",
				Host: "gpu.example.com",
				Port: 14171,
			},
		},
		{
			name:  "default port and extra whitespace",
			input: "  ssh   alice@example.com  ",
			want:  Target{User: "alice", Host: "example.com", Port: 22},
		},
		{
			name:    "missing user",
			input:   "ssh example.com",
			wantErr: true,
		},
		{
			name:    "shell syntax rejected",
			input:   "ssh root@example.com; rm -rf /tmp/demo",
			wantErr: true,
		},
		{
			name:    "option-like user rejected",
			input:   "ssh -o@example.com",
			wantErr: true,
		},
		{
			name:    "option-like host rejected",
			input:   "ssh root@-oProxyCommand",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := Parse(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatal("Parse() error = nil, want an error")
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("Parse() = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestControlSocketIsScopedToInvocation(t *testing.T) {
	path := ControlPathOption()
	if !strings.Contains(path, fmt.Sprintf("%%C-%d", os.Getpid())) || !slices.Contains(ConnectionOptionsFor("linux"), path) {
		t.Errorf("unexpected SSH control socket %q", path)
	}
}

func TestConnectionOptionsByPlatform(t *testing.T) {
	t.Parallel()
	for _, goos := range []string{"linux", "darwin", "windows"} {
		args := ConnectionOptionsFor(goos)
		for _, keepalive := range []string{"ServerAliveInterval=30", "ServerAliveCountMax=3"} {
			if !slices.Contains(args, keepalive) {
				t.Errorf("%s: missing %q in %q", goos, keepalive, args)
			}
		}
		for _, control := range []string{"ControlMaster=", "ControlPersist=", "ControlPath="} {
			if strings.Contains(strings.Join(args, " "), control) != (goos != "windows") {
				t.Errorf("%s: unexpected control options %q", goos, args)
			}
		}
	}
	if !slices.Equal(ConnectionOptions(), ConnectionOptionsFor(runtime.GOOS)) {
		t.Fatal("default options do not match the local platform")
	}
}
