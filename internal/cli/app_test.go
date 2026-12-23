package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/discovery"
	"github.com/Hiverwin/codex-remote/internal/probe"
	remotepkg "github.com/Hiverwin/codex-remote/internal/remote"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

type fakeProber struct {
	remote probe.Result
	local  map[string]probe.Result
}

type fakeInstaller struct {
	report          remotepkg.Report
	err             error
	calls           int
	cleanupCalls    int
	options         remotepkg.BootstrapOptions
	bootstrapConfig config.Config
	terminalConfigs []config.Config
	terminalErr     error
}

func (f *fakeInstaller) ConfigureTerminal(_ context.Context, cfg config.Config, _ io.Writer) error {
	f.terminalConfigs = append(f.terminalConfigs, cfg)
	return f.terminalErr
}

func (f *fakeInstaller) Cleanup(_ context.Context, _ config.Config, _ io.Writer) error {
	f.cleanupCalls++
	return f.err
}

type fakeProxyFinder []discovery.Candidate

func (f fakeProxyFinder) Candidates(context.Context) []discovery.Candidate { return f }

func (f *fakeInstaller) Bootstrap(_ context.Context, cfg config.Config, options remotepkg.BootstrapOptions, _ io.Writer) (remotepkg.Report, error) {
	f.calls++
	f.bootstrapConfig = cfg
	f.options = options
	return f.report, f.err
}

func (f fakeProber) Remote(context.Context, sshcmd.Target) probe.Result { return f.remote }
func (f fakeProber) Local(_ context.Context, proxy string) probe.Result {
	return f.local[proxy]
}

func TestHelpListsStableCommands(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	app := App{Out: &out, Err: &out}
	if code := app.Run(context.Background(), []string{"--help"}); code != 0 {
		t.Fatalf("Run() code = %d, want 0", code)
	}
	for _, command := range []string{"doctor", "setup", "open", "vscode", "app-server", "status", "repair", "uninstall"} {
		if !strings.Contains(out.String(), command) {
			t.Errorf("help does not mention %q:\n%s", command, out.String())
		}
	}
}

func TestVSCodeDryRunPrintsManagedSSHHost(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.json")
	cfg := config.Config{
		Version: 1,
		Target:  sshcmd.Target{User: "root", Host: "connect.example.com", Port: 14171},
		Plan:    route.Plan{Mode: route.ReverseSOCKS},
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	app := App{Out: &out, Err: &out, ConfigPath: path}
	if code := app.Run(context.Background(), []string{"vscode", "--alias", "autodl-codex", "--dry-run"}); code != 0 {
		t.Fatalf("Run() code = %d, output = %s", code, out.String())
	}
	for _, want := range []string{"Host autodl-codex", "RemoteForward 127.0.0.1:17890"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("dry-run output does not contain %q:\n%s", want, out.String())
		}
	}
}

