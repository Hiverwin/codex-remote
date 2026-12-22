package discovery

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type fakeRunner struct {
	output string
	err    error
}

func (f fakeRunner) Run(context.Context, string, ...string) (string, error) {
	return f.output, f.err
}

func TestFinderCombinesEnvironmentMacOSAndLoopbackDefaults(t *testing.T) {
	t.Parallel()

	environment := map[string]string{
		"HTTPS_PROXY": "http://127.0.0.1:7890",
		"ALL_PROXY":   "socks5://127.0.0.1:7891",
	}
	finder := Finder{
		GOOS:   "darwin",
		Getenv: func(name string) string { return environment[name] },
		Runner: fakeRunner{output: `<dictionary> {
  HTTPEnable : 1
  HTTPProxy : 127.0.0.1
  HTTPPort : 7890
  SOCKSEnable : 1
  SOCKSProxy : 127.0.0.1
  SOCKSPort : 1080
}`},
	}
	got := finder.Candidates(context.Background())
	wantFirst := []Candidate{
		{URL: "http://127.0.0.1:7890", Source: "HTTPS_PROXY"},
		{URL: "socks5://127.0.0.1:7891", Source: "ALL_PROXY"},
		{URL: "socks5://127.0.0.1:1080", Source: "macOS system SOCKS proxy"},
	}
	if len(got) < len(wantFirst) || !reflect.DeepEqual(got[:len(wantFirst)], wantFirst) {
		t.Fatalf("Candidates() prefix = %#v, want %#v", got, wantFirst)
	}
}

func TestFinderStillReturnsCommonPortsWhenScutilFails(t *testing.T) {
	t.Parallel()

	finder := Finder{
		GOOS: "darwin", Getenv: func(string) string { return "" },
		Runner: fakeRunner{err: errors.New("scutil missing")},
	}
	got := finder.Candidates(context.Background())
	if len(got) == 0 || got[0].URL != "http://127.0.0.1:7890" {
		t.Fatalf("Candidates() = %#v", got)
	}
}

func TestFinderUsesMacOSHTTPSProxyForConnect(t *testing.T) {
	t.Parallel()

	finder := Finder{
		GOOS: "darwin", Getenv: func(string) string { return "" },
		Runner: fakeRunner{output: `HTTPSEnable : 1
HTTPSProxy : 127.0.0.1
HTTPSPort : 7890`},
	}
	got := finder.Candidates(context.Background())
	want := Candidate{URL: "http://127.0.0.1:7890", Source: "macOS system HTTPS proxy"}
	if len(got) != len(commonLoopbackCandidates) || got[0] != want {
		t.Fatalf("expected the HTTPS proxy first, deduplicated against defaults, got %#v", got)
	}
}

