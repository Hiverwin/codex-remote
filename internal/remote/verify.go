package remote

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/launch"
)

type ToolCheck struct {
	Shell         bool `json:"shell"`
	DirectoryRead bool `json:"directory_read"`
	TempFileRW    bool `json:"temp_file_rw"`
}

// The model gets a fixed command in an isolated working directory. Only
// challenge markers, never the project listing, should reach its tool output.
const checkCommand = `cat .shell; if ls -A -- "$(cat .project)" >/dev/null 2>&1; then cat .directory; fi; if cat .input > .answer; then cat .answer; fi`

const checkScript = `set -eu
umask 077
work=$(mktemp -d /tmp/codex-remote-check.XXXXXXXXXX)
cleanup() {
  rm -f -- "$work/.project" "$work/.shell" "$work/.directory" "$work/.input" "$work/.answer"
  rmdir -- "$work"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
printf '%s' "$PWD" > "$work/.project"
cd -- "$work"
unset OLDPWD
echo shell-{{NONCE}} > .shell
echo directory-{{NONCE}} > .directory
echo rw-{{NONCE}} > .input
set -- codex exec --ephemeral --skip-git-repo-check --json --sandbox {{SANDBOX}} 'Perform this diagnostic by running exactly the following single shell command once, then stop. Do not inspect any other files, modify the command, use other tools, or repeat its output.
` + checkCommand + `'
if command -v timeout >/dev/null 2>&1; then set -- timeout -k 5 120 "$@"; fi
"$@" </dev/null
if [ -f .answer ] && [ ! -L .answer ] && cmp -s .input .answer; then
  printf '\nverified-{{NONCE}}\n'
fi
`

// VerifyTools spends a real Codex turn. Call only for an explicit diagnostic.
func VerifyTools(ctx context.Context, cfg config.Config) (ToolCheck, error) {
	args, err := launch.BuildVerifySSHArgs(cfg)
	if err != nil {
		return ToolCheck{}, err
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return ToolCheck{}, err
	}
	nonce := hex.EncodeToString(random[:])
	sandbox := "workspace-write"
	if cfg.UseSandboxOverride {
		sandbox = "danger-full-access"
	}
	script := strings.NewReplacer("{{NONCE}}", nonce, "{{SANDBOX}}", sandbox).Replace(checkScript)
	ctx, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.Stdin = strings.NewReader(script)
	// No stderr or raw event data is forwarded to the user's console.
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return ToolCheck{}, err
	}
	if err := cmd.Start(); err != nil {
		return ToolCheck{}, err
	}
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 65536), 1024*1024)
	check, complete := readToolEvents(scanner, nonce)
	if scanner.Err() != nil {
		_ = stdout.Close()
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return ToolCheck{}, ctx.Err()
	}
	if err != nil {
		return ToolCheck{}, fmt.Errorf("remote Codex tool check failed: %w", err)
	}
	if scanner.Err() != nil || !complete || !check.Shell || !check.DirectoryRead || !check.TempFileRW {
		return check, errors.New("Codex did not complete all tool checks")
	}
	return check, nil
}

func readToolEvents(scanner *bufio.Scanner, nonce string) (ToolCheck, bool) {
	var result ToolCheck
	var matched, complete bool
	for scanner.Scan() {
		if scanner.Text() == "verified-"+nonce {
			matched = true
			continue
		}
		var event struct {
			Type string `json:"type"`
			Item struct {
				Type     string `json:"type"`
				Status   string `json:"status"`
				ExitCode *int   `json:"exit_code"`
				Command  string `json:"command"`
				Output   string `json:"aggregated_output"`
			} `json:"item"`
		}
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			continue
		}
		if event.Type == "turn.completed" {
			complete = true
		}
		item := event.Item
		if event.Type != "item.completed" || item.Type != "command_execution" ||
			item.Status != "completed" || item.ExitCode == nil || *item.ExitCode != 0 ||
			!strings.Contains(item.Command, checkCommand) {
			continue
		}
		for _, field := range strings.Fields(item.Output) {
			switch field {
			case "shell-" + nonce:
				result.Shell = true
			case "directory-" + nonce:
				result.DirectoryRead = true
			case "rw-" + nonce:
				result.TempFileRW = true
			}
		}
	}
	result.TempFileRW = result.TempFileRW && matched
	return result, complete
}
