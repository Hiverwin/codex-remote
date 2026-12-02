package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/discovery"
	"github.com/Hiverwin/codex-remote/internal/probe"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

type doctorReport struct {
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
	sshCommand := flags.String("ssh-command", "", "AutoDL SSH 登录指令")
	if err := flags.Parse(args); err != nil {
		return a.fail(jsonMode, 2, "invalid_arguments", err.Error())
	}
	if flags.NArg() != 0 {
		return a.fail(jsonMode, 2, "invalid_arguments", unexpectedArgumentsMessage(flags.Args()))
	}

	target, err := a.doctorTarget(*sshCommand)
	if err != nil {
		return a.fail(jsonMode, 2, "invalid_ssh_command", err.Error())
	}
	p := a.Prober
	if p == nil {
		p = probe.Prober{}
	}
	report := doctorReport{Target: target}
	if target != nil {
		report.Remote = p.Remote(ctx, *target)
	} else {
		report.Remote.Error = "未提供 SSH 指令，已跳过远端探测"
	}
	report.LocalDirect = p.Local(ctx, "")

	proxyCandidate := route.Proxy{}
	if !route.AcceptsResponsesStatus(report.LocalDirect.Status) {
		for _, candidate := range a.proxyCandidates(ctx) {
			parsed, normalized, ok := parseLocalProxy(candidate.URL)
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
		RemoteStatus: report.Remote.Status, LocalDirectStatus: report.LocalDirect.Status,
		Proxy: proxyCandidate,
	})

	if report.Plan.Mode == route.Unavailable {
		if jsonMode {
			a.writeJSON(envelope{OK: false, Command: "doctor", Data: report,
				Error: &errorBody{Code: "network_unavailable", Message: "没有找到可用网络方案"}})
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

func (a App) doctorTarget(command string) (*sshcmd.Target, error) {
	if command != "" {
		target, err := sshcmd.Parse(command)
		return &target, err
	}
	if cfg, err := config.Load(a.configPath()); err == nil && cfg.Target.Host != "" {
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

func (a App) printDoctor(report doctorReport) {
	line := func(label string, result probe.Result) {
		if result.Status != 0 {
			fmt.Fprintf(a.output(), "• %-12s HTTP %d\n", label, result.Status)
		} else {
			fmt.Fprintf(a.output(), "• %-12s 失败：%s\n", label, result.Error)
		}
	}
	line("远端直连", report.Remote)
	line("本机直连", report.LocalDirect)
	if report.ProxySource != "" {
		line("本机代理", report.Proxy)
	}
	for _, attempt := range report.ProxyAttempts {
		if !route.AcceptsResponsesStatus(attempt.Result.Status) {
			line("排除 "+attempt.Source, attempt.Result)
		}
	}
	fmt.Fprintln(a.output(), "✓ 推荐方案:", report.Plan.Mode)
}