func TestVSCodeInstallsSSHConfigAndReportsNextSteps(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.json")
	sshPath := filepath.Join(t.TempDir(), ".ssh", "config")
	cfg := config.Config{
		Version:            1,
		Target:             sshcmd.Target{User: "root", Host: "connect.example.com", Port: 14171},
		RemoteDir:          "/root/autodl-tmp",
		Plan:               route.Plan{Mode: route.ReverseSOCKS},
		UseSandboxOverride: true,
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	app := App{Out: &out, Err: &out, ConfigPath: path, SSHConfigPath: sshPath}
	if code := app.Run(context.Background(), []string{"vscode", "--alias", "autodl-codex"}); code != 0 {
		t.Fatalf("Run() code = %d, output = %s", code, out.String())
	}
	raw, err := os.ReadFile(sshPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "Host autodl-codex") {
		t.Fatalf("SSH config was not installed:\n%s", raw)
	}
	for _, want := range []string{
		"autodl-codex", "/root/autodl-tmp", "Remote-SSH",
		"codex resume", "codex-remote tunnel",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("next steps do not contain %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "danger-full-access") {
		t.Fatal("VS Code should use the installed terminal command, not recommend blanket permission flags")
	}
}

func TestEnglishHelpCanBeSelectedExplicitly(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	app := App{Out: &out, Err: &out, Getenv: func(string) string { return "" }}
	if code := app.Run(context.Background(), []string{"--lang", "en", "--help"}); code != 0 {
		t.Fatalf("Run() code = %d, output = %s", code, out.String())
	}
	for _, phrase := range []string{"interactive guide", "Usage:", "Global options:", "--lang zh|en"} {
		if !strings.Contains(out.String(), phrase) {
			t.Errorf("English help does not contain %q:\n%s", phrase, out.String())
		}
	}
}

func TestLanguageCanBeDetectedFromEnvironment(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	app := App{Out: &out, Err: &out, Getenv: func(name string) string {
		if name == "LANG" {
			return "en_GB.UTF-8"
		}
		return ""
	}}
	if code := app.Run(context.Background(), []string{"--help"}); code != 0 {
		t.Fatalf("Run() code = %d, output = %s", code, out.String())
	}
	if !strings.Contains(out.String(), "Usage:") {
		t.Fatalf("locale did not select English help:\n%s", out.String())
	}
}

func TestInvalidLanguageReturnsStructuredError(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"--json", "--lang", "fr", "status"},
		{"--json", "--lang=", "status"},
		{"--json", "--lang", "status"},
		{"--json", "--lang", "zh", "--lang", "en", "status"},
	} {
		var out bytes.Buffer
		app := App{Out: &out, Err: &out, Getenv: func(string) string { return "" }}
		if code := app.Run(context.Background(), args); code != 2 {
			t.Errorf("Run(%q) code = %d, output = %s", args, code, out.String())
		}
		if !strings.Contains(out.String(), `"invalid_language"`) {
			t.Errorf("Run(%q) output = %s", args, out.String())
		}
	}
}

func TestEnglishModeTranslatesValidationErrors(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	app := App{Out: &out, Err: &out, Getenv: func(string) string { return "" }}
	args := []string{"--lang", "en", "doctor", "--ssh-command", "not-ssh"}
	if code := app.Run(context.Background(), args); code != 2 {
		t.Fatalf("Run() code = %d, output = %s", code, out.String())
	}
	if !strings.Contains(out.String(), "Enter a command in the form") {
		t.Fatalf("validation error was not translated:\n%s", out.String())
	}
}

func TestSubcommandHelpReturnsSuccess(t *testing.T) {
	t.Parallel()

	for _, command := range []string{"doctor", "setup", "open", "vscode", "app-server", "status", "repair", "uninstall"} {
		var out bytes.Buffer
		app := App{Out: &out, Err: &out}
		if code := app.Run(context.Background(), []string{command, "--help"}); code != 0 {
			t.Errorf("%s --help code = %d, output = %s", command, code, out.String())
		}
		if !strings.Contains(out.String(), command) {
			t.Errorf("%s --help output does not mention command: %s", command, out.String())
		}
	}
}

func TestCommandsRejectUnexpectedPositionalArguments(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"--json", "doctor", " --ssh-command", "ssh root@example.com"},
		{"--json", "setup", "unexpected"},
		{"--json", "open", "unexpected"},
		{"--json", "status", "unexpected"},
	} {
		var out bytes.Buffer
		app := App{Out: &out, Err: &out}
		if code := app.Run(context.Background(), args); code != 2 {
			t.Errorf("Run(%q) code = %d, output = %s", args, code, out.String())
		}
		if !strings.Contains(out.String(), `"invalid_arguments"`) {
			t.Errorf("Run(%q) output = %s", args, out.String())
		}
	}
}

func TestUnknownCommandJSONError(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	app := App{Out: &out, Err: &out}
	if code := app.Run(context.Background(), []string{"--json", "wat"}); code != 2 {
		t.Fatalf("Run() code = %d, want 2", code)
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out.String())
	}
	if got["ok"] != false {
		t.Fatalf("JSON output = %#v", got)
	}
}

