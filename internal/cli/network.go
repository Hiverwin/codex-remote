package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/probe"
	"github.com/Hiverwin/codex-remote/internal/remote"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

func (a App) prober() Prober {
	if a.Prober != nil {
		return a.Prober
	}
	return probe.Prober{}
}

func (a App) sshFailure(jsonMode bool) int {
	return a.fail(jsonMode, 1, "ssh_failed", a.tr("SSH 连接失败。请检查实例状态、登录指令和身份验证。", "SSH connection failed. Check the instance, login command and authentication."))
}

func localProxyURL(plan route.Plan) string {
	switch plan.Mode {
	case route.ReverseHTTP:
		return "http://" + plan.LocalProxy
	case route.ReverseSOCKSProxy:
		return "socks5h://" + plan.LocalProxy
	}
	return ""
}

// SSH can bind a forward even if its local destination has since gone away.
func (a App) checkSavedProxy(ctx context.Context, cfg config.Config) error {
	raw := localProxyURL(cfg.Plan)
	if raw == "" {
		return nil
	}
	_, normalized, ok := parseLocalProxy(raw)
	if !ok {
		return errors.New(a.invalidProxyMessage())
	}
	result := a.prober().Local(ctx, normalized)
	if route.AcceptsResponsesStatus(result.Status) {
		return nil
	}
	reason := result.Error
	if result.Status != 0 {
		reason = fmt.Sprintf("HTTP %d", result.Status)
	}
	return fmt.Errorf(a.tr("本机代理 %s 不可用（%s）。请检查代理软件和端口，或运行 codex-remote setup 重新检测。", "Local proxy %s is unavailable (%s). Check the proxy app and port or run codex-remote setup again."), normalized, reason)
}

// A remote listener may belong to another SSH session. Do not forward to
// it, stop it or silently create a parallel tunnel on another port.
func (a App) prepareTunnel(ctx context.Context, cfg *config.Config, installing bool) error {
	if cfg.Plan.Mode == route.DirectRemote {
		return nil
	}
	check := a.CheckPorts
	if check == nil {
		check = remote.CheckPorts
	}
	err := check(ctx, *cfg)
	var busy *remote.PortConflictError
	if installing && cfg.Plan.Mode == route.ReverseHTTP && errors.As(err, &busy) && busy.ManagedAdapter && cfg.HTTPPort() == config.DefaultHTTPPort {
		// A previous SOCKS setup left our own verified HTTP adapter running.
		// Preserve it and check a separate forward before updating env.sh.
		cfg.RemoteHTTPPort = config.DefaultHTTPPort + 1
		err = check(ctx, *cfg)
	}
	return err
}

func (a App) tunnelError(jsonMode bool, err error) int {
	var busy *remote.PortConflictError
	if errors.As(err, &busy) {
		role := map[string]string{
			"socks-forward": a.tr("SOCKS5 监听", "SOCKS5 listener"),
			"http-forward":  a.tr("HTTP 转发", "HTTP forward"),
			"http-adapter":  a.tr("HTTP 适配器", "HTTP adapter"),
		}[busy.Purpose]
		return a.fail(jsonMode, 1, "port_in_use", fmt.Sprintf(a.tr(
			"远端 %s地址 127.0.0.1:%d 已被占用。未建立新隧道。请先退出已有的 open、tunnel、VS Code Remote-SSH 或手动隧道，再重试。若仍被占用，请检查远端监听进程。",
			"Remote %s port 127.0.0.1:%d is busy. No new tunnel was opened. Close any active open, tunnel, VS Code Remote-SSH or manual tunnel and retry. If still busy, check the remote listener."), role, busy.Port))
	}
	return a.fail(jsonMode, 1, "port_check_failed", err.Error())
}

func (a App) closeMaster(target sshcmd.Target) {
	if a.CheckPorts != nil || sshcmd.Validate(target) != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = (remote.ExecMasterCloser{}).Close(ctx, target)
}

// A model-backed check is explicit so setup and ordinary diagnostics never
// spend a user's Codex allowance or send a project listing to the model.
func (a App) verifySavedTools(ctx context.Context, jsonMode bool) int {
	cfg, err := config.Load(a.configPath())
	if err != nil {
		return a.fail(jsonMode, 1, "config_unavailable", err.Error())
	}
	if err := a.checkSavedProxy(ctx, cfg); err != nil {
		return a.fail(jsonMode, 1, "local_proxy_unavailable", err.Error())
	}
	if cfg.Plan.Mode != route.DirectRemote {
		defer a.closeMaster(cfg.Target)
	}
	if err := a.prepareTunnel(ctx, &cfg, false); err != nil {
		return a.tunnelError(jsonMode, err)
	}
	verify := a.VerifyTools
	if verify == nil {
		verify = remote.VerifyTools
	}
	if !jsonMode {
		fmt.Fprintln(a.output(), a.tr("正在调用一次 Codex 验证远端工具，会使用账号额度…", "Running a live Codex tool check against your saved host. This uses your Codex allowance…"))
	}
	check, err := verify(ctx, cfg)
	result := envelope{Command: "doctor", Data: check, OK: err == nil}
	code := 0
	if err != nil {
		code = 1
		result.Error = &errorBody{Code: "tool_check_failed", Message: fmt.Sprintf(a.tr("未能验证全部工具（%v）。请检查网络和 Codex 登录，运行 codex-remote repair 后重试。", "Could not verify all tools (%v). Check the connection and Codex login, run codex-remote repair and retry."), err)}
	}
	if jsonMode {
		a.writeJSON(result)
		return code
	}
	if err != nil {
		fmt.Fprintf(a.output(), a.tr("已通过的检查（true 表示通过）  Shell=%t  目录读取=%t  临时文件读写=%t\n", "Verified checks  Shell=%t  directory read=%t  temporary file I/O=%t\n"), check.Shell, check.DirectoryRead, check.TempFileRW)
		return a.fail(false, code, result.Error.Code, result.Error.Message)
	}
	fmt.Fprintln(a.output(), a.tr("✓ Codex 已执行 Shell 命令、列出项目目录并读写临时文件。", "✓ Codex ran a shell command, listed the project directory and verified temporary file I/O."))
	return 0
}
