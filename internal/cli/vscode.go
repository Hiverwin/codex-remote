package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/vscodeconfig"
)

func (a App) vscode(args []string, jsonMode bool) int {
	flags := flag.NewFlagSet("vscode", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	alias := flags.String("alias", "codex-remote", a.tr("VS Code Remote-SSH 主机名称", "VS Code Remote-SSH host alias"))
	dryRun := flags.Bool("dry-run", false, a.tr("只显示 SSH 配置", "only display the SSH configuration"))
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
	block, err := vscodeconfig.Render(cfg, *alias)
	if err != nil {
		return a.fail(jsonMode, 2, "vscode_config_invalid", err.Error())
	}
	if *dryRun {
		if jsonMode {
			a.writeJSON(envelope{OK: true, Command: "vscode", Data: map[string]any{
				"alias": *alias, "ssh_config": block, "executed": false,
			}})
		} else {
			fmt.Fprint(a.output(), block)
		}
		return 0
	}

	result, err := vscodeconfig.Install(a.sshConfigPath(), block)
	if err != nil {
		return a.fail(jsonMode, 1, "vscode_config_write_failed", err.Error())
	}
	if jsonMode {
		a.writeJSON(envelope{OK: true, Command: "vscode", Data: map[string]any{
			"alias": *alias, "remote_dir": cfg.RemoteDir, "ssh_config": result,
		}})
		return 0
	}

	if result.Changed {
		fmt.Fprintf(a.output(), a.tr("✓ 已更新 SSH 配置: %s\n", "✓ Updated SSH config: %s\n"), result.Path)
		if result.BackupPath != "" {
			fmt.Fprintf(a.output(), a.tr("✓ 修改前备份: %s\n", "✓ Backup before modification: %s\n"), result.BackupPath)
		}
	} else {
		fmt.Fprintln(a.output(), a.tr("✓ SSH 配置已经是最新状态", "✓ SSH config is already up to date"))
	}
	if cfg.Plan.Mode != route.DirectRemote {
		fmt.Fprintln(a.output(), a.tr(
			"连接前请先关闭占用同一端口的 codex-remote open 或 codex-remote tunnel。",
			"Before connecting, close any codex-remote open or codex-remote tunnel using the same port."))
	}
	fmt.Fprintf(a.output(), a.tr(
		"1. 在 VS Code 安装 Remote-SSH 扩展。\n2. 运行 Remote-SSH: Connect to Host... 并选择 %s。\n3. 打开远端目录 %s。\n4. 在新开的远端终端运行 codex 或 codex resume。\n",
		"1. Install the Remote-SSH extension in VS Code.\n2. Run Remote-SSH: Connect to Host... and choose %s.\n3. Open the remote directory %s.\n4. In a new remote terminal, run codex or codex resume.\n"),
		*alias, displayRemoteDir(cfg.RemoteDir))
	return 0
}

func (a App) sshConfigPath() string {
	if a.SSHConfigPath != "" {
		return a.SSHConfigPath
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".", ".ssh", "config")
	}
	return filepath.Join(home, ".ssh", "config")
}

func displayRemoteDir(dir string) string {
	if dir == "" {
		return "~"
	}
	return dir
}
