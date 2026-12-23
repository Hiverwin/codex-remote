package remote

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

// Run the real generated installer against a fake Codex in an isolated home.
// No network, device login, or access to the developer's shell profiles.
func installTerminal(t *testing.T, home string, cfg config.Config) {
	t.Helper()
	bin := filepath.Join(home, ".local/bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"codex-code-mode-host", "codex-exec-server", "rg"} {
		writeExecutable(t, filepath.Join(bin, tool), "#!/bin/sh\nexit 0\n")
	}
	writeExecutable(t, filepath.Join(bin, "codex"), `#!/bin/sh
case "$*" in
    --version) echo codex-cli 0.179.0 ;;
    "login status") echo signed-in ;;
    *) printf '%s\n' "$PWD" "${HTTPS_PROXY:-none}" "$@"; exit "${FAKE_EXIT:-0}" ;;
esac
`)
	script, err := BootstrapScript(cfg, BootstrapOptions{})
	if err != nil {
		t.Fatal(err)
	}
	script = strings.ReplaceAll(script, `Path("/proc")`, `Path.home() / "proc"`)
	cmd := exec.Command("/bin/sh", "-s")
	cmd.Stdin = strings.NewReader(script)
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("bootstrap: %v\n%s", err, out)
	}
}

func terminalRun(t *testing.T, home, shell, script string, exit int, extra ...string) string {
	t.Helper()
	cmd := exec.Command(shell, "-ic", script)
	cmd.Dir = home
	cmd.Env = append([]string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "TERM=dumb", "ZDOTDIR=" + home}, extra...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != exit {
		t.Fatalf("terminal: %v, stdout %s, stderr %s", err, out, stderr.String())
	}
	return strings.TrimSuffix(string(out), "\n")
}

