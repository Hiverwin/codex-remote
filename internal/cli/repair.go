package cli

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/Hiverwin/codex-remote/internal/config"
	remotepkg "github.com/Hiverwin/codex-remote/internal/remote"
)

type repairResult struct {
	Config config.Config    `json:"config"`
	Remote remotepkg.Report `json:"remote"`
}

func (a App) repair(ctx context.Context, args []string, jsonMode bool) int {
	flags := flag.NewFlagSet("repair", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	upgrade := flags.Bool("upgrade", false, "更新到最新 Codex")
	sandboxOverride := flags.Bool("sandbox-override", false, "明确启用 Codex 完全访问模式")
	if err := flags.Parse(args); err != nil {
		return a.fail(jsonMode, 2, "invalid_arguments", err.Error())
	}
	if flags.NArg() != 0 {
		return a.fail(jsonMode, 2, "invalid_arguments", unexpectedArgumentsMessage(flags.Args()))
	}

	cfg, err := config.Load(a.configPath())
	if err != nil {
		return a.fail(jsonMode, 1, "config_unavailable", err.Error())
	}
	if *sandboxOverride {
		cfg.UseSandboxOverride = true
	}
	installer := a.Installer
	if installer == nil {
		installer = remotepkg.Installer{}
	}
	progress := a.output()
	if jsonMode {
		progress = a.errorOutput()
	} else {
		fmt.Fprintln(progress, "正在检查并修复远端安装…")
	}
	report, err := installer.Bootstrap(ctx, cfg, remotepkg.BootstrapOptions{Upgrade: *upgrade, Login: true}, progress)
	if err != nil {
		return a.fail(jsonMode, 1, "remote_repair_failed", err.Error())
	}
	if report.Sandbox == "blocked" && !cfg.UseSandboxOverride {
		if jsonMode {
			return a.fail(true, 3, "sandbox_confirmation_required", "确认风险后使用 repair --sandbox-override")
		}
		reader := bufio.NewReader(a.input())
		answer := strings.ToLower(a.prompt(reader, "远端禁止 Codex 沙箱，启用 danger-full-access 兼容模式？[y/N]: "))
		if answer != "y" && answer != "yes" {
			return a.fail(false, 3, "sandbox_confirmation_required", "没有修改现有沙箱设置")
		}
		cfg.UseSandboxOverride = true
	}
	if err := config.Save(a.configPath(), cfg); err != nil {
		return a.fail(jsonMode, 1, "config_save_failed", err.Error())
	}
	result := repairResult{Config: cfg, Remote: report}
	if jsonMode {
		a.writeJSON(envelope{OK: true, Command: "repair", Data: result})
	} else {
		fmt.Fprintf(a.output(), "✓ 修复完成：%s；%s；登录 %s\n", report.CodexVersion, report.RipgrepVersion, report.Auth)
	}
	return 0
}
