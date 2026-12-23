package cli

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"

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
	upgrade := flags.Bool("upgrade", false, a.tr("更新到最新 Codex", "upgrade to the latest Codex"))
	sandboxOverride := flags.Bool("sandbox-override", false, a.tr("启用完全访问模式，使用 =false 撤销", "enable full access or use =false to revoke it"))
	if err := flags.Parse(args); err != nil {
		return a.fail(jsonMode, 2, "invalid_arguments", err.Error())
	}
	if flags.NArg() != 0 {
		return a.fail(jsonMode, 2, "invalid_arguments", a.unexpectedArgumentsMessage(flags.Args()))
	}

	cfg, err := config.Load(a.configPath())
	if err != nil {
		return a.fail(jsonMode, 1, "config_unavailable", err.Error())
	}
	// An omitted flag keeps the saved choice. An explicit false revokes it
	// even when the remote sandbox remains unavailable.
	overrideSet := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "sandbox-override" {
			overrideSet = true
			cfg.UseSandboxOverride = *sandboxOverride
		}
	})
	if err := a.checkSavedProxy(ctx, cfg); err != nil {
		return a.fail(jsonMode, 1, "local_proxy_unavailable", err.Error())
	}
	if err := a.prepareTunnel(ctx, &cfg, true); err != nil {
		a.closeMaster(cfg.Target)
		return a.tunnelError(jsonMode, err)
	}
	installer := a.Installer
	if installer == nil {
		installer = remotepkg.Installer{}
	}
	progress := a.output()
	if jsonMode {
		progress = a.errorOutput()
	} else {
		fmt.Fprintln(progress, a.tr("正在检查并修复远端安装…", "Checking and repairing the remote installation…"))
	}
	report, err := installer.Bootstrap(ctx, cfg, remotepkg.BootstrapOptions{Upgrade: *upgrade, Login: true}, progress)
	if err != nil {
		return a.fail(jsonMode, 1, "remote_repair_failed", err.Error())
	}
	if report.Sandbox == "blocked" && !cfg.UseSandboxOverride && !overrideSet {
		if jsonMode {
			return a.fail(true, 3, "sandbox_confirmation_required", a.tr("确认风险后使用 repair --sandbox-override", "Review the risk, then use repair --sandbox-override"))
		}
		if code := a.applySandboxConsent(ctx, bufio.NewReader(a.input()), "repair", installer, &cfg); code != 0 {
			return code
		}
	}
	if err := config.Save(a.configPath(), cfg); err != nil {
		return a.fail(jsonMode, 1, "config_save_failed", err.Error())
	}
	result := repairResult{Config: cfg, Remote: report}
	if jsonMode {
		a.writeJSON(envelope{OK: true, Command: "repair", Data: result})
	} else {
		fmt.Fprintf(a.output(), a.tr("✓ 修复完成：%s；%s；登录 %s\n", "✓ Repair complete: %s; %s; login %s\n"), report.CodexVersion, report.RipgrepVersion, report.Auth)
		if overrideSet && !cfg.UseSandboxOverride {
			fmt.Fprintln(a.output(), a.tr("已关闭兼容模式。后续启动时不再自动启用完全访问。", "Compatibility mode is off. Future launches will no longer enable full access automatically."))
			if report.Sandbox == "blocked" {
				fmt.Fprintln(a.output(), a.tr("远端仍限制沙箱，部分命令可能无法执行。", "The remote host still blocks the sandbox, so some commands may fail."))
			}
		}
		a.printTerminalGuide(cfg)
	}
	return 0
}
