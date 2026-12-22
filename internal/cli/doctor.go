package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/discovery"
	"github.com/Hiverwin/codex-remote/internal/probe"
	"github.com/Hiverwin/codex-remote/internal/remote"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

type portReport struct {
	Status  string `json:"status"`
	Port    int    `json:"port,omitempty"`
	Purpose string `json:"purpose,omitempty"`
	Error   string `json:"error,omitempty"`
}

type doctorReport struct {
	SavedPorts    *portReport `json:"saved_ports,omitempty"`
	saved         *config.Config
	Target        *sshcmd.Target `json:"target,omitempty"`
	Remote        probe.Result   `json:"remote"`
	LocalDirect   probe.Result   `json:"local_direct"`
	Proxy         probe.Result   `json:"proxy,omitempty"`
	ProxySource   string         `json:"proxy_source,omitempty"`
	ProxyAttempts []proxyAttempt `json:"proxy_attempts,omitempty"`
	Plan          route.Plan     `json:"recommended_plan"`
}

type proxyAttempt struct {
	URL    string       `json:"url"`
	Source string       `json:"source"`
	Result probe.Result `json:"result"`
}

func (a App) doctor(ctx context.Context, args []string, jsonMode bool) int {
	flags := flag.NewFlagSet("doctor", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	sshCommand := flags.String("ssh-command", "", a.tr("AutoDL SSH 登录指令", "AutoDL SSH command"))
	verify := flags.Bool("verify-tools", false, a.tr("使用已保存的连接验证 Codex 工具", "Verify Codex tools using the saved connection"))
	if err := flags.Parse(args); err != nil {
		return a.fail(jsonMode, 2, "invalid_arguments", err.Error())
	}
	if flags.NArg() != 0 {
		return a.fail(jsonMode, 2, "invalid_arguments", a.unexpectedArgumentsMessage(flags.Args()))
	}

	if *verify {
		if *sshCommand != "" {
			return a.fail(jsonMode, 2, "invalid_arguments", a.tr("--verify-tools 使用已保存配置，不能同时指定 --ssh-command", "--verify-tools uses saved settings and cannot be combined with --ssh-command"))
		}
		return a.verifySavedTools(ctx, jsonMode)
	}
	saved, _ := config.Load(a.configPath())
	target, err := doctorTarget(*sshCommand, saved)
	if err != nil {
		return a.fail(jsonMode, 2, "invalid_ssh_command", err.Error())
	}
	p := a.prober()
	report := doctorReport{Target: target}
	if target != nil {
		if a.Prober == nil {
			defer a.closeMaster(*target)
		}
		report.Remote = p.Remote(ctx, *target)
		if report.Remote.Error == "exit status 255" {
			return a.sshFailure(jsonMode)
		}
	} else {
		report.Remote.Error = a.tr("未提供 SSH 指令，已跳过远端探测", "No SSH command was provided; remote probe skipped")
	}
	if target != nil && saved.Target == *target {
		report.saved = &saved
		if saved.Plan.Mode != route.DirectRemote {
			port := &portReport{Status: "available"}
			if err := a.prepareTunnel(ctx, &saved, false); err != nil {
				var busy *remote.PortConflictError
				if errors.As(err, &busy) {
					port.Status, port.Port, port.Purpose = "in_use", busy.Port, busy.Purpose
				} else {
					port.Status, port.Error = "unknown", err.Error()
				}
			}
			report.SavedPorts = port
		}
	}
	a.checkLocal(ctx, p, &report, nil)

	if report.Plan.Mode == route.Unavailable {
		if jsonMode {
			a.writeJSON(envelope{OK: false, Command: "doctor", Data: report,
				Error: &errorBody{Code: "network_unavailable", Message: a.tr("没有找到可用网络方案", "No working network plan was found")}})
		} else {
			a.printDoctor(report)
		}
		return 1
	}
	if jsonMode {
		a.writeJSON(envelope{OK: true, Command: "doctor", Data: report})
	} else {
		a.printDoctor(report)
	}
	return 0
}

func doctorTarget(command string, cfg config.Config) (*sshcmd.Target, error) {
	if command != "" {
		target, err := sshcmd.Parse(command)
		return &target, err
	}
	if cfg.Target.Host != "" {
		if err := sshcmd.Validate(cfg.Target); err != nil {
			return nil, err
		}
		return &cfg.Target, nil
	}
	return nil, nil
}

func (a App) proxyCandidates(ctx context.Context) []discovery.Candidate {
	finder := a.ProxyFinder
	if finder == nil {
		finder = discovery.Finder{Getenv: a.Getenv}
	}
	return finder.Candidates(ctx)
}

func parseLocalProxy(raw string) (route.Proxy, string, bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.User != nil || parsed.Host == "" || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return route.Proxy{}, "", false
	}
	host, port, err := net.SplitHostPort(parsed.Host)
	ip := net.ParseIP(host)
	if err != nil || host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return route.Proxy{}, "", false
	}
	parsedPort, err := strconv.Atoi(port)
	if err != nil || parsedPort < 1 || parsedPort > 65535 {
		return route.Proxy{}, "", false
	}
	kind := route.HTTPProxy
	if parsed.Scheme == "socks5" || parsed.Scheme == "socks5h" {
		kind = route.SOCKS5Proxy
	} else if parsed.Scheme != "http" {
		return route.Proxy{}, "", false
	}
	return route.Proxy{Kind: kind, Address: parsed.Host}, parsed.String(), true
}

