package cli

import (
	"bufio"
	"errors"
	"fmt"
	"strings"
)

func (a App) confirmSandboxOverride(reader *bufio.Reader, command string) error {
	out := a.output()
	if command == "setup" {
		fmt.Fprint(out, "[5/6] ")
	}
	fmt.Fprintln(out, a.tr(
		"远端沙箱检测未通过。兼容模式会关闭 Codex 沙箱，允许以当前 SSH 用户的权限执行命令和修改项目外的文件。",
		"The remote sandbox check failed. Compatibility mode disables the Codex sandbox, allowing commands and changes outside the project with your SSH user's permissions."))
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
