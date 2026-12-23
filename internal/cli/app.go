package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Hiverwin/codex-remote/internal/config"
	"github.com/Hiverwin/codex-remote/internal/discovery"
	"github.com/Hiverwin/codex-remote/internal/probe"
	remotepkg "github.com/Hiverwin/codex-remote/internal/remote"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

const helpTextChinese = `codex-remote — 在远程 Linux/AutoDL 上使用 Codex 的交互向导

用法:
  codex-remote doctor [--ssh-command "ssh -p PORT USER@HOST" | --verify-tools]
  codex-remote setup [--proxy URL] [--dry-run]
  codex-remote open [--dry-run]
  codex-remote tunnel [--dry-run]  仅为其他远端终端保持 SSH 隧道
  codex-remote vscode [--alias NAME] [--dry-run]
  codex-remote app-server [--dry-run]
  codex-remote repair [--upgrade]
  codex-remote uninstall [--yes]
  codex-remote status

全局选项:
  --json     输出稳定的 JSON，便于脚本处理
  --lang zh|en 选择界面语言
  -h, --help 显示帮助
  -V, --version 显示版本

密码、OpenAI Token 和 Codex 登录态不会写入本工具的配置。
`

const helpTextEnglish = `codex-remote — interactive guide for using Codex on remote Linux/AutoDL hosts

Usage:
  codex-remote doctor [--ssh-command "ssh -p PORT USER@HOST" | --verify-tools]
  codex-remote setup [--proxy URL] [--dry-run]
  codex-remote open [--dry-run]
  codex-remote tunnel [--dry-run]  Keep an SSH tunnel open for other remote terminals
  codex-remote vscode [--alias NAME] [--dry-run]
  codex-remote app-server [--dry-run]
  codex-remote repair [--upgrade]
  codex-remote uninstall [--yes]
  codex-remote status

Global options:
  --json       Emit stable JSON for scripts
  --lang zh|en Select the interface language
  -h, --help   Show help
  -V, --version Show version

SSH passwords, OpenAI tokens, and Codex login state are never stored in this tool's configuration.
`

var Version = "1.0.0-rc.6"

type App struct {
	In            io.Reader
	Out           io.Writer
	Err           io.Writer
	ConfigPath    string
	SSHConfigPath string
	Prober        Prober
	Getenv        func(string) string
	Language      language
	Installer     RemoteInstaller
	ProxyFinder   ProxyFinder
	CheckPorts    func(context.Context, config.Config) error
	VerifyTools   func(context.Context, config.Config) (remotepkg.ToolCheck, error)
}

type Prober interface {
	Local(context.Context, string) probe.Result
	Remote(context.Context, sshcmd.Target) probe.Result
}

type RemoteInstaller interface {
	Bootstrap(context.Context, config.Config, remotepkg.BootstrapOptions, io.Writer) (remotepkg.Report, error)
	ConfigureTerminal(context.Context, config.Config, io.Writer) error
	Cleanup(context.Context, config.Config, io.Writer) error
}

type ProxyFinder interface {
	Candidates(context.Context) []discovery.Candidate
}

