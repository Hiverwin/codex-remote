package sshcmd

import (
	"os"
	"runtime"
	"strconv"
)

// SupportsControlMaster checks the local SSH client platform.
// Native Windows OpenSSH cannot use Unix control sockets.
func SupportsControlMaster(goos string) bool { return goos != "windows" }

// Each CLI invocation owns its control socket. A second invocation must never
// cancel the first one's forwards when its checks or setup finish.
func ControlPathOption() string {
	return "ControlPath=~/.ssh/codex-remote-%C-" + strconv.Itoa(os.Getpid())
}

// ConnectionOptions enables brief transport reuse on supported platforms.
// OpenSSH handles the control socket and password prompts.
func ConnectionOptions() []string {
	return ConnectionOptionsFor(runtime.GOOS)
}

// ConnectionOptionsFor builds SSH options for the given client platform.
func ConnectionOptionsFor(goos string) []string {
	var args []string
	if SupportsControlMaster(goos) {
		args = []string{
			"-o", "ControlMaster=auto",
			"-o", "ControlPersist=120",
			"-o", ControlPathOption(),
		}
	}
	return append(args,
		"-o", "ServerAliveInterval=30",
		"-o", "ServerAliveCountMax=3",
	)
}
