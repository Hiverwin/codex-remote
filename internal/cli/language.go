package cli

import (
	"fmt"
	"strings"
)

type language string

const (
	languageChinese language = "zh"
	languageEnglish language = "en"
)

func resolveLanguage(explicit string, getenv func(string) string) (language, error) {
	if explicit != "" {
		switch strings.ToLower(explicit) {
		case "zh":
			return languageChinese, nil
		case "en":
			return languageEnglish, nil
		default:
			return languageChinese, fmt.Errorf("language must be zh or en")
		}
	}
	if getenv == nil {
		return languageChinese, nil
	}
	if configured := strings.TrimSpace(getenv("CODEX_REMOTE_LANG")); configured != "" {
		return resolveLanguage(configured, nil)
	}
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		locale := strings.ToLower(strings.TrimSpace(getenv(name)))
		switch {
		case strings.HasPrefix(locale, "zh"):
			return languageChinese, nil
		case strings.HasPrefix(locale, "en"):
			return languageEnglish, nil
		}
	}
	return languageChinese, nil
}

func takeValueFlag(args []string, flag string) (string, []string, error) {
	value := ""
	found := false
	kept := make([]string, 0, len(args))
	for index := 0; index < len(args); index++ {
		arg := args[index]
		if strings.HasPrefix(arg, flag+"=") {
			if found {
				return "", nil, fmt.Errorf("%s may only be provided once", flag)
			}
			found = true
			value = strings.TrimPrefix(arg, flag+"=")
			if value == "" {
				return "", nil, fmt.Errorf("%s requires zh or en", flag)
			}
			continue
		}
		if arg == flag {
			if found {
				return "", nil, fmt.Errorf("%s may only be provided once", flag)
			}
			found = true
			index++
			if index >= len(args) || strings.HasPrefix(args[index], "-") {
				return "", nil, fmt.Errorf("%s requires zh or en", flag)
			}
			value = args[index]
			continue
		}
		kept = append(kept, arg)
	}
	return value, kept, nil
}

func (a App) tr(chinese, english string) string {
	if a.Language == languageEnglish {
		return english
	}
	return chinese
}

var englishErrorReplacer = strings.NewReplacer(
	"SSH 指令中包含不支持的 shell 符号", "SSH command contains unsupported shell characters",
	"请输入 ssh -p 端口 用户@主机 格式的指令", "Enter a command in the form: ssh -p PORT USER@HOST",
	"-p 后缺少端口", "-p requires a port",
	"首版仅支持 -p 选项和一个 用户@主机", "Only -p and one USER@HOST destination are supported",
	"SSH 目标必须是有效的 用户@主机", "SSH destination must be a valid USER@HOST",
	"SSH 端口必须在 1 到 65535 之间", "SSH port must be between 1 and 65535",
	"远程目录必须是绝对路径或以 ~/ 开头", "Remote directory must be absolute or begin with ~/",
	"远端代理端口必须在 1 到 65535 之间", "Remote proxy port must be between 1 and 65535",
	"远端命令不能为空", "Remote command cannot be empty",
	"当前没有可用的网络方案，请先运行 setup", "No network plan is available; run setup first",
	"代理地址必须是 主机:端口", "Proxy address must be HOST:PORT",
	"为避免暴露局域网服务，代理地址必须绑定在本机回环地址", "Proxy address must use local loopback to avoid exposing LAN services",
	"代理端口无效", "Proxy port is invalid",
	"无法解析 HTTP 状态码", "Could not parse HTTP status code",
	"编码配置", "encode configuration",
	"创建配置目录", "create configuration directory",
	"创建临时配置", "create temporary configuration",
	"设置配置权限", "set configuration permissions",
	"写入配置", "write configuration",
	"关闭配置", "close configuration",
	"替换配置", "replace configuration",
	"读取配置", "read configuration",
	"解析配置", "parse configuration",
	"远端安装完成但结果无法确认", "remote installation completed but its result could not be verified",
	"远端安装失败", "remote installation failed",
	"远端清理失败", "remote cleanup failed",
	"结果字段不完整", "result fields are incomplete",
	"未找到结果标记", "result marker was not found",
)

func (a App) localizeMessage(message string) string {
	if a.Language == languageEnglish {
		return englishErrorReplacer.Replace(message)
	}
	return message
}
