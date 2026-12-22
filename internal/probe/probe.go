package probe

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

const ResponsesURL = "https://api.openai.com/v1/responses"

type Result struct {
	Status int    `json:"status"`
	Error  string `json:"error,omitempty"`
}

type Runner interface {
	Run(ctx context.Context, name string, args ...string) (string, error)
}

type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	// Probes must not consume wizard answers. OpenSSH reads passwords from the controlling terminal.
	// Expected curl failures on unused local ports are summarized by the CLI.
	if name == "ssh" {
		cmd.Stderr = os.Stderr
	}
	output, err := cmd.Output()
	return string(output), err
}

type Prober struct {
	Runner Runner
}

func (p Prober) Local(ctx context.Context, proxyURL string) Result {
	args := curlArgs(os.DevNull)
	if proxyURL != "" {
		// Match the remote adapter, which asks the SOCKS5 server to resolve DNS.
		if strings.HasPrefix(proxyURL, "socks5://") {
			proxyURL = "socks5h://" + strings.TrimPrefix(proxyURL, "socks5://")
		}
		args = append([]string{"--noproxy", "", "--proxy", proxyURL}, args...)
	} else {
		args = append([]string{"--noproxy", "*"}, args...)
	}
	return p.run(ctx, "curl", args...)
}

func (p Prober) Remote(ctx context.Context, target sshcmd.Target) Result {
	remoteCurl := "curl --noproxy '*' " + strings.Join(curlArgs("/dev/null"), " ")
	args := append(sshcmd.ConnectionOptions(),
		"-o", "ClearAllForwardings=yes", "-o", "BatchMode=no", "-o", "ConnectTimeout=10",
		"-p", strconv.Itoa(target.Port),
		target.User+"@"+target.Host,
		remoteCurl,
	)
	return p.run(ctx, "ssh", args...)
}

func (p Prober) run(ctx context.Context, name string, args ...string) Result {
	runner := p.Runner
	if runner == nil {
		runner = ExecRunner{}
	}
	output, err := runner.Run(ctx, name, args...)
	if err != nil {
		return Result{Error: err.Error()}
	}
	status, err := strconv.Atoi(strings.TrimSpace(output))
	if err != nil || status < 100 || status > 599 {
		return Result{Error: fmt.Sprintf("无法解析 HTTP 状态码 %q", strings.TrimSpace(output))}
	}
	return Result{Status: status}
}

func curlArgs(output string) []string {
	return []string{
		"-s", "--connect-timeout", "5", "--max-time", "12",
		"-o", output, "-w", "%{http_code}",
		"-H", "Content-Type:application/json",
		"-d", "{}", ResponsesURL,
	}
}
