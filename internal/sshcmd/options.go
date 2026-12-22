package sshcmd

import (
	"os"
	"strconv"
)

// Each CLI invocation owns its control socket. A second invocation must never
// cancel the first one's forwards when its checks or setup finish.
func ControlPathOption() string {
	return "ControlPath=~/.ssh/codex-remote-%C-" + strconv.Itoa(os.Getpid())
}

// ConnectionOptions lets sequential setup steps reuse OpenSSH's authenticated
// transport briefly. OpenSSH owns the socket and password prompting; this tool
// never receives the password.
func ConnectionOptions() []string {
	return []string{
		"-o", "ControlMaster=auto",
		"-o", "ControlPersist=120",
		"-o", ControlPathOption(),
		"-o", "ServerAliveInterval=30",
		"-o", "ServerAliveCountMax=3",
	}
}