type envelope struct {
	OK      bool       `json:"ok"`
	Command string     `json:"command,omitempty"`
	Data    any        `json:"data,omitempty"`
	Error   *errorBody `json:"error,omitempty"`
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (a App) Run(ctx context.Context, args []string) int {
	jsonMode, args := takeFlag(args, "--json")
	langValue, args, err := takeValueFlag(args, "--lang")
	if err != nil {
		return a.fail(jsonMode, 2, "invalid_language", err.Error())
	}
	getenv := a.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	a.Language, err = resolveLanguage(langValue, getenv)
	if err != nil {
		return a.fail(jsonMode, 2, "invalid_language", err.Error())
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprint(a.output(), a.helpText())
		return 0
	}
	if args[0] == "--version" || args[0] == "-V" {
		fmt.Fprintln(a.output(), "codex-remote", Version)
		return 0
	}
	if len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
		fmt.Fprintf(a.output(), a.tr("%s 命令帮助\n\n%s", "%s command help\n\n%s"), args[0], a.helpText())
		return 0
	}

	switch args[0] {
	case "status":
		return a.status(args[1:], jsonMode)
	case "doctor":
		return a.doctor(ctx, args[1:], jsonMode)
	case "setup":
		return a.setup(ctx, args[1:], jsonMode)
	case "open":
		return a.open(ctx, args[1:], jsonMode)
	case "tunnel":
		return a.tunnel(ctx, args[1:], jsonMode)
	case "vscode":
		return a.vscode(args[1:], jsonMode)
	case "app-server":
		return a.appServer(ctx, args[1:], jsonMode)
	case "repair":
		return a.repair(ctx, args[1:], jsonMode)
	case "uninstall":
		return a.uninstall(ctx, args[1:], jsonMode)
	default:
		return a.fail(jsonMode, 2, "unknown_command", a.tr("未知命令: ", "Unknown command: ")+args[0])
	}
}

func (a App) helpText() string {
	return a.tr(helpTextChinese, helpTextEnglish)
}

func (a App) status(args []string, jsonMode bool) int {
	if len(args) != 0 {
		return a.fail(jsonMode, 2, "invalid_arguments", a.unexpectedArgumentsMessage(args))
	}
	cfg, err := config.Load(a.configPath())
	if err != nil {
		return a.fail(jsonMode, 1, "config_unavailable", err.Error())
	}
	if jsonMode {
		a.writeJSON(envelope{OK: true, Command: "status", Data: cfg})
	} else {
		fmt.Fprintf(a.output(), a.tr(
			"✓ SSH: %s@%s:%d\n✓ 远程目录: %s\n✓ 网络方案: %s\n",
			"✓ SSH: %s@%s:%d\n✓ Remote directory: %s\n✓ Network plan: %s\n"),
			cfg.Target.User, cfg.Target.Host, cfg.Target.Port, cfg.RemoteDir, cfg.Plan.Mode)
		a.printNetwork(cfg)
	}
	return 0
}

func (a App) unexpectedArgumentsMessage(args []string) string {
	for _, arg := range args {
		if len(arg) > 0 && arg[0] == ' ' {
			return a.tr(
				"发现以空格开头的参数；如果使用反斜杠换行，\\ 必须是行末最后一个字符",
				"Found an argument beginning with a space; when continuing a line, \\ must be the final character on the line")
		}
	}
	return a.tr("无法识别的额外参数: ", "Unrecognized extra arguments: ") + fmt.Sprint(args)
}

func (a App) fail(jsonMode bool, exit int, code, message string) int {
	message = a.localizeMessage(message)
	if jsonMode {
		a.writeJSON(envelope{OK: false, Error: &errorBody{Code: code, Message: message}})
	} else {
		fmt.Fprintln(a.errorOutput(), a.tr("错误:", "Error:"), message)
	}
	return exit
}

func (a App) writeJSON(value envelope) {
	encoder := json.NewEncoder(a.output())
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
}

func (a App) output() io.Writer {
	if a.Out != nil {
		return a.Out
	}
	return os.Stdout
}

func (a App) errorOutput() io.Writer {
	if a.Err != nil {
		return a.Err
	}
	return os.Stderr
}

func (a App) configPath() string {
	if a.ConfigPath != "" {
		return a.ConfigPath
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return filepath.Join(".", ".codex-remote.json")
	}
	return filepath.Join(dir, "codex-remote", "config.json")
}

func takeFlag(args []string, flag string) (bool, []string) {
	found := false
	kept := make([]string, 0, len(args))
	for _, arg := range args {
		if arg == flag {
			found = true
		} else {
			kept = append(kept, arg)
		}
	}
	return found, kept
}
