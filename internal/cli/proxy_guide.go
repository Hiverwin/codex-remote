package cli

import (
	"bufio"
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/discovery"
	"github.com/Hiverwin/codex-remote/internal/route"
)

// Manual input with no scheme can be a mixed/HTTP port or a SOCKS5 port.
// Never probe unvalidated input or retain rejected URLs in diagnostics.
func manualCandidates(raw string) []discovery.Candidate {
	raw = strings.TrimSpace(raw)
	if port, err := strconv.ParseUint(raw, 10, 16); err == nil {
		raw = "127.0.0.1:" + strconv.Itoa(int(port))
	}
	explicit := strings.Contains(raw, "://")
	if !explicit {
		raw = "http://" + raw
	}
	proxy, normalized, ok := parseLocalProxy(raw)
	if !ok {
		return nil
	}
	candidates := []discovery.Candidate{{URL: normalized, Source: "manual"}}
	if !explicit {
		candidates = append(candidates, discovery.Candidate{URL: "socks5h://" + proxy.Address, Source: "manual"})
	}
	return candidates
}

func (a App) checkLocal(ctx context.Context, p Prober, report *doctorReport, manual []discovery.Candidate) {
	report.ProxyAttempts = nil
	report.LocalDirect = p.Local(ctx, "")
	report.Plan = route.Decide(route.Input{RemoteStatus: report.Remote.Status, LocalDirectStatus: report.LocalDirect.Status})
	if report.Plan.Mode != route.Unavailable {
		return
	}
	if manual == nil {
		manual = a.proxyCandidates(ctx)
		if report.saved != nil {
			if url := localProxyURL(report.saved.Plan); url != "" {
				manual = append([]discovery.Candidate{{URL: url, Source: "saved"}}, manual...)
			}
		}
	}
	tryProxies(ctx, p, report, manual)
}

func tryProxies(ctx context.Context, p Prober, report *doctorReport, candidates []discovery.Candidate) {
	report.ProxyAttempts = nil
	seen := make(map[string]bool)
	for _, candidate := range candidates {
		if ctx.Err() != nil {
			return
		}
		raw := strings.TrimSpace(candidate.URL)
		if !strings.Contains(raw, "://") {
			raw = "http://" + raw
		}
		parsed, normalized, ok := parseLocalProxy(raw)
		if !ok {
			continue
		}
		key := string(parsed.Kind) + "://" + parsed.Address
		if seen[key] {
			continue
		}
		seen[key] = true
		result := p.Local(ctx, normalized)
		report.ProxyAttempts = append(report.ProxyAttempts, proxyAttempt{URL: normalized, Source: candidate.Source, Result: result})
		if route.AcceptsResponsesStatus(result.Status) {
			report.Proxy, report.ProxySource = result, candidate.Source
			parsed.Status = result.Status
			report.Plan = route.Decide(route.Input{Proxy: parsed})
			return
		}
	}
}

