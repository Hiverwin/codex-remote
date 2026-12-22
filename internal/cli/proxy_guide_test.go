package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/discovery"
	"github.com/Hiverwin/codex-remote/internal/probe"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

type wizardProber struct {
	fakeProber
	sshCalls int
	urls     []string
}

func (p *wizardProber) Remote(ctx context.Context, target sshcmd.Target) probe.Result {
	p.sshCalls++
	return p.fakeProber.Remote(ctx, target)
}

func (p *wizardProber) Local(ctx context.Context, url string) probe.Result {
	p.urls = append(p.urls, url)
	return p.fakeProber.Local(ctx, url)
}

type delayedProxyFinder struct{ calls int }

func (f *delayedProxyFinder) Candidates(context.Context) []discovery.Candidate {
	f.calls++
	if f.calls < 3 {
		return nil
	}
	return []discovery.Candidate{{URL: "http://127.0.0.1:9922", Source: "system proxy"}}
}

func TestSetupProxyGuide(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, lang, input, working string
		mode                       route.Mode
		want                       []string
		urls                       []string
	}{
		{"already_direct", "zh", "", "", route.ReverseSOCKS, []string{"自动建立 SSH 隧道", "无需填写代理"}, []string{""}},
		{"auto_retry", "en", "1\n1\n", "http://127.0.0.1:9922", route.ReverseHTTP, []string{"Find a local proxy automatically", "Enter a local proxy URL", "127.0.0.1:9922"}, []string{"", "", "", "http://127.0.0.1:9922"}},
		{"number_http", "zh", "2\n9911\n", "http://127.0.0.1:9911", route.ReverseHTTP, []string{"混合端口", "回车", "127.0.0.1:9911"}, []string{"", "http://127.0.0.1:9911"}},
		{"bad_then_socks", "zh", "9\n2\nhttps://example.com/sub?secret\n2\n0\n2\n65536\n2\nhttp://user:secret@127.0.0.1:1234\n2\n192.168.0.1:8888\n2\n9900\n2\n9911\n", "socks5h://127.0.0.1:9911", route.ReverseSOCKSProxy, []string{"SOCKS5", "127.0.0.1:9911", "订阅链接"}, []string{"", "http://127.0.0.1:9900", "socks5h://127.0.0.1:9900", "http://127.0.0.1:9911", "socks5h://127.0.0.1:9911"}},
		{"explicit_url", "zh", "1\n2\nsocks5h://127.0.0.1:9911\n", "socks5h://127.0.0.1:9911", route.ReverseSOCKSProxy, []string{"127.0.0.1:9911"}, []string{"", "", "socks5h://127.0.0.1:9911"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			p := &wizardProber{fakeProber: fakeProber{remote: probe.Result{Status: 403}, local: map[string]probe.Result{tc.working: {Status: 401}}}}
			var out bytes.Buffer
			finder := &delayedProxyFinder{}
			app := App{Out: &out, Err: &out, In: strings.NewReader("ssh root@example.com\n\n" + tc.input), ConfigPath: path, CheckPorts: func(context.Context, config.Config) error { return nil }, Prober: p, ProxyFinder: finder, Installer: &fakeInstaller{}}
			if code := app.Run(context.Background(), []string{"--lang", tc.lang, "setup"}); code != 0 {
				t.Fatalf("exit %d: %s", code, out.String())
			}
			cfg, err := config.Load(path)
			if err != nil || cfg.Plan.Mode != tc.mode || p.sshCalls != 1 || !reflect.DeepEqual(p.urls, tc.urls) {
				t.Fatalf("config=%#v err=%v ssh=%d probes=%q", cfg, err, p.sshCalls, p.urls)
			}
			if tc.name == "auto_retry" && (finder.calls != 3 || strings.Count(out.String(), "Find a local proxy automatically") != 2) {
				t.Errorf("failed automatic search must return to the same menu: %s", out.String())
			}
			if tc.name == "number_http" && finder.calls != 1 {
				t.Errorf("manual entry must not search other ports")
			}
			if tc.working == "" && (finder.calls != 0 || strings.Contains(out.String(), "混合端口")) {
				t.Fatalf("unexpected discovery or prompt: %s", out.String())
			}
			for _, part := range tc.want {
				if !strings.Contains(out.String(), part) {
					t.Errorf("missing %q: %s", part, out.String())
				}
			}
			if strings.Contains(out.String(), "secret") || strings.Contains(out.String(), "3) ") || strings.Contains(out.String(), "3. ") {
				t.Errorf("unexpected output: %s", out.String())
			}
		})
	}
}