func TestMacOSProxiesNormalizeIPv6LoopbackAndPreserveOrder(t *testing.T) {
	t.Parallel()

	got := parseMacOSProxies(`SOCKSEnable : 1
SOCKSProxy : ::1
SOCKSPort : 9903
HTTPSEnable : 1
HTTPSProxy : [::1]
HTTPSPort : 9902
HTTPEnable : 1
HTTPProxy : ::1
HTTPPort : 9901`)
	want := []Candidate{
		{URL: "http://[::1]:9901", Source: "macOS system HTTP proxy"},
		{URL: "http://[::1]:9902", Source: "macOS system HTTPS proxy"},
		{URL: "socks5://[::1]:9903", Source: "macOS system SOCKS proxy"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseMacOSProxies() = %#v, want %#v", got, want)
	}
}

func TestMacOSProxiesSkipDisabledNonLoopbackAndInvalidPorts(t *testing.T) {
	t.Parallel()

	got := parseMacOSProxies(`HTTPEnable : 0
HTTPProxy : 127.0.0.1
HTTPPort : 7890
HTTPSEnable : 1
HTTPSProxy : 192.168.1.20
HTTPSPort : 1234
SOCKSEnable : 1
SOCKSProxy : localhost
SOCKSPort : 65536`)
	if len(got) != 0 {
		t.Fatalf("unexpected candidates: %#v", got)
	}
}

type systemRunner map[string]string

func (r systemRunner) Run(_ context.Context, name string, args ...string) (string, error) {
	value, ok := r[name+" "+strings.Join(args, " ")]
	if !ok {
		return "", errors.New("setting unavailable")
	}
	return value, nil
}

func TestFinderUsesGNOMEManualProxies(t *testing.T) {
	t.Parallel()
	settings := systemRunner{
		"gsettings get org.gnome.system.proxy mode":       "'manual'\n",
		"gsettings get org.gnome.system.proxy.http host":  "'127.0.0.1'",
		"gsettings get org.gnome.system.proxy.http port":  "8190",
		"gsettings get org.gnome.system.proxy.https host": "'127.0.0.1'",
		"gsettings get org.gnome.system.proxy.https port": "8190",
		"gsettings get org.gnome.system.proxy.socks host": "'::1'",
		"gsettings get org.gnome.system.proxy.socks port": "8191",
	}
	finder := Finder{GOOS: "linux", Runner: settings, Getenv: func(name string) string {
		if name == "HTTPS_PROXY" {
			return "http://localhost:8118"
		}
		return ""
	}}
	want := []Candidate{
		{URL: "http://localhost:8118", Source: "HTTPS_PROXY"},
		{URL: "http://127.0.0.1:8190", Source: "GNOME HTTP proxy"},
		{URL: "socks5://[::1]:8191", Source: "GNOME SOCKS proxy"},
	}
	if got := finder.Candidates(context.Background()); !reflect.DeepEqual(got, append(want, commonLoopbackCandidates...)) {
		t.Fatalf("unexpected GNOME candidates: %#v", got)
	}
	settings["gsettings get org.gnome.system.proxy.http use-authentication"] = "true"
	settings["gsettings get org.gnome.system.proxy.https host"] = "'10.0.0.1'"
	settings["gsettings get org.gnome.system.proxy.socks host"] = "'user:secret@localhost'"
	if got := finder.Candidates(context.Background()); !reflect.DeepEqual(got, append(want[:1:1], commonLoopbackCandidates...)) {
		t.Fatalf("expected to drop authenticated and non-loopback proxies: %#v", got)
	}
	settings["gsettings get org.gnome.system.proxy mode"] = "'auto'"
	settings["gsettings get org.gnome.system.proxy.https host"] = "'localhost'"
	if got := finder.Candidates(context.Background()); !reflect.DeepEqual(got, append(want[:1:1], commonLoopbackCandidates...)) {
		t.Fatalf("expected to ignore PAC mode: %#v", got)
	}
}

func TestFinderUsesWindowsManualProxies(t *testing.T) {
	t.Parallel()
	const query = `reg query HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings /v `
	for _, tc := range []struct {
		name, enabled, server string
		want                  []Candidate
	}{
		{"single", "0x1", "localhost:8190", []Candidate{{URL: "http://localhost:8190", Source: "Windows user HTTP proxy"}}},
		{"per protocol", "0x1", "http=127.0.0.1:8190;https=127.0.0.1:8190; socks=[::1]:8191", []Candidate{
			{URL: "http://127.0.0.1:8190", Source: "Windows user HTTP proxy"},
			{URL: "socks5://[::1]:8191", Source: "Windows user SOCKS proxy"},
		}},
		{"HTTPS only", "0x1", "https=localhost:8443", []Candidate{{URL: "http://localhost:8443", Source: "Windows user HTTPS proxy"}}},
		{"disabled", "0x0", "localhost:8190", nil},
		{"unsafe", "0x1", "http=10.0.0.1:7890;https=user:secret@localhost:8190;socks=localhost:0;ftp=localhost:8192", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			finder := Finder{GOOS: "windows", Getenv: func(string) string { return "" }, Runner: systemRunner{
				query + "ProxyEnable": "\r\n   ProxyEnable   REG_DWORD   " + tc.enabled + "\r\n",
				query + "ProxyServer": "    ProxyServer   REG_SZ   " + tc.server + "\r\n",
			}}
			if got := finder.Candidates(context.Background()); !reflect.DeepEqual(got, append(tc.want, commonLoopbackCandidates...)) {
				t.Fatalf("unexpected Windows candidates: %#v", got)
			}
		})
	}
}
