package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Hiverwin/codex-remote/internal/config"
)

// Bootstrap has already configured the terminal with the original permissions.
// Only a new interactive grant needs to update it before saving locally.
func (a App) applySandboxConsent(ctx context.Context, reader *bufio.Reader, command string, installer RemoteInstaller, cfg *config.Config) int {
	if err := a.confirmSandboxOverride(reader, command); err != nil {
		return a.fail(false, 3, "sandbox_confirmation_required", err.Error())
	}
	cfg.UseSandboxOverride = true
	if err := installer.ConfigureTerminal(ctx, *cfg, a.output()); err != nil {
		return a.fail(false, 1, "remote_terminal_failed", fmt.Sprintf(a.tr(
			"无法同步远端终端权限（%v）。本地配置未更改。请重新运行 codex-remote %s。",
			"Could not update remote terminal permissions (%v). Local configuration is unchanged. Run codex-remote %s again."), err, command))
	}
	return 0
}

func (a App) confirmSandboxOverride(reader *bufio.Reader, command string) error {
	out := a.output()
	if command == "setup" {
		fmt.Fprint(out, "[5/6] ")
	}
	fmt.Fprintln(out, a.tr(
		"远端沙箱检测未通过。兼容模式会关闭 Codex 沙箱，允许以当前 SSH 用户的权限执行命令和修改项目外的文件。",
		"The remote sandbox check failed. Compatibility mode disables the Codex sandbox, allowing commands and changes outside the project with your SSH user's permissions."))
	fmt.Fprintln(out, a.tr(
		"确认后，在远端项目目录内直接运行 codex 或 codex resume 也会沿用这些权限。",
		"Once enabled, codex and codex resume in the remote project directory will also use these permissions."))
	for {
		fmt.Fprint(out, a.tr("启用 danger-full-access 兼容模式？[y/n] ", "Enable danger-full-access compatibility mode? [y/n] "))
		answer, err := reader.ReadString('\n')
		if err != nil {
			fmt.Fprintln(out)
			return fmt.Errorf(a.tr(
				"未能读取完整回答（%v），本地配置未更改。请在交互终端重试。若已确认风险，也可运行 codex-remote %s --sandbox-override",
				"Could not read a complete answer (%v). Local configuration is unchanged. Retry in an interactive terminal or, if you accept the risk, run codex-remote %s --sandbox-override"), err, command)
		}
		switch strings.ToLower(strings.TrimSpace(answer)) {
		case "y", "yes":
			return nil
		case "n", "no":
			return errors.New(a.tr("已取消启用兼容模式，本地配置未更改", "Compatibility mode cancelled. Local configuration is unchanged."))
		default:
			fmt.Fprintln(out, a.tr("请输入 y 或 n 并按回车。", "Type y or n and press Enter."))
		}
	}
}
