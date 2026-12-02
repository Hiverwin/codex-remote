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
	"github.com/Hiverwin/codex-remote/internal/discovery"
	"github.com/Hiverwin/codex-remote/internal/probe"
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
	sshCommand := flags.String("ssh-command", "", "AutoDL SSH 登录指令")
	remoteDir := flags.String("remote-dir", "", "远程项目目录")
	proxyURL := flags.String("proxy", "", "本机 HTTP/SOCKS5 代理 URL")
	dryRun := flags.Bool("dry-run", false, "仅预览，不保存")
	sandboxOverride := flags.Bool("sandbox-override", false, "明确启用 Codex 完全访问模式")
	if err := flags.Parse(args); err != nil {
		return a.fail(jsonMode, 2, "invalid_arguments", err.Error())
	}
	if flags.NArg() != 0 {
		return a.fail(jsonMode, 2, "invalid_arguments", unexpectedArgumentsMessage(flags.Args()))
	}

	reader := bufio.NewReader(a.input())
	if jsonMode && (*sshCommand == "" || *remoteDir == "") {
		return a.fail(true, 2, "missing_arguments", "JSON 模式需要 --ssh-command 和 --remote-dir")
	}
	if *sshCommand == "" {
		*sshCommand = a.prompt(reader, "[1/6] 粘贴 AutoDL SSH 登录指令: ")
	}
	target, err := sshcmd.Parse(*sshCommand)
	if err != nil {
		return a.fail(jsonMode, 2, "invalid_ssh_command", err.Error())
	}
	if *remoteDir == "" {
		*remoteDir = a.prompt(reader, "[2/6] 远程项目目录 [~/autodl-tmp]: ")
		if *remoteDir == "" {
			*remoteDir = "~/autodl-tmp"
		}
	}
	if _, err := remotepath.ShellExpression(*remoteDir); err != nil {
		return a.fail(jsonMode, 2, "invalid_remote_dir", err.Error())
	}
	if *proxyURL != "" {
		if _, _, ok := parseProxyInput(strings.TrimSpace(*proxyURL)); !ok {
			return a.fail(jsonMode, 2, "invalid_proxy", "代理必须是本机回环地址上的 http:// 或 socks5:// URL")
		}
	}

	if !jsonMode {
		fmt.Fprintln(a.output(), "[3/6] 正在检查真实 Responses 接口…")
	}
	report := a.runSetupChecks(ctx, target, strings.TrimSpace(*proxyURL))
	if report.Plan.Mode == route.Unavailable && !jsonMode && *proxyURL == "" {
		entered := a.prompt(reader, "      未自动发现可用链路。输入本机代理 URL（留空取消）: ")
		if entered != "" {
			report = a.runSetupChecks(ctx, target, entered)
		}
	}
	if report.Plan.Mode == route.Unavailable {
		if jsonMode {
			a.writeJSON(envelope{OK: false, Command: "setup", Data: report,
				Error: &errorBody{Code: "network_unavailable", Message: "没有找到可用网络方案"}})
			return 1
		}
		a.printDoctor(report)
		return a.fail(false, 1, "network_unavailable", "没有找到可用网络方案；可输入 http://127.0.0.1:端口 或 socks5://127.0.0.1:端口")
	}

	cfg := config.Config{
		Version: 1, Target: target, RemoteDir: *remoteDir, Plan: report.Plan,
		RemoteHTTPPort: 17891, RemoteSOCKSPort: 17890,
		UseSandboxOverride: *sandboxOverride,
	}
	var remoteReport remotepkg.Report
	if !*dryRun {
		if !jsonMode {
			fmt.Fprintln(a.output(), "[4/6] 正在安装并检查远端 Codex、ripgrep 和网络适配器…")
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
				return a.fail(true, 3, "sandbox_confirmation_required", "远端禁止 user namespace；确认风险后使用 --sandbox-override 重新运行")
			}
			answer := strings.ToLower(a.prompt(reader,
				"[5/6] 远端禁止 Codex 沙箱。是否启用 danger-full-access 兼容模式？[y/N]: "))
			if answer != "y" && answer != "yes" {
				return a.fail(false, 3, "sandbox_confirmation_required", "未启用兼容模式，配置未保存")
			}
			cfg.UseSandboxOverride = true
		}
		if err := config.Save(a.configPath(), cfg); err != nil {
			return a.fail(jsonMode, 1, "config_save_failed", err.Error())
		}
	}
	result := setupResult{Saved: !*dryRun, ConfigPath: a.configPath(), Config: cfg, Checks: report, Remote: remoteReport}
	if jsonMode {
		a.writeJSON(envelope{OK: true, Command: "setup", Data: result})
	} else {
		a.printDoctor(report)
		if *dryRun {
			fmt.Fprintln(a.output(), "[4/6] 预览完成，没有安装或写入文件。")
		} else {
			fmt.Fprintf(a.output(), "[5/6] ✓ Codex: %s；登录: %s；rg: %s\n",
				remoteReport.CodexVersion, remoteReport.Auth, remoteReport.RipgrepVersion)
			fmt.Fprintln(a.output(), "[6/6] ✓ 配置已保存:", a.configPath())
			fmt.Fprintln(a.output(), "下一步运行: codex-remote open")
		}
	}
	return 0
}

func (a App) runSetupChecks(ctx context.Context, target sshcmd.Target, explicitProxy string) doctorReport {
	p := a.Prober
	if p == nil {
		p = probe.Prober{}
	}
	report := doctorReport{Target: &target}
	report.Remote = p.Remote(ctx, target)
	if !route.AcceptsResponsesStatus(report.Remote.Status) {
		report.LocalDirect = p.Local(ctx, "")
	} else {
		report.LocalDirect.Error = "远端直连可用，已跳过"
	}
	proxyCandidate := route.Proxy{}
	candidates := []discovery.Candidate{}
	if explicitProxy != "" {
		candidates = append(candidates, discovery.Candidate{URL: explicitProxy, Source: "manual"})
	} else {
		candidates = a.proxyCandidates(ctx)
	}
	if !route.AcceptsResponsesStatus(report.Remote.Status) && !route.AcceptsResponsesStatus(report.LocalDirect.Status) {
		for _, candidate := range candidates {
			parsed, normalized, ok := parseProxyInput(candidate.URL)
			if !ok {
				continue
			}
			result := p.Local(ctx, normalized)
			report.ProxyAttempts = append(report.ProxyAttempts, proxyAttempt{
				URL: normalized, Source: candidate.Source, Result: result,
			})
			if route.AcceptsResponsesStatus(result.Status) {
				report.Proxy, report.ProxySource = result, candidate.Source
				parsed.Status = result.Status
				proxyCandidate = parsed
				break
			}
		}
	}
	report.Plan = route.Decide(route.Input{
		RemoteStatus: report.Remote.Status, LocalDirectStatus: report.LocalDirect.Status, Proxy: proxyCandidate,
	})
	return report
}

func parseProxyInput(raw string) (route.Proxy, string, bool) {
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	return parseLocalProxy(raw)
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