func TestStatusReadsConfig(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.json")
	cfg := config.Config{
		Version: 1,
		Target:  sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		Plan:    route.Plan{Mode: route.DirectRemote},
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	app := App{Out: &out, Err: &out, ConfigPath: path}
	if code := app.Run(context.Background(), []string{"--json", "status"}); code != 0 {
		t.Fatalf("Run() code = %d, output = %s", code, out.String())
	}
	if !strings.Contains(out.String(), `"direct-remote"`) {
		t.Fatalf("status output = %s", out.String())
	}
}

func TestJSONContractDoesNotChangeWithLanguage(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.json")
	cfg := config.Config{
		Version: 1,
		Target:  sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		Plan:    route.Plan{Mode: route.DirectRemote},
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}

	outputs := map[string]string{}
	for _, lang := range []string{"zh", "en"} {
		var out bytes.Buffer
		app := App{Out: &out, Err: &out, ConfigPath: path, Getenv: func(string) string { return "" }}
		if code := app.Run(context.Background(), []string{"--json", "--lang", lang, "status"}); code != 0 {
			t.Fatalf("%s Run() code = %d, output = %s", lang, code, out.String())
		}
		outputs[lang] = out.String()
	}
	if outputs["zh"] != outputs["en"] {
		t.Fatalf("JSON contract changed with language:\nzh=%s\nen=%s", outputs["zh"], outputs["en"])
	}
}

func TestRepairCanUpgradeUsingSavedConfiguration(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.json")
	cfg := config.Config{
		Version:   1,
		Target:    sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		RemoteDir: "/root/project", Plan: route.Plan{Mode: route.DirectRemote},
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	installer := &fakeInstaller{report: remotepkg.Report{
		CodexVersion: "codex-cli 0.174.0", RipgrepVersion: "ripgrep 14.1.1",
		Auth: "logged-in", Sandbox: "supported",
	}}
	var out bytes.Buffer
	app := App{Out: &out, Err: &out, ConfigPath: path, Installer: installer}
	if code := app.Run(context.Background(), []string{"repair", "--upgrade"}); code != 0 {
		t.Fatalf("Run() code = %d, output = %s", code, out.String())
	}
	if installer.calls != 1 || !installer.options.Upgrade || !installer.options.Login {
		t.Fatalf("installer calls/options = %d/%#v", installer.calls, installer.options)
	}
	if !strings.Contains(out.String(), "0.174.0") {
		t.Fatalf("repair output = %s", out.String())
	}
}

func TestUninstallRemovesHelperAndLocalConfigButNotCodex(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ lang, want string }{
		{"zh", "Codex 和登录凭据均保留"},
		{"en", "Codex and its login credentials were preserved"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			cfg := config.Config{
				Version: 1,
				Target:  sshcmd.Target{User: "root", Host: "example.com", Port: 22},
				Plan:    route.Plan{Mode: route.DirectRemote},
			}
			if err := config.Save(path, cfg); err != nil {
				t.Fatal(err)
			}
			installer := &fakeInstaller{}
			var out bytes.Buffer
			app := App{Out: &out, Err: &out, ConfigPath: path, Installer: installer}
			if code := app.Run(context.Background(), []string{"--lang", tc.lang, "uninstall", "--yes"}); code != 0 {
				t.Fatalf("Run() code = %d, output = %s", code, out.String())
			}
			if installer.cleanupCalls != 1 {
				t.Fatalf("Cleanup() calls = %d", installer.cleanupCalls)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("config still exists or stat failed unexpectedly: %v", err)
			}
			if !strings.Contains(out.String(), tc.want) {
				t.Fatalf("uninstall output = %s", out.String())
			}
		})
	}
}

func TestDoctorJSONRecommendsReverseSOCKSWhenLocalDirectWorks(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	app := App{
		Out: &out, Err: &out,
		Prober: fakeProber{
			remote: probe.Result{Status: 403},
			local:  map[string]probe.Result{"": {Status: 401}},
		},
		Getenv: func(string) string { return "" },
	}
	args := []string{"--json", "doctor", "--ssh-command", "ssh -p 14171 root@example.com"}
	if code := app.Run(context.Background(), args); code != 0 {
		t.Fatalf("Run() code = %d, output = %s", code, out.String())
	}
	if !strings.Contains(out.String(), `"reverse-dynamic-socks"`) {
		t.Fatalf("doctor output = %s", out.String())
	}
}

