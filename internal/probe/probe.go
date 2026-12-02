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
	cmd.Stdin = os.Stdin
	cmd.Stderr = os.Stderr
	output, err := cmd.Output()
	return string(output), err
}

type Prober struct {
	Runner Runner
}

func (p Prober) Local(ctx context.Context, proxyURL string) Result {
	args := curlArgs()
	if proxyURL != "" {
		args = append([]string{"--noproxy", "", "--proxy", proxyURL}, args...)
	} else {
		args = append([]string{"--noproxy", "*"}, args...)
	}
	return p.run(ctx, "curl", args...)
}

func (p Prober) Remote(ctx context.Context, target sshcmd.Target) Result {
	remoteCurl := "curl --noproxy '*' " + strings.Join(curlArgs(), " ")
	args := append(sshcmd.ConnectionOptions(),
		"-o", "BatchMode=no", "-o", "ConnectTimeout=10",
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

func curlArgs() []string {
	return []string{
		"-sS", "--max-time", "12",
		"-o", "/dev/null", "-w", "%{http_code}",
		"-H", "Content-Type:application/json",
		"-d", "{}", ResponsesURL,
	}
}
