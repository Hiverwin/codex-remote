package remotepath

import (
	"fmt"
	"strings"
)

func ShellExpression(path string) (string, error) {
	switch {
	case path == "~":
		return `"$HOME"`, nil
	case strings.HasPrefix(path, "~/"):
		return `"$HOME"/` + quote(path[2:]), nil
	case strings.HasPrefix(path, "/"):
		return quote(path), nil
	default:
		return "", fmt.Errorf("远程目录必须是绝对路径或以 ~/ 开头")
	}
}

func quote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}