func TestDoctorJSONReportsUnavailableAsStructuredError(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	app := App{
		Out: &out, Err: &out,
		Prober: fakeProber{
			remote: probe.Result{Status: 403},
			local:  map[string]probe.Result{"": {Status: 403}},
		},
		Getenv: func(string) string { return "" },
	}
	args := []string{"--json", "doctor", "--ssh-command", "ssh root@example.com"}
	if code := app.Run(context.Background(), args); code != 1 {
		t.Fatalf("Run() code = %d, output = %s", code, out.String())
	}
	if !strings.Contains(out.String(), `"ok": false`) || !strings.Contains(out.String(), `"network_unavailable"`) {
		t.Fatalf("doctor output = %s", out.String())
	}
}

func TestDoctorTriesProxyCandidatesUntilResponsesIsReachable(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	app := App{
		Out: &out, Err: &out,
		Prober: fakeProber{
			remote: probe.Result{Status: 403},
			local: map[string]probe.Result{
				"":                        {Status: 403},
				"http://127.0.0.1:7890":   {Status: 403},
				"socks5://127.0.0.1:1080": {Status: 401},
			},
		},
		ProxyFinder: fakeProxyFinder{
			{URL: "http://127.0.0.1:7890", Source: "system proxy"},
			{URL: "socks5://127.0.0.1:1080", Source: "common port"},
		},
	}
	args := []string{"--json", "doctor", "--ssh-command", "ssh root@example.com"}
	if code := app.Run(context.Background(), args); code != 0 {
		t.Fatalf("Run() code = %d, output = %s", code, out.String())
	}
	if !strings.Contains(out.String(), `"reverse-socks-proxy"`) || !strings.Contains(out.String(), `"common port"`) {
		t.Fatalf("doctor output = %s", out.String())
	}
}

