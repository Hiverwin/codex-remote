package discovery

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

type Candidate struct {
	URL    string `json:"url"`
	Source string `json:"source"`
}

type Runner interface {
	Run(context.Context, string, ...string) (string, error)
}

type execRunner struct{}

func (execRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	output, err := exec.CommandContext(ctx, name, args...).Output()
	return string(output), err
}

type Finder struct {
	GOOS   string
	Getenv func(string) string
	Runner Runner
}

func (f Finder) Candidates(ctx context.Context) []Candidate {
	getenv := f.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	goos := f.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	runner := f.Runner
	if runner == nil {
		runner = execRunner{}
	}

	candidates := []Candidate{}
	for _, name := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		if value := strings.TrimSpace(getenv(name)); value != "" {
			candidates = appendUnique(candidates, Candidate{URL: value, Source: name})
		}
	}
	if goos == "darwin" {
		if output, err := runner.Run(ctx, "scutil", "--proxy"); err == nil {
			for _, candidate := range parseMacOSProxies(output) {
				candidates = appendUnique(candidates, candidate)
			}
		}
	}
	for _, candidate := range commonLoopbackCandidates {
		candidates = appendUnique(candidates, candidate)
	}
	return candidates
}

func parseMacOSProxies(output string) []Candidate {
	values := map[string]string{}
	for _, line := range strings.Split(output, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if ok {
			values[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	result := []Candidate{}
	if values["HTTPEnable"] == "1" && loopbackHost(values["HTTPProxy"]) && values["HTTPPort"] != "" {
		result = append(result, Candidate{
			URL:    fmt.Sprintf("http://%s:%s", values["HTTPProxy"], values["HTTPPort"]),
			Source: "macOS system HTTP proxy",
		})
	}
	if values["SOCKSEnable"] == "1" && loopbackHost(values["SOCKSProxy"]) && values["SOCKSPort"] != "" {
		result = append(result, Candidate{
			URL:    fmt.Sprintf("socks5://%s:%s", values["SOCKSProxy"], values["SOCKSPort"]),
			Source: "macOS system SOCKS proxy",
		})
	}
	return result
}

func loopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func appendUnique(items []Candidate, candidate Candidate) []Candidate {
	for _, item := range items {
		if item.URL == candidate.URL {
			return items
		}
	}
	return append(items, candidate)
}

var commonLoopbackCandidates = []Candidate{
	{URL: "http://127.0.0.1:7890", Source: "common HTTP/mixed port"},
	{URL: "http://127.0.0.1:7897", Source: "common HTTP/mixed port"},
	{URL: "http://127.0.0.1:10809", Source: "common HTTP port"},
	{URL: "socks5://127.0.0.1:1080", Source: "common SOCKS5 port"},
	{URL: "socks5://127.0.0.1:7891", Source: "common SOCKS5 port"},
	{URL: "socks5://127.0.0.1:10808", Source: "common SOCKS5 port"},
}
