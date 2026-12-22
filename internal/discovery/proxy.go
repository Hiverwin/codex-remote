package discovery

import (
	"context"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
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
	var system []Candidate
	switch goos {
	case "darwin":
		if output, err := runner.Run(ctx, "scutil", "--proxy"); err == nil {
			system = parseMacOSProxies(output)
		}
	case "linux":
		system = gnomeProxies(ctx, runner)
	case "windows":
		system = windowsProxies(ctx, runner)
	}
	for _, candidate := range system {
		candidates = appendUnique(candidates, candidate)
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
	for _, kind := range []string{"HTTP", "HTTPS", "SOCKS"} {
		if values[kind+"Enable"] == "1" {
			result = addSystemProxy(result, "macOS system", kind, values[kind+"Proxy"], values[kind+"Port"])
		}
	}
	return result
}

func gnomeProxies(ctx context.Context, runner Runner) []Candidate {
	// Read individual keys so we never request stored proxy passwords.
	get := func(schema, key string) string {
		out, err := runner.Run(ctx, "gsettings", "get", "org.gnome.system.proxy"+schema, key)
		if err != nil {
			return ""
		}
		return strings.Trim(strings.TrimSpace(out), "'")
	}
	if get("", "mode") != "manual" {
		return nil
	}
	var result []Candidate
	for _, kind := range []string{"HTTP", "HTTPS", "SOCKS"} {
		schema := "." + strings.ToLower(kind)
		host := get(schema, "host")
		if host == "" || kind == "HTTP" && get(schema, "use-authentication") == "true" {
			continue
		}
		result = addSystemProxy(result, "GNOME", kind, host, get(schema, "port"))
	}
	return result
}

func windowsProxies(ctx context.Context, runner Runner) []Candidate {
	get := func(name string) string {
		const key = `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`
		out, err := runner.Run(ctx, "reg", "query", key, "/v", name)
		if err == nil {
			for _, line := range strings.Split(out, "\n") {
				fields := strings.Fields(line)
				if len(fields) >= 3 && strings.EqualFold(fields[0], name) {
					return strings.Join(fields[2:], " ")
				}
			}
		}
		return ""
	}
	if enabled, _ := strconv.ParseUint(get("ProxyEnable"), 0, 32); enabled != 1 {
		return nil
	}
	var result []Candidate
	for _, entry := range strings.Split(get("ProxyServer"), ";") {
		kind, address, keyed := strings.Cut(entry, "=")
		if !keyed {
			kind, address = "HTTP", entry
		}
		kind = strings.ToUpper(strings.TrimSpace(kind))
		if kind != "HTTP" && kind != "HTTPS" && kind != "SOCKS" {
			continue
		}
		address = strings.TrimSpace(address)
		if kind != "SOCKS" {
			address = strings.TrimPrefix(address, "http://")
		}
		if host, port, err := net.SplitHostPort(address); err == nil {
			result = addSystemProxy(result, "Windows user", kind, host, port)
		}
	}
	return result
}

func addSystemProxy(result []Candidate, source, kind, host, port string) []Candidate {
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") && strings.Contains(host, ":") {
		host = host[1 : len(host)-1]
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if !loopbackHost(host) || err != nil || n == 0 {
		return result
	}
	// HTTPS settings select a proxy for HTTPS destinations via HTTP CONNECT.
	scheme := "http://"
	if kind == "SOCKS" {
		scheme = "socks5://"
	}
	return appendUnique(result, Candidate{
		URL:    scheme + net.JoinHostPort(host, port),
		Source: source + " " + kind + " proxy",
	})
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
