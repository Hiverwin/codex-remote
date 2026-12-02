package discovery

import (
	"context"
	"errors"
	"reflect"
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
