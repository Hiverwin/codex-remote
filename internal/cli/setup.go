package cli

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Hiverwin/codex-remote/internal/config"

	remotepkg "github.com/Hiverwin/codex-remote/internal/remote"
	"github.com/Hiverwin/codex-remote/internal/remotepath"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

type setupResult struct {
	Saved      bool             `json:"saved"`
	ConfigPath string           `json:"config_path"`
	Config     config.Config    `json:"config"`
	Checks     doctorReport     `json:"checks"`
	Remote     remotepkg.Report `json:"remote,omitempty"`
}

func (a App) setup(ctx context.Context, args []string, jsonMode bool) int {
	flags := flag.NewFlagSet("setup", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	sshCommand := flags.String("ssh-command", "", a.tr("AutoDL SSH 登录指令", "AutoDL SSH command"))
	remoteDir := flags.String("remote-dir", "", a.tr("远程项目目录", "remote project directory"))
	proxyURL := flags.String("proxy", "", a.tr("本机 HTTP/SOCKS5 代理 URL 或端口", "local HTTP/SOCKS5 proxy URL or port"))
	dryRun := flags.Bool("dry-run", false, a.tr("仅预览，不保存", "preview without saving"))
	sandboxOverride := flags.Bool("sandbox-override", false, a.tr("明确启用 Codex 完全访问模式", "explicitly enable Codex full-access mode"))
	if err := flags.Parse(args); err != nil {
		return a.fail(jsonMode, 2, "invalid_arguments", err.Error())
	}
	if flags.NArg() != 0 {
		return a.fail(jsonMode, 2, "invalid_arguments", a.unexpectedArgumentsMessage(flags.Args()))
	}

	reader := bufio.NewReader(a.input())
	if jsonMode && (*sshCommand == "" || *remoteDir == "") {
		return a.fail(true, 2, "missing_arguments", a.tr("JSON 模式需要 --ssh-command 和 --remote-dir", "JSON mode requires --ssh-command and --remote-dir"))
	}
	if *sshCommand == "" {
		*sshCommand = a.prompt(reader, a.tr("[1/6] 粘贴 AutoDL SSH 登录指令: ", "[1/6] Paste the AutoDL SSH command: "))
	}
	target, err := sshcmd.Parse(*sshCommand)
	if err != nil {
		return a.fail(jsonMode, 2, "invalid_ssh_command", err.Error())
	}
	if *remoteDir == "" {
		*remoteDir = a.prompt(reader, a.tr("[2/6] 远程项目目录 [~/autodl-tmp]: ", "[2/6] Remote project directory [~/autodl-tmp]: "))
		if *remoteDir == "" {
			*remoteDir = "~/autodl-tmp"
		}
	}
	if _, err := remotepath.ShellExpression(*remoteDir); err != nil {
		return a.fail(jsonMode, 2, "invalid_remote_dir", err.Error())
	}
	manual := manualCandidates(*proxyURL)
	if *proxyURL != "" && len(manual) == 0 {
		return a.fail(jsonMode, 2, "invalid_proxy", a.invalidProxyMessage())
	}
	if !jsonMode {
		fmt.Fprintln(a.output(), a.tr("[3/6] 正在检查真实 Responses 接口…", "[3/6] Checking the real Responses endpoint…"))
	}
	p := a.prober()
	if a.Prober == nil {
		defer a.closeMaster(target)
	}
	report := doctorReport{Target: &target, Remote: p.Remote(ctx, target)}
	if saved, err := config.Load(a.configPath()); err == nil && saved.Target == target {
		report.saved = &saved
	}
	if report.Remote.Error == "exit status 255" {
		return a.sshFailure(jsonMode)
	}
	if route.AcceptsResponsesStatus(report.Remote.Status) {
		report.LocalDirect.Error = a.tr("远端直连可用，已跳过", "Remote direct access works; skipped")
		report.Plan = route.Decide(route.Input{RemoteStatus: report.Remote.Status})
	} else {
		a.checkLocal(ctx, p, &report, manual)
	}
	if report.Plan.Mode == route.Unavailable {
		if jsonMode {
			a.writeJSON(envelope{OK: false, Command: "setup", Data: report, Error: &errorBody{Code: "network_unavailable", Message: a.tr("没有找到可用网络方案", "No working network plan was found")}})
			return 1
		}
		a.printProbe(a.tr("远端直连", "Remote direct"), report.Remote)
		a.printProbe(a.tr("本机直连", "Local direct"), report.LocalDirect)
		if len(manual) > 0 {
			for _, attempt := range report.ProxyAttempts {
				a.printProbe(attempt.URL, attempt.Result)
			}
			return a.fail(false, 1, "network_unavailable", a.tr("本机代理不可用。请检查端口或去掉 --proxy 重新检测。", "Local proxy unavailable. Check the port or retry without --proxy."))
		}
		if err := a.chooseProxy(ctx, reader, p, &report); err != nil {
			return a.fail(false, 1, "network_unavailable", err.Error())
		}
	}
	cfg := config.Config{
		Version: 1, Target: target, RemoteDir: *remoteDir, Plan: report.Plan,
		RemoteHTTPPort: config.DefaultHTTPPort, RemoteSOCKSPort: config.DefaultSOCKSPort,
		UseSandboxOverride: *sandboxOverride,
	}
	if !*dryRun {
		if err := a.prepareTunnel(ctx, &cfg, true); err != nil {
			return a.tunnelError(jsonMode, err)
		}
	}
	if !jsonMode {
		if *dryRun {
			fmt.Fprintln(a.output(), a.tr("✓ 推荐方案", "✓ Recommended plan"), report.Plan.Mode)
			a.printNetwork(cfg)
		} else {
			a.printConnectionSummary(cfg)
		}
	}
	var remoteReport remotepkg.Report
	if !*dryRun {
		if !jsonMode {
			fmt.Fprintln(a.output(), a.tr("[4/6] 正在安装并检查远端 Codex、ripgrep 和网络适配器…", "[4/6] Installing and checking remote Codex, ripgrep, and the network adapter…"))
		}
		installer := a.Installer
		if installer == nil {
			installer = remotepkg.Installer{}
		}
		progress := a.output()
		if jsonMode {
			progress = a.errorOutput()
		}
		remoteReport, err = installer.Bootstrap(ctx, cfg, remotepkg.BootstrapOptions{Login: true}, progress)
		if err != nil {
			return a.fail(jsonMode, 1, "remote_bootstrap_failed", err.Error())
		}
		if remoteReport.Sandbox == "blocked" && !cfg.UseSandboxOverride {
			if jsonMode {
				return a.fail(true, 3, "sandbox_confirmation_required", a.tr("远端禁止 user namespace；确认风险后使用 --sandbox-override 重新运行", "The remote host blocks user namespaces; review the risk and rerun with --sandbox-override"))
			}
			if code := a.applySandboxConsent(ctx, reader, "setup", installer, &cfg); code != 0 {
				return code
			}
		}
		if err := config.Save(a.configPath(), cfg); err != nil {
			return a.fail(jsonMode, 1, "config_save_failed", err.Error())
		}
	}
	result := setupResult{Saved: !*dryRun, ConfigPath: a.configPath(), Config: cfg, Checks: report, Remote: remoteReport}
	if jsonMode {
		a.writeJSON(envelope{OK: true, Command: "setup", Data: result})
	} else {
		if *dryRun {
			fmt.Fprintln(a.output(), a.tr("[4/6] 预览完成，没有安装或写入文件。", "[4/6] Preview complete; no files were installed or written."))
		} else {
			fmt.Fprintf(a.output(), a.tr("[5/6] ✓ %s 已登录，远端环境检查通过。\n", "[5/6] ✓ %s is signed in. Remote environment checks passed.\n"), remoteReport.CodexVersion)
			fmt.Fprintln(a.output(), a.tr("[6/6] ✓ 配置已保存。", "[6/6] ✓ Configuration saved."))
			a.printTerminalGuide(cfg)
		}
	}
	return 0
}

func (a App) printTerminalGuide(cfg config.Config) {
	out := a.output()
	fmt.Fprintln(out, a.tr("在本机运行 codex-remote open 即可启动，也可以按下面的步骤使用远端终端。", "Run codex-remote open locally, or follow the steps below to use a remote terminal."))
	if cfg.Plan.Mode != route.DirectRemote {
		fmt.Fprintln(out, a.tr(
			"先在本机运行 codex-remote tunnel 并保持窗口打开。已有对应的 SSH 转发时可直接复用。",
			"Keep codex-remote tunnel running locally or reuse an existing SSH forward."))
	}
	fmt.Fprintf(out, a.tr(
		"新开远端终端，进入 %s 后运行 codex，或用 codex resume 恢复会话。\n",
		"In a new remote terminal, go to %s and run codex, or use codex resume to continue a session.\n"), displayRemoteDir(cfg.RemoteDir))
}

func (a App) input() io.Reader {
	if a.In != nil {
		return a.In
	}
	return os.Stdin
}

func (a App) prompt(reader *bufio.Reader, message string) string {
	fmt.Fprint(a.output(), message)
	value, _ := reader.ReadString('\n')
	return strings.TrimSpace(value)
}