func TestSetupInteractiveSavesOnlyNonSecretConfig(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.json")
	input := strings.NewReader("ssh -p 14171 root@example.com\n/root/my-project\n")
	var out bytes.Buffer
	app := App{
		In: input, Out: &out, Err: &out, ConfigPath: path,
		Prober: fakeProber{
			remote: probe.Result{Status: 401},
			local:  map[string]probe.Result{"": {Status: 0, Error: "blocked"}},
		},
		Getenv: func(string) string { return "" },
		Installer: &fakeInstaller{report: remotepkg.Report{
			CodexVersion: "codex-cli 0.173.0", RipgrepVersion: "ripgrep 14.1.1",
			Auth: "logged-in", Sandbox: "supported",
		}},
	}
	if code := app.Run(context.Background(), []string{"setup"}); code != 0 {
		t.Fatalf("Run() code = %d, output = %s", code, out.String())
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.RemoteDir != "/root/my-project" || cfg.Plan.Mode != route.DirectRemote {
		t.Fatalf("saved config = %#v", cfg)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"password", "token", "auth.json"} {
		if strings.Contains(strings.ToLower(string(raw)), secret) {
			t.Fatalf("config contains secret-like field %q: %s", secret, raw)
		}
	}
}

func TestSetupInteractivePromptsCanBeEnglish(t *testing.T) {
	t.Parallel()

	input := strings.NewReader("ssh root@example.com\n~/workspace\n")
	var out bytes.Buffer
	app := App{
		In: input, Out: &out, Err: &out,
		Prober:      fakeProber{remote: probe.Result{Status: 401}},
		ProxyFinder: fakeProxyFinder{},
		Getenv:      func(string) string { return "" },
	}
	if code := app.Run(context.Background(), []string{"--lang", "en", "setup", "--dry-run"}); code != 0 {
		t.Fatalf("Run() code = %d, output = %s", code, out.String())
	}
	for _, phrase := range []string{
		"Paste the AutoDL SSH command",
		"Remote project directory",
		"Checking the real Responses endpoint",
		"Preview complete",
		"Recommended plan",
	} {
		if !strings.Contains(out.String(), phrase) {
			t.Errorf("English setup output does not contain %q:\n%s", phrase, out.String())
		}
	}
}

func TestSetupRequiresExplicitConfirmationForBlockedSandbox(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.json")
	input := strings.NewReader("ssh root@example.com\n/root/project\ny\n")
	installer := &fakeInstaller{report: remotepkg.Report{
		CodexVersion: "codex-cli 0.173.0", RipgrepVersion: "ripgrep 14.1.1",
		Auth: "logged-in", Sandbox: "blocked",
	}}
	var out bytes.Buffer
	app := App{
		In: input, Out: &out, Err: &out, ConfigPath: path,
		Prober:    fakeProber{remote: probe.Result{Status: 401}},
		Installer: installer, ProxyFinder: fakeProxyFinder{},
	}
	if code := app.Run(context.Background(), []string{"setup"}); code != 0 {
		t.Fatalf("Run() code = %d, output = %s", code, out.String())
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.UseSandboxOverride {
		t.Fatal("blocked sandbox confirmation was not persisted")
	}
}

func TestOpenDryRunPrintsSSHCommandWithoutExecuting(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.json")
	cfg := config.Config{
		Version:        1,
		Target:         sshcmd.Target{User: "root", Host: "example.com", Port: 14171},
		RemoteDir:      "/root/project",
		Plan:           route.Plan{Mode: route.ReverseHTTP, LocalProxy: "127.0.0.1:7890"},
		RemoteHTTPPort: 17891,
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	app := App{Out: &out, Err: &out, ConfigPath: path}
	if code := app.Run(context.Background(), []string{"open", "--dry-run"}); code != 0 {
		t.Fatalf("Run() code = %d, output = %s", code, out.String())
	}
	for _, part := range []string{"ssh", "127.0.0.1:17891:127.0.0.1:7890", "codex", "--no-daemon"} {
		if !strings.Contains(out.String(), part) {
			t.Errorf("open output does not contain %q: %s", part, out.String())
		}
	}
}

func TestAppServerDryRunPrintsProxiedRemoteCommand(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.json")
	cfg := config.Config{
		Version:   1,
		Target:    sshcmd.Target{User: "root", Host: "example.com", Port: 22},
		RemoteDir: "/root/project", Plan: route.Plan{Mode: route.ReverseSOCKS},
	}
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	app := App{Out: &out, Err: &out, ConfigPath: path}
	if code := app.Run(context.Background(), []string{"app-server", "--dry-run"}); code != 0 {
		t.Fatalf("Run() code = %d, output = %s", code, out.String())
	}
	for _, want := range []string{"codex app-server", "HTTP_PROXY", "ensure-adapter.sh"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("app-server output does not contain %q: %s", want, out.String())
		}
	}
}

func TestParseLocalProxyRejectsUnsupportedOrUnsafeURLs(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{
		"https://127.0.0.1:7890",
		"http://127.0.0.1:7890/path",
		"http://user:pass@127.0.0.1:7890",
		"http://192.168.1.2:7890",
	} {
		if _, _, ok := parseLocalProxy(raw); ok {
			t.Errorf("parseLocalProxy(%q) accepted an unsafe or unsupported URL", raw)
		}
	}
	for _, raw := range []string{"http://127.0.0.1:7890", "socks5://[::1]:7891"} {
		if _, _, ok := parseLocalProxy(raw); !ok {
			t.Errorf("parseLocalProxy(%q) rejected a supported URL", raw)
		}
	}
}

func TestSetupRejectsExplicitInvalidProxy(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	app := App{Out: &out, Err: &out}
	args := []string{
		"--json", "setup",
		"--ssh-command", "ssh root@example.com",
		"--remote-dir", "/root/project",
		"--proxy", "https://127.0.0.1:7890",
	}
	if code := app.Run(context.Background(), args); code != 2 {
		t.Fatalf("Run() code = %d, output = %s", code, out.String())
	}
	if !strings.Contains(out.String(), `"invalid_proxy"`) {
		t.Fatalf("setup output = %s", out.String())
	}
}
