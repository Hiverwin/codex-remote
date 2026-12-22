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
	return a.runRemoteCodex(ctx, args, jsonMode, "open", launch.BuildSSHArgs)
}

func (a App) appServer(ctx context.Context, args []string, jsonMode bool) int {
	return a.runRemoteCodex(ctx, args, jsonMode, "app-server", launch.BuildAppServerSSHArgs)
}

func (a App) runRemoteCodex(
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
	if *dryRun {
		if jsonMode {
			a.writeJSON(envelope{OK: true, Command: commandName, Data: map[string]any{
				"executable": "ssh", "args": sshArgs, "executed": false,
			}})
		} else {
			fmt.Fprintln(a.output(), displayCommand("ssh", sshArgs))
		}
		return 0
	}

	if err := a.checkSavedProxy(ctx, cfg); err != nil {
		return a.fail(jsonMode, 1, "local_proxy_unavailable", err.Error())
	}
	if cfg.Plan.Mode != route.DirectRemote {
		defer a.closeMaster(cfg.Target)
		if err := a.prepareTunnel(ctx, &cfg, false); err != nil {
			return a.tunnelError(jsonMode, err)
		}
	}
	cmd := exec.CommandContext(ctx, "ssh", sshArgs...)
	cmd.Stdin = a.input()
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
