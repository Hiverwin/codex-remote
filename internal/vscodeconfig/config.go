package vscodeconfig

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

const (
	beginMarker = "# >>> codex-remote vscode >>>"
	endMarker   = "# <<< codex-remote vscode <<<"
)

var aliasPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

type InstallResult struct {
	Path       string `json:"path"`
	BackupPath string `json:"backup_path,omitempty"`
	Changed    bool   `json:"changed"`
}

func Render(cfg config.Config, alias string) (string, error) {
	return render(cfg, alias, runtime.GOOS)
}

func render(cfg config.Config, alias, goos string) (string, error) {
	if err := sshcmd.Validate(cfg.Target); err != nil {
		return "", err
	}
	if !aliasPattern.MatchString(alias) {
		return "", fmt.Errorf("VS Code SSH alias must contain only letters, numbers, dot, underscore, or hyphen")
	}

	lines := []string{
		"Host " + alias,
		"    HostName " + cfg.Target.Host,
		"    Port " + strconv.Itoa(cfg.Target.Port),
		"    User " + cfg.Target.User,
		"    ServerAliveInterval 30",
		"    ServerAliveCountMax 3",
		"    ExitOnForwardFailure yes",
	}
	if sshcmd.SupportsControlMaster(goos) {
		lines = append(lines,
			"    ControlMaster auto",
			"    ControlPersist 10m",
			"    ControlPath ~/.ssh/codex-remote-vscode-%C",
		)
	}

	forward, err := remoteForward(cfg)
	if err != nil {
		return "", err
	}
	if forward != "" {
		lines = append(lines, "    RemoteForward "+forward)
	}
	return strings.Join(lines, "\n") + "\n", nil
}

func remoteForward(cfg config.Config) (string, error) {
	switch cfg.Plan.Mode {
	case route.DirectRemote:
		return "", nil
	case route.ReverseHTTP:
		target, err := loopbackTarget(cfg.Plan.LocalProxy)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("127.0.0.1:%d %s", cfg.HTTPPort(), target), nil
	case route.ReverseSOCKS:
		return fmt.Sprintf("127.0.0.1:%d", cfg.SOCKSPort()), nil
	case route.ReverseSOCKSProxy:
		target, err := loopbackTarget(cfg.Plan.LocalProxy)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("127.0.0.1:%d %s", cfg.SOCKSPort(), target), nil
	default:
		return "", fmt.Errorf("no usable network plan; run setup first")
	}
}

func loopbackTarget(value string) (string, error) {
	host, port, err := net.SplitHostPort(value)
	if err != nil {
		return "", fmt.Errorf("proxy address must be host:port: %w", err)
	}
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return "", fmt.Errorf("proxy address must use a loopback host")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("proxy port is invalid")
	}
	return net.JoinHostPort(host, port), nil
}

func Install(path, block string) (InstallResult, error) {
	result := InstallResult{Path: path}
	current, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return result, fmt.Errorf("read SSH config: %w", err)
	}
	updated, err := replaceManaged(string(current), block)
	if err != nil {
		return result, err
	}
	if updated == string(current) {
		return result, nil
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return result, fmt.Errorf("create SSH config directory: %w", err)
	}
	if len(current) > 0 {
		result.BackupPath = fmt.Sprintf("%s.codex-remote.bak.%d", path, time.Now().UnixNano())
		if err := os.WriteFile(result.BackupPath, current, 0o600); err != nil {
			return result, fmt.Errorf("back up SSH config: %w", err)
		}
	}
	if err := atomicWrite(path, []byte(updated)); err != nil {
		return result, err
	}
	result.Changed = true
	return result, nil
}

func replaceManaged(current, block string) (string, error) {
	start := strings.Index(current, beginMarker)
	end := strings.Index(current, endMarker)
	if (start >= 0) != (end >= 0) || (start >= 0 && end < start) {
		return "", fmt.Errorf("SSH config contains an incomplete codex-remote managed block")
	}
	managedBlock := managed(block)
	newline := "\n"
	if strings.Contains(current, "\r\n") {
		newline = "\r\n"
		managedBlock = strings.ReplaceAll(managedBlock, "\n", newline)
	}
	if start < 0 {
		separator := ""
		if current != "" && !strings.HasSuffix(current, "\n") {
			separator = newline
		}
		if current != "" {
			separator += newline
		}
		return current + separator + managedBlock, nil
	}
	after := end + len(endMarker)
	if strings.HasPrefix(current[after:], "\r\n") {
		after += 2
	} else if strings.HasPrefix(current[after:], "\n") {
		after++
	}
	return current[:start] + managedBlock + current[after:], nil
}

func managed(block string) string {
	return beginMarker + "\n" + strings.TrimRight(block, "\n") + "\n" + endMarker + "\n"
}

func atomicWrite(path string, content []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".codex-remote-ssh-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary SSH config: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("set SSH config permissions: %w", err)
	}
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		return fmt.Errorf("write SSH config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close SSH config: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replace SSH config: %w", err)
	}
	return nil
}
