package sshcmd

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"unicode"
)

// Target is the non-secret portion of an SSH destination.
type Target struct {
	User string `json:"user"`
	Host string `json:"host"`
	Port int    `json:"port"`
}

// Parse accepts the common "ssh -p PORT USER@HOST" form without invoking a
// shell. Keeping the accepted grammar small prevents pasted shell expressions
// from becoming commands later.
func Parse(input string) (Target, error) {
	if strings.ContainsAny(input, ";|&$`()<>\\\n\r") {
		return Target{}, fmt.Errorf("SSH 指令中包含不支持的 shell 符号")
	}

	fields := strings.Fields(input)
	if len(fields) < 2 || fields[0] != "ssh" {
		return Target{}, fmt.Errorf("请输入 ssh -p 端口 用户@主机 格式的指令")
	}

	port := 22
	destination := ""
	for i := 1; i < len(fields); i++ {
		switch fields[i] {
		case "-p":
			i++
			if i >= len(fields) {
				return Target{}, fmt.Errorf("-p 后缺少端口")
			}
			parsed, err := parsePort(fields[i])
			if err != nil {
				return Target{}, err
			}
			port = parsed
		default:
			if strings.HasPrefix(fields[i], "-") || destination != "" {
				return Target{}, fmt.Errorf("首版仅支持 -p 选项和一个 用户@主机")
			}
			destination = fields[i]
		}
	}

	user, host, ok := strings.Cut(destination, "@")
	if !ok {
		return Target{}, fmt.Errorf("SSH 目标必须是有效的 用户@主机")
	}
	target := Target{User: user, Host: host, Port: port}
	if err := Validate(target); err != nil {
		return Target{}, err
	}
	return target, nil
}

// Validate protects callers that load a Target from a manually edited config.
func Validate(target Target) error {
	if !validUser(target.User) || !validHost(target.Host) {
		return fmt.Errorf("SSH 目标必须是有效的 用户@主机")
	}
	if target.Port < 1 || target.Port > 65535 {
		return fmt.Errorf("SSH 端口必须在 1 到 65535 之间")
	}
	return nil
}

func parsePort(value string) (int, error) {
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("SSH 端口必须在 1 到 65535 之间")
	}
	return port, nil
}

func validUser(value string) bool {
	if value == "" || strings.HasPrefix(value, "-") {
		return false
	}
	for _, r := range value {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("._-", r) {
			return false
		}
	}
	return true
}

func validHost(value string) bool {
	if value == "" || strings.ContainsAny(value, " /\\") {
		return false
	}
	return net.ParseIP(strings.Trim(value, "[]")) != nil || validHostname(value)
}

func validHostname(value string) bool {
	value = strings.TrimSuffix(value, ".")
	if value == "" || len(value) > 253 {
		return false
	}
	for _, label := range strings.Split(value, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' {
				return false
			}
		}
	}
	return true
}
