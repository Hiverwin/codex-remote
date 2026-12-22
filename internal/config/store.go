package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Hiverwin/codex-remote/internal/route"
	"github.com/Hiverwin/codex-remote/internal/sshcmd"
)

const (
	DefaultHTTPPort  = 17891
	DefaultSOCKSPort = 17890
)

type Config struct {
	Version            int           `json:"version"`
	Target             sshcmd.Target `json:"target"`
	RemoteDir          string        `json:"remote_dir"`
	Plan               route.Plan    `json:"plan"`
	RemoteHTTPPort     int           `json:"remote_http_port,omitempty"`
	RemoteSOCKSPort    int           `json:"remote_socks_port,omitempty"`
	UseSandboxOverride bool          `json:"use_sandbox_override,omitempty"`
}

func Save(path string, cfg Config) error {
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("编码配置: %w", err)
	}
	raw = append(raw, '\n')

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("创建配置目录: %w", err)
	}
	temp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时配置: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)

	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return fmt.Errorf("设置配置权限: %w", err)
	}
	if _, err := temp.Write(raw); err != nil {
		temp.Close()
		return fmt.Errorf("写入配置: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("关闭配置: %w", err)
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("替换配置: %w", err)
	}
	return nil
}

func Load(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("读取配置: %w", err)
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, fmt.Errorf("解析配置: %w", err)
	}
	return cfg, nil
}

// HTTPPort and SOCKSPort are remote loopback listeners. The local endpoint
// comes exclusively from Plan.LocalProxy and may be absent.
func (c Config) HTTPPort() int {
	if c.RemoteHTTPPort == 0 {
		return DefaultHTTPPort
	}
	return c.RemoteHTTPPort
}
func (c Config) SOCKSPort() int {
	if c.RemoteSOCKSPort == 0 {
		return DefaultSOCKSPort
	}
	return c.RemoteSOCKSPort
}
