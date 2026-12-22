package cli

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Hiverwin/codex-remote/internal/config"
	remotepkg "github.com/Hiverwin/codex-remote/internal/remote"
)

func (a App) uninstall(ctx context.Context, args []string, jsonMode bool) int {
	flags := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	yes := flags.Bool("yes", false, a.tr("确认删除 Codex Remote 自有状态", "confirm removal of Codex Remote state"))
	if err := flags.Parse(args); err != nil {
		return a.fail(jsonMode, 2, "invalid_arguments", err.Error())
	}
	if flags.NArg() != 0 {
		return a.fail(jsonMode, 2, "invalid_arguments", a.unexpectedArgumentsMessage(flags.Args()))
	}
	if !*yes {
		if jsonMode {
			return a.fail(true, 3, "confirmation_required", a.tr("uninstall --json 需要同时使用 --yes", "uninstall --json must also use --yes"))
		}
		reader := bufio.NewReader(a.input())
		if a.prompt(reader, a.tr("输入 uninstall 确认删除本工具的远端适配器、日志和本地配置: ", "Type uninstall to remove this tool's remote adapter, logs, and local configuration: ")) != "uninstall" {
			return a.fail(false, 3, "confirmation_required", a.tr("已取消，没有删除任何内容", "Cancelled; nothing was removed"))
		}
	}

	cfg, err := config.Load(a.configPath())
	if err != nil {
		return a.fail(jsonMode, 1, "config_unavailable", err.Error())
	}
	installer := a.Installer
	if installer == nil {
		installer = remotepkg.Installer{}
	}
	progress := a.output()
	if jsonMode {
		progress = a.errorOutput()
	}
	if err := installer.Cleanup(ctx, cfg, progress); err != nil {
		return a.fail(jsonMode, 1, "remote_cleanup_failed", err.Error())
	}
	if err := os.Remove(a.configPath()); err != nil && !os.IsNotExist(err) {
		return a.fail(jsonMode, 1, "config_remove_failed", err.Error())
	}
	data := map[string]any{
		"removed":   []string{"remote helper", "remote helper state/logs", "local config"},
		"preserved": []string{"Codex CLI", "ripgrep", "Codex login credentials", "remote project files"},
	}
	if jsonMode {
		a.writeJSON(envelope{OK: true, Command: "uninstall", Data: data})
	} else {
		fmt.Fprintln(a.output(), a.tr("✓ Codex Remote 已卸载；Codex 和登录凭据均保留。", "✓ Codex Remote was uninstalled; Codex and its login credentials were preserved."))
	}
	return 0
}
