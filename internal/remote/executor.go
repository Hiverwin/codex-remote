package remote

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/launch"
	"github.com/Hiverwin/codex-remote/internal/remotepath"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

type Report struct {
	CodexVersion   string `json:"codex_version"`
	RipgrepVersion string `json:"ripgrep_version"`
	Auth           string `json:"auth"`
	Sandbox        string `json:"sandbox"`
}

type ScriptRunner interface {
	Run(ctx context.Context, name string, args []string, script string, progress io.Writer) (string, error)
}

type MasterCloser interface {
	Close(context.Context, sshcmd.Target) error
}

type ExecMasterCloser struct{}

func masterExitArgs(target sshcmd.Target, goos string) []string {
	if !sshcmd.SupportsControlMaster(goos) {
		return nil
	}
	return append(sshcmd.ConnectionOptionsFor(goos),
		"-O", "exit", "-p", strconv.Itoa(target.Port), target.User+"@"+target.Host,
	)
}

func (ExecMasterCloser) Close(ctx context.Context, target sshcmd.Target) error {
	args := masterExitArgs(target, runtime.GOOS)
	if len(args) == 0 {
		return nil
	}
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	return cmd.Run()
}

type ExecScriptRunner struct{}

// os/exec copies stdout and stderr concurrently into the same progress stream.
type progressWriter struct {
	mu  sync.Mutex
	dst io.Writer
}

func (w *progressWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.dst.Write(p)
}

type scriptOutput struct {
	raw           bytes.Buffer
	progress      io.Writer
	offset        int
	inside, plain bool
}

func (w *scriptOutput) Write(p []byte) (int, error) {
	n, _ := w.raw.Write(p)
	return n, w.flush(false)
}

func (w *scriptOutput) flush(final bool) error {
	for w.offset < w.raw.Len() {
		part := w.raw.Bytes()[w.offset:]
		newline := bytes.IndexByte(part, '\n')
		if newline >= 0 {
			part = part[:newline+1]
		}
		if !w.plain {
			line := strings.TrimSpace(string(part))
			// Only hold possible protocol lines. Device login prompts may
			// wait for user action without ever printing a newline.
			if newline < 0 && !final && (w.inside || strings.HasPrefix("CODEX_REMOTE_", line) || strings.HasPrefix(line, "CODEX_REMOTE_")) {
				return nil
			}
			switch line {
			case "CODEX_REMOTE_RESULT_BEGIN":
				w.inside = true
			case "CODEX_REMOTE_RESULT_END":
				w.inside = false
			default:
				w.plain = !w.inside && !strings.HasPrefix(line, "CODEX_REMOTE_CODEX=") &&
					!strings.HasPrefix(line, "CODEX_REMOTE_RG=") && !strings.HasPrefix(line, "CODEX_REMOTE_AUTH=") &&
					!strings.HasPrefix(line, "CODEX_REMOTE_SANDBOX=")
			}
		}
		w.offset += len(part)
		if w.plain {
			if _, err := w.progress.Write(part); err != nil {
				return err
			}
		}
		if newline >= 0 {
			w.plain = false
		}
	}
	return nil
}

func (ExecScriptRunner) Run(ctx context.Context, name string, args []string, script string, progress io.Writer) (string, error) {
	if progress == nil {
		progress = io.Discard
	}
	terminal := &progressWriter{dst: progress}
	stdout := &scriptOutput{progress: terminal}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = strings.NewReader(script)
	cmd.Stdout, cmd.Stderr = stdout, terminal
	err := cmd.Run()
	if flushErr := stdout.flush(true); err == nil {
		err = flushErr
	}
	return stdout.raw.String(), err
}

type Installer struct {
	Runner ScriptRunner
	Closer MasterCloser
}

func (i Installer) Bootstrap(ctx context.Context, cfg config.Config, options BootstrapOptions, progress io.Writer) (Report, error) {
	script, err := BootstrapScript(cfg, options)
	if err != nil {
		return Report{}, err
	}
	args, err := launch.BuildSSHCommandArgs(cfg, "sh -s", false)
	if err != nil {
		return Report{}, err
	}
	runner := i.Runner
	if runner == nil {
		runner = ExecScriptRunner{}
	}
	if closer := i.masterCloser(); closer != nil {
		defer func() { _ = closer.Close(context.WithoutCancel(ctx), cfg.Target) }()
	}
	output, err := runner.Run(ctx, "ssh", args, script, progress)
	if err != nil {
		return Report{}, fmt.Errorf("远端安装失败: %w", err)
	}
	report, err := ParseReport(output)
	if err != nil {
		return Report{}, fmt.Errorf("远端安装完成但结果无法确认: %w", err)
	}
	return report, nil
}

func (i Installer) Cleanup(ctx context.Context, cfg config.Config, progress io.Writer) error {
	if err := i.runMaintenance(ctx, cfg, cleanupScript, progress); err != nil {
		return fmt.Errorf("远端清理失败: %w", err)
	}
	return nil
}

// ConfigureTerminal only runs when the user approved compatibility mode after
// bootstrap reported a blocked sandbox. No proxy or Codex login is needed.
func (i Installer) ConfigureTerminal(ctx context.Context, cfg config.Config, progress io.Writer) error {
	project, err := remotepath.ShellExpression(cfg.RemoteDir)
	if err != nil {
		return err
	}
	script := "set -eu\nDATA=\"$HOME/.local/share/codex-remote\"\n" + terminalInstall(cfg, project)
	return i.runMaintenance(ctx, cfg, script, progress)
}

func (i Installer) runMaintenance(ctx context.Context, cfg config.Config, script string, progress io.Writer) error {
	if err := sshcmd.Validate(cfg.Target); err != nil {
		return err
	}
	args := append(sshcmd.ConnectionOptions(),
		"-T", "-o", "ClearAllForwardings=yes", "-p", strconv.Itoa(cfg.Target.Port),
		cfg.Target.User+"@"+cfg.Target.Host, "sh -s",
	)
	runner := i.Runner
	if runner == nil {
		runner = ExecScriptRunner{}
	}
	if closer := i.masterCloser(); closer != nil {
		defer func() { _ = closer.Close(context.WithoutCancel(ctx), cfg.Target) }()
	}
	_, err := runner.Run(ctx, "ssh", args, script, progress)
	return err
}

func (i Installer) masterCloser() MasterCloser {
	if i.Closer != nil {
		return i.Closer
	}
	if i.Runner == nil {
		return ExecMasterCloser{}
	}
	return nil
}

func ParseReport(output string) (Report, error) {
	inside := false
	values := map[string]string{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		switch line {
		case "CODEX_REMOTE_RESULT_BEGIN":
			inside = true
			continue
		case "CODEX_REMOTE_RESULT_END":
			inside = false
			if values["CODEX_REMOTE_CODEX"] == "" || values["CODEX_REMOTE_AUTH"] == "" {
				return Report{}, fmt.Errorf("结果字段不完整")
			}
			return Report{
				CodexVersion: values["CODEX_REMOTE_CODEX"], RipgrepVersion: values["CODEX_REMOTE_RG"],
				Auth: values["CODEX_REMOTE_AUTH"], Sandbox: values["CODEX_REMOTE_SANDBOX"],
			}, nil
		}
		if inside {
			key, value, ok := strings.Cut(line, "=")
			if ok {
				values[key] = value
			}
		}
	}
	return Report{}, fmt.Errorf("未找到结果标记")
}