func (a App) printProbe(label string, result probe.Result) {
	if result.Status != 0 {
		fmt.Fprintf(a.output(), "• %s  HTTP %d\n", label, result.Status)
		return
	}
	reason := a.localizeMessage(result.Error)
	switch result.Error {
	case "exit status 255":
		reason = a.tr("SSH 连接或认证失败", "SSH connection or authentication failed")
	case "exit status 7":
		reason = a.tr("无法连接，请检查代理是否启动及端口是否正确", "Connection failed. Check the proxy app and port.")
	case "exit status 28":
		reason = a.tr("连接超时", "Connection timed out")
	case "exit status 6":
		reason = a.tr("无法解析域名", "DNS lookup failed")
	case "exit status 127":
		reason = a.tr("远端缺少 curl", "curl is missing on the remote host")
	case "":
		reason = a.tr("无法连接", "Could not connect")
	}
	fmt.Fprintf(a.output(), "• %s  %s\n", label, reason)
}

func (a App) printDoctor(report doctorReport) {
	a.printProbe(a.tr("远端直连", "Remote direct"), report.Remote)
	a.printProbe(a.tr("本机直连", "Local direct"), report.LocalDirect)
	for _, attempt := range report.ProxyAttempts {
		a.printProbe(attempt.URL+" ("+attempt.Source+")", attempt.Result)
	}
	if ports := report.SavedPorts; ports != nil {
		switch ports.Status {
		case "available":
			fmt.Fprintln(a.output(), a.tr("• 已配置的远端端口可用。", "• Saved remote ports are available."))
		case "in_use":
			fmt.Fprintf(a.output(), a.tr("• 远端端口 %d 正在使用。若已有会话，无需再建隧道。\n", "• Remote port %d is in use. An existing session does not need another tunnel.\n"), ports.Port)
		default:
			fmt.Fprintln(a.output(), a.tr("• 无法确认端口状态", "• Could not check ports"), ports.Error)
		}
	}
	if report.Plan.Mode == route.Unavailable {
		fmt.Fprintln(a.output(), a.tr("未找到可用连接。请检查网络或代理设置，然后运行 codex-remote setup。", "No working route. Check the network or proxy settings and run codex-remote setup."))
		return
	}
	fmt.Fprintln(a.output(), a.tr("✓ 推荐方案", "✓ Recommended plan"), report.Plan.Mode)
}