func (a App) chooseProxy(ctx context.Context, reader *bufio.Reader, p Prober, report *doctorReport) error {
	out := a.output()
	read := func() (string, error) {
		line, err := reader.ReadString('\n')
		if err != nil {
			return "", fmt.Errorf(a.tr("输入中断（%v），配置未更改。请在交互终端重新运行 codex-remote setup", "Input interrupted (%v). No settings changed. Rerun codex-remote setup in an interactive terminal."), err)
		}
		return strings.TrimSpace(line), nil
	}
	fmt.Fprintln(out, a.tr("暂时无法连接。请检查本机网络或打开已有的代理软件。", "Unable to connect. Check your network or start your local proxy app."))
	for report.Plan.Mode == route.Unavailable {
		if err := ctx.Err(); err != nil {
			return err
		}
		fmt.Fprint(out, a.tr("  1) 自动查找本机代理\n  2) 手动输入本机代理 URL\n请选择 [1/2，回车自动查找] ", "  1) Find a local proxy automatically\n  2) Enter a local proxy URL\nChoose [1/2, Enter for automatic] "))
		choice, err := read()
		if err != nil {
			return err
		}
		switch choice {
		case "", "1":
			fmt.Fprintln(out, a.tr("正在重试本机直连，并检查系统代理、环境变量和常见端口…", "Rechecking local access, system proxies, environment variables and common ports…"))
			a.checkLocal(ctx, p, report, nil)
		case "2":
			fmt.Fprintln(out, a.tr("打开本机代理软件的设置，查找混合端口（Mixed）、HTTP 或 SOCKS5 端口。\n例如 http://127.0.0.1:7890 或 socks5h://127.0.0.1:7891。请勿粘贴订阅链接或密码。", "Open your local proxy app settings and look for the Mixed, HTTP or SOCKS5 port.\nExamples include http://127.0.0.1:7890 and socks5h://127.0.0.1:7891. Never paste a subscription link or password."))
			fmt.Fprint(out, a.tr("本机代理 URL（也可以只填端口号） ", "Local proxy URL or port number "))
			entered, err := read()
			if err != nil {
				return err
			}
			candidates := manualCandidates(entered)
			if len(candidates) == 0 {
				fmt.Fprintln(out, a.invalidProxyMessage())
				continue
			}
			tryProxies(ctx, p, report, candidates)
		default:
			fmt.Fprintln(out, a.tr("请输入 1 或 2。", "Enter 1 or 2."))
			continue
		}
		if report.Plan.Mode == route.Unavailable {
			fmt.Fprintln(out, a.tr("未找到可用的本机代理。请确认代理正在运行，检查端口后重试。", "No working proxy found. Check the app and port, then retry."))
			if choice == "2" {
				for _, attempt := range report.ProxyAttempts {
					a.printProbe(attempt.URL, attempt.Result)
				}
			}
		}
	}
	return nil
}

func (a App) invalidProxyMessage() string {
	return a.tr("请输入本机回环地址的 HTTP 或 SOCKS5 代理（如 http://127.0.0.1:7890），端口范围为 1 到 65535。", "Enter a loopback HTTP or SOCKS5 proxy such as http://127.0.0.1:7890 with port 1 to 65535.")
}

func (a App) printNetwork(cfg config.Config) {
	a.printConnectionSummary(cfg)
	if cfg.Plan.Mode == route.ReverseSOCKS || cfg.Plan.Mode == route.ReverseSOCKSProxy {
		fmt.Fprintf(a.output(), a.tr("远端 SOCKS5 监听  127.0.0.1:%d  ·  远端 HTTP 适配器  127.0.0.1:%d（自动管理）\n", "Remote SOCKS5 listener  127.0.0.1:%d  ·  Remote HTTP adapter  127.0.0.1:%d (automatic)\n"), cfg.SOCKSPort(), cfg.HTTPPort())
	}
}

func (a App) printConnectionSummary(cfg config.Config) {
	out := a.output()
	switch cfg.Plan.Mode {
	case route.DirectRemote:
		fmt.Fprintln(out, a.tr("远端直连，无需代理或 SSH 隧道。", "Remote direct access. No proxy or SSH tunnel needed."))
		return
	case route.ReverseSOCKS:
		fmt.Fprintln(out, a.tr("使用本机网络，自动建立 SSH 隧道，无需填写代理。", "Using this computer’s network. SSH builds the tunnel automatically. No proxy input needed."))
	case route.ReverseSOCKSProxy, route.ReverseHTTP:
		fmt.Fprintf(out, a.tr("本机代理  %s（请保持代理软件运行）\n", "Local proxy  %s (keep the proxy app running)\n"), localProxyURL(cfg.Plan))
		if cfg.Plan.Mode == route.ReverseHTTP {
			fmt.Fprintf(out, a.tr("远端 HTTP 转发  127.0.0.1:%d（SSH 自动建立）\n", "Remote HTTP forward  127.0.0.1:%d (managed by SSH)\n"), cfg.HTTPPort())
			return
		}
	default:
		return
	}
}
