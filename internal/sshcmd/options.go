package sshcmd

// ConnectionOptions lets sequential setup steps reuse OpenSSH's authenticated
// transport briefly. OpenSSH owns the socket and password prompting; this tool
// never receives the password.
func ConnectionOptions() []string {
	return []string{
		"-o", "ControlMaster=auto",
		"-o", "ControlPersist=120",
		"-o", "ControlPath=~/.ssh/codex-remote-%C",
		"-o", "ServerAliveInterval=30",
		"-o", "ServerAliveCountMax=3",
	}
}
