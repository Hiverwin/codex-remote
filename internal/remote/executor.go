package remote

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/launch"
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

func (ExecMasterCloser) Close(ctx context.Context, target sshcmd.Target) error {
	args := append(sshcmd.ConnectionOptions(),
		"-O", "exit", "-p", strconv.Itoa(target.Port), target.User+"@"+target.Host,
	)
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	return cmd.Run()
}

type ExecScriptRunner struct{}

func (ExecScriptRunner) Run(ctx context.Context, name string, args []string, script string, progress io.Writer) (string, error) {
	if progress == nil {
		progress = io.Discard
	}
	var stdout bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = strings.NewReader(script)
	cmd.Stdout = io.MultiWriter(progress, &stdout)
	cmd.Stderr = progress
	if err := cmd.Run(); err != nil {
		return stdout.String(), err
	}
	return stdout.String(), nil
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
	if err := sshcmd.Validate(cfg.Target); err != nil {
		return err
	}
	args := append(sshcmd.ConnectionOptions(),
		"-T", "-p", strconv.Itoa(cfg.Target.Port),
		cfg.Target.User+"@"+cfg.Target.Host, "sh -s",
	)
	runner := i.Runner
	if runner == nil {
		runner = ExecScriptRunner{}
	}
	if closer := i.masterCloser(); closer != nil {
		defer func() { _ = closer.Close(context.WithoutCancel(ctx), cfg.Target) }()
	}
	if _, err := runner.Run(ctx, "ssh", args, cleanupScript, progress); err != nil {
		return fmt.Errorf("远端清理失败: %w", err)
	}
	return nil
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
