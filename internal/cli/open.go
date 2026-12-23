package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/launch"
	"github.com/Hiverwin/codex-remote/internal/route"
)

func (a App) open(ctx context.Context, args []string, jsonMode bool) int {
	return a.runSSH(ctx, args, jsonMode, "open", launch.BuildSSHArgs)
}

func (a App) tunnel(ctx context.Context, args []string, jsonMode bool) int {
	return a.runSSH(ctx, args, jsonMode, "tunnel", launch.BuildTunnelSSHArgs)
}

func (a App) appServer(ctx context.Context, args []string, jsonMode bool) int {
	return a.runSSH(ctx, args, jsonMode, "app-server", launch.BuildAppServerSSHArgs)
}

func (a App) runSSH(
	ctx context.Context,
	args []string,
	jsonMode bool,
	commandName string,
	buildArgs func(config.Config) ([]string, error),
) int {
	flags := flag.NewFlagSet(commandName, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dryRun := flags.Bool("dry-run", false, a.tr("只显示 SSH 命令", "only display the SSH command"))
	if err := flags.Parse(args); err != nil {
		return a.fail(jsonMode, 2, "invalid_arguments", err.Error())
	}
	if flags.NArg() != 0 {
		return a.fail(jsonMode, 2, "invalid_arguments", a.unexpectedArgumentsMessage(flags.Args()))
	}
	if jsonMode && !*dryRun {
		return a.fail(true, 2, "interactive_json_unsupported", commandName+a.tr(" --json 需要同时使用 --dry-run", " --json must also use --dry-run"))
	}

	cfg, err := config.Load(a.configPath())
	if err != nil {
		return a.fail(jsonMode, 1, "config_unavailable", err.Error())
	}
	sshArgs, err := buildArgs(cfg)
	if err != nil {
		return a.fail(jsonMode, 1, "launch_plan_invalid", err.Error())
	}
	tunnelOnly := commandName == "tunnel"
	if tunnelOnly && len(sshArgs) == 0 {
		message := a.tr("远端可以直连，无需 SSH 隧道。", "No SSH tunnel is needed for direct remote access.")
		if jsonMode {
			a.writeJSON(envelope{OK: true, Command: commandName, Data: map[string]any{
				"required": false, "executed": false, "message": message,
			}})
		} else {
			fmt.Fprintln(a.output(), message)
		}
		return 0
	}
	if *dryRun {
		if jsonMode {
			plan := map[string]any{"executable": "ssh", "args": sshArgs, "executed": false}
			if tunnelOnly {
				plan["required"] = true
			}
			a.writeJSON(envelope{OK: true, Command: commandName, Data: plan})
		} else {
			fmt.Fprintln(a.output(), displayCommand("ssh", sshArgs))
		}
		return 0
	}

	if err := a.checkSavedProxy(ctx, cfg); err != nil {
		return a.fail(jsonMode, 1, "local_proxy_unavailable", err.Error())
	}
	if cfg.Plan.Mode != route.DirectRemote {
		err := a.prepareTunnel(ctx, &cfg, false)
		if tunnelOnly {
			// The standalone forward does not use the preflight connection.
			a.closeMaster(cfg.Target)
		} else {
			defer a.closeMaster(cfg.Target)
		}
		if err != nil {
			return a.tunnelError(jsonMode, err)
		}
	}
	cmd := exec.CommandContext(ctx, "ssh", sshArgs...)
	if tunnelOnly {
		fmt.Fprintln(a.output(), a.tr(
			"正在建立 SSH 隧道，可能需要再次输入 SSH 密码。完成认证后，请保持此窗口开启。\n可在已有的远端终端运行 codex 或 codex resume。按 Ctrl+C 关闭隧道。",
			"Starting the SSH tunnel. SSH may ask for your password again. After authentication, keep this window open.\nRun codex or codex resume in your remote terminal. Press Ctrl+C here to stop the tunnel."))
	} else {
		cmd.Stdin = a.input()
	}
	cmd.Stdout = a.output()
	cmd.Stderr = a.errorOutput()
	if err := cmd.Run(); err != nil {
		return a.fail(false, 1, "ssh_failed", err.Error())
	}
	return 0
}

func displayCommand(name string, args []string) string {
	parts := []string{name}
	for _, arg := range args {
		parts = append(parts, quoteForDisplay(arg))
	}
	return strings.Join(parts, " ")
}

func quoteForDisplay(value string) string {
	if value != "" && !strings.ContainsAny(value, " \t\n'\"\\$&;|<>()") {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}