func TestSetupProxyGuideStopsWithoutInstalling(t *testing.T) {
	t.Parallel()
	for _, input := range []string{"3\n9911\n", "", "2\n9911", "1\n2\n"} {
		var out bytes.Buffer
		path := filepath.Join(t.TempDir(), "config.json")
		installer := &fakeInstaller{}
		app := App{Out: &out, Err: &out, In: strings.NewReader(input), ConfigPath: path, Prober: fakeProber{local: map[string]probe.Result{"http://127.0.0.1:9911": {Status: 401}}}, ProxyFinder: fakeProxyFinder{}, Installer: installer}
		code := app.Run(context.Background(), []string{"--lang", "en", "setup", "--ssh-command", "ssh root@example.com", "--remote-dir", "~/work"})
		if _, err := os.Stat(path); !os.IsNotExist(err) || code != 1 || installer.calls != 0 || !strings.Contains(out.String(), "Enter a local proxy URL") || strings.Contains(out.String(), "✓ Recommended plan: unavailable") {
			t.Fatalf("exit %d, calls %d: %s", code, installer.calls, out.String())
		}
	}
}

func TestSetupPortFlagAndJSON(t *testing.T) {
	t.Parallel()
	for _, port := range []string{"9911", "0", "65536", ""} {
		args := []string{"--json", "setup", "--dry-run", "--ssh-command", "ssh root@example.com", "--remote-dir", "~/work"}
		if port != "" {
			args = append(args, "--proxy", port)
		}
		var out bytes.Buffer
		p := &wizardProber{fakeProber: fakeProber{local: map[string]probe.Result{"socks5h://127.0.0.1:9911": {Status: 204}}}}
		app := App{Out: &out, Err: &out, In: strings.NewReader("9911\n"), Prober: p, ProxyFinder: fakeProxyFinder{}}
		code := app.Run(context.Background(), args)
		want := 2
		if port == "9911" {
			want = 0
		} else if port == "" {
			want = 1
		}
		if !json.Valid(out.Bytes()) || code != want || (code == 0 && !strings.Contains(out.String(), "reverse-socks-proxy")) || (want == 2 && p.sshCalls > 0) {
			t.Fatalf("--proxy %q: exit %d: %s", port, code, out.String())
		}
	}
}

func TestNetworkStatusDistinguishesPortRoles(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode        route.Mode
		proxy       string
		want, avoid []string
	}{
		{route.DirectRemote, "", []string{"远端直连"}, []string{"18222", "18333"}},
		{route.ReverseSOCKS, "", []string{"无需填写代理", "远端 SOCKS5", "18222", "远端 HTTP 适配器", "18333"}, []string{"127.0.0.1:7891"}},
		{route.ReverseHTTP, "127.0.0.1:7891", []string{"本机代理", "http://127.0.0.1:7891", "远端 HTTP 转发", "18333"}, []string{"18222", "HTTP 适配器"}},
		{route.ReverseSOCKSProxy, "127.0.0.1:7891", []string{"本机代理", "socks5h://127.0.0.1:7891", "远端 SOCKS5", "18222", "远端 HTTP 适配器", "18333"}, nil},
	} {
		var out bytes.Buffer
		app := App{ConfigPath: filepath.Join(t.TempDir(), "config.json"), Out: &out, Err: &out}
		if err := config.Save(app.ConfigPath, config.Config{Version: 1, Plan: route.Plan{Mode: tc.mode, LocalProxy: tc.proxy}, RemoteSOCKSPort: 18222, RemoteHTTPPort: 18333}); err != nil {
			t.Fatal(err)
		}
		if app.Run(context.Background(), []string{"--lang", "zh", "status"}) != 0 {
			t.Fatal(out.String())
		}
		for _, item := range tc.want {
			if !strings.Contains(out.String(), item) {
				t.Errorf("missing %q in %s", item, out.String())
			}
		}
		for _, item := range tc.avoid {
			if strings.Contains(out.String(), item) {
				t.Errorf("unexpected %q in %s", item, out.String())
			}
		}
	}
}

func TestSetupUsesWorkingLocalProxyWithoutQuestions(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	app := App{In: strings.NewReader("ssh root@example.com\n\n"), Out: &out, Err: &out, Prober: fakeProber{local: map[string]probe.Result{"http://127.0.0.1:9999": {Status: 204}}}, ProxyFinder: fakeProxyFinder{{URL: "http://127.0.0.1:9999", Source: "HTTP_PROXY"}}}
	code := app.Run(context.Background(), []string{"--lang", "zh", "setup", "--dry-run"})
	if code != 0 || !strings.Contains(out.String(), "http://127.0.0.1:9999") || strings.Contains(out.String(), "1) 自动查找") {
		t.Errorf("exit %d: %s", code, out.String())
	}
}
