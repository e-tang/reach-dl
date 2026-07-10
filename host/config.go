package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// ResolvePort picks the Reach HTTP proxy port. Precedence mirrors the reach-dl
// bash wrapper: REACH_PROXY_PORT env -> config.json "http_port" -> 8082.
func ResolvePort(getenv func(string) string, configPath string) int {
	if v := strings.TrimSpace(getenv("REACH_PROXY_PORT")); v != "" {
		if p, err := strconv.Atoi(v); err == nil && p > 0 {
			return p
		}
	}
	if data, err := os.ReadFile(configPath); err == nil {
		var cfg struct {
			HTTPPort int `json:"http_port"`
		}
		if json.Unmarshal(data, &cfg) == nil && cfg.HTTPPort > 0 {
			return cfg.HTTPPort
		}
	}
	return 8082
}

// ConfigPath returns the TYO Reach config.json location for this OS.
func ConfigPath() string {
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "TYOReach", "config.json")
	}
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "TYOReach", "config.json")
}

// DownloadsDir returns the user's Downloads directory.
func DownloadsDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Downloads")
}