func TestTerminalCodex(t *testing.T) {
	t.Parallel()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(home, "a project 'quoted'")
	cfg := config.Config{RemoteDir: project, Plan: route.Plan{Mode: route.DirectRemote}}
	installTerminal(t, home, cfg)
	for _, shell := range []string{"bash", "zsh"} {
		if _, err := exec.LookPath(shell); err != nil {
			continue
		}
		for _, tc := range []struct{ command, want string }{
			{"codex", project + "\nnone\n--no-daemon"},
			{"codex resume --last", project + "\nnone\n--no-daemon\nresume\n--last"},
			{`codex resume 'session name' 'a $(touch bad) *@'`, project + "\nnone\n--no-daemon\nresume\nsession name\na $(touch bad) *@"},
			{"codex --version", "codex-cli 0.179.0"},
			{"codex login status", "signed-in"},
			{"codex exec foo", home + "\nnone\nexec\nfoo"},
			{"codex app-server", home + "\nnone\napp-server"},
			{"codex; pwd", project + "\nnone\n--no-daemon\n" + home},
		} {
			if got := terminalRun(t, home, shell, tc.command, 0); got != tc.want {
				t.Errorf("%s %q: got %q, want %q", shell, tc.command, got, tc.want)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(home, "bad")); !os.IsNotExist(err) {
		t.Fatal("prompt executed")
	}
}

func TestTerminalCompatibilityIsScoped(t *testing.T) {
	t.Parallel()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(home, "project")
	cfg := config.Config{RemoteDir: "~/project", Plan: route.Plan{Mode: route.DirectRemote}, UseSandboxOverride: true}
	installTerminal(t, home, cfg)
	if err := os.Mkdir(filepath.Join(project, "sub"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(home, "project-other"), 0700); err != nil {
		t.Fatal(err)
	}
	const flags = "--no-daemon\n--sandbox\ndanger-full-access\n--ask-for-approval\non-request"
	for _, tc := range []struct{ command, want string }{
		{"codex", project + "\nnone\n" + flags},
		{"cd project/sub && codex resume my-id", project + "/sub\nnone\n" + flags + "\nresume\nmy-id"},
		{"cd project-other && codex", home + "/project-other\nnone\n--no-daemon"},
		{"codex resume --sandbox=read-only", project + "\nnone\n--no-daemon\nresume\n--sandbox=read-only"},
		{"codex resume -a never", project + "\nnone\n--no-daemon\nresume\n-a\nnever"},
		{"codex resume -C /tmp", home + "\nnone\n--no-daemon\nresume\n-C\n/tmp"},
		{"codex resume --no-daemon --sandbox read-only", project + "\nnone\nresume\n--no-daemon\n--sandbox\nread-only"},
		{"codex resume --all", project + "\nnone\n--no-daemon\nresume\n--all"},
		{"codex resume --future-option", project + "\nnone\n--no-daemon\nresume\n--future-option"},
		{"codex fork", home + "\nnone\nfork"},
		{"codex exec test", home + "\nnone\nexec\ntest"},
	} {
		if got := terminalRun(t, home, "bash", tc.command, 0); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.command, got, tc.want)
		}
	}
	terminalRun(t, home, "bash", "codex resume --last", 37, "FAKE_EXIT=37")
	cfg.UseSandboxOverride = false
	installTerminal(t, home, cfg)
	if got := terminalRun(t, home, "bash", "codex", 0); strings.Contains(got, "danger-full-access") {
		t.Fatal("stale consent")
	}
}

func TestTerminalChecksTunnelOnEachInvocation(t *testing.T) {
	t.Parallel()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{RemoteDir: "~/work", Plan: route.Plan{Mode: route.ReverseHTTP}, RemoteHTTPPort: 18891}
	installTerminal(t, home, cfg)
	for _, name := range []string{"proc/net", "proc/12/fd"} {
		if err := os.MkdirAll(filepath.Join(home, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("socket:[42]", filepath.Join(home, "proc/12/fd/3")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/usr/sbin/sshd-session", filepath.Join(home, "proc/12/exe")); err != nil {
		t.Fatal(err)
	}
	// Simulate a tunnel starting after the shell opens, then disappearing.
	const script = `
codex --version || exit 2
codex login status || exit 3
codex features list >/dev/null || exit 9
codex sandbox --help >/dev/null || exit 10
if codex resume --last 2> offline; then exit 4; fi
grep -q 'codex-remote tunnel' offline || exit 5
printf 'header\n  0: 0100007F:49CB 00000000:0000 0A 0:0 0:0 0 0 0 42\n' > proc/net/tcp
codex resume --last || exit 6
echo "$HTTPS_PROXY"
echo header > proc/net/tcp
if codex 2> offline; then exit 7; fi
grep -q 'codex-remote tunnel' offline || exit 8
`
	want := "codex-cli 0.179.0\nsigned-in\n" + home + "/work\nhttp://127.0.0.1:18891\n--no-daemon\nresume\n--last\noriginal"
	if got := terminalRun(t, home, "bash", script, 0, "HTTPS_PROXY=original"); got != want {
		t.Fatalf("unexpected terminal output: %q, want %q", got, want)
	}
}

// On Ubuntu /bin/sh is dash, including when the user logs in with Bash.
// Exercise strict mode explicitly on other platforms that also ship dash.
func TestDashMissingTunnelDoesNotExitShell(t *testing.T) {
	t.Parallel()
	dash, err := exec.LookPath("dash")
	if err != nil {
		t.Skip("dash unavailable")
	}
	home := t.TempDir()
	installTerminal(t, home, config.Config{RemoteDir: "~/work", Plan: route.Plan{Mode: route.ReverseHTTP}})
	cmd := exec.Command(dash, "-ic", `set -eu
data="$HOME/.local/share/codex-remote"
. "$data/env.sh"
printf '%s\n' "$HTTPS_PROXY"
if "$0" "$data/terminal.sh" resume; then exit 9; fi
echo shell-alive`)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "TERM_PROGRAM=vscode", "HTTPS_PROXY=original"}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil || string(out) != "original\nshell-alive\n" ||
		!strings.Contains(stderr.String(), "Reconnect VS Code") || !strings.Contains(stderr.String(), "codex-remote tunnel") {
		t.Fatalf("missing tunnel: %v, stdout %q, stderr %q", err, out, stderr.String())
	}
}

func TestTerminalPreservesProfilesAndCustomCommands(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	profile := filepath.Join(home, ".bash_profile")
	custom := "codex() { echo personal; }\n"
	for _, path := range []string{profile, filepath.Join(home, ".bashrc"), filepath.Join(home, ".zshrc")} {
		if err := os.WriteFile(path, []byte(custom), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Config{RemoteDir: "~/work", Plan: route.Plan{Mode: route.DirectRemote}}
	installTerminal(t, home, cfg)
	installTerminal(t, home, cfg)
	for _, shell := range []string{"bash", "zsh"} {
		if _, err := exec.LookPath(shell); err != nil {
			continue
		}
		if got := terminalRun(t, home, shell, "codex", 0); got != "personal" {
			t.Errorf("overrode %s function: %q", shell, got)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".profile")); !os.IsNotExist(err) {
		t.Fatal("unexpected login profile created")
	}
	current, err := os.ReadFile(profile)
	if err != nil || !strings.HasPrefix(string(current), custom) || bytes.Count(current, []byte("# >>> codex-remote environment >>>")) != 1 {
		t.Fatalf("profile changed unexpectedly: %q, %v", current, err)
	}
	backups, err := filepath.Glob(profile + ".bak.*")
	if err != nil || len(backups) != 1 {
		t.Fatalf("unexpected profile backups: %v, %v", backups, err)
	}
	if raw, err := os.ReadFile(backups[0]); err != nil || string(raw) != custom {
		t.Fatal("lost original profile")
	}
}

func TestTerminalProjectCannotEndHeredoc(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	cfg := config.Config{RemoteDir: "~/line\nCODEX_REMOTE_TERMINAL\ntouch \"$HOME/unsafe\"\n# 'test'", Plan: route.Plan{Mode: route.DirectRemote}}
	installTerminal(t, home, cfg)
	if _, err := os.Stat(filepath.Join(home, "unsafe")); !os.IsNotExist(err) {
		t.Fatal("project path executed")
	}
	if got := terminalRun(t, home, "bash", "codex", 0); !strings.HasSuffix(got, "\nnone\n--no-daemon") {
		t.Fatal(got)
	}
}

func TestTerminalConsentUpdatesOnlyLauncher(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	cfg := config.Config{RemoteDir: "~/my 'project'", Plan: route.Plan{Mode: route.DirectRemote},
		Target: sshcmd.Target{User: "user", Host: "example.com", Port: 22}}
	installTerminal(t, home, cfg)
	cfg.UseSandboxOverride = true
	runner := &fakeScriptRunner{}
	if err := (Installer{Runner: runner}).ConfigureTerminal(context.Background(), cfg, io.Discard); err != nil {
		t.Fatal(err)
	}
	args := strings.Join(runner.args, " ")
	if runner.name != "ssh" || strings.Contains(args, "-R ") || !strings.Contains(args, "ClearAllForwardings=yes") ||
		strings.Contains(runner.script, "codex login") || strings.Contains(runner.script, ".bashrc") {
		t.Fatalf("expected a single launcher update, got %v", runner.args)
	}
	cmd := exec.Command("/bin/sh", "-s")
	cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
	cmd.Stdin = strings.NewReader(runner.script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sync: %v %s", err, out)
	}
	if got := terminalRun(t, home, "bash", "codex resume --last", 0); !strings.Contains(got, "--sandbox\ndanger-full-access\n--ask-for-approval\non-request\nresume\n--last") {
		t.Fatalf("new permissions missing: %q", got)
	}
}
