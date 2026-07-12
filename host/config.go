package main

import (
	"encoding/json"
	"fmt"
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

// ResolveDownloadDir picks where downloads land: the request's dir (the
// panel's Save-to setting) -> REACH_DL_DIR -> ~/Downloads. An invalid value
// from either explicit source is an error, never a silent fallback — a typo
// must not scatter files somewhere unexpected. The default is not validated
// (matches previous behavior). Missing directories are never created.
func ResolveDownloadDir(reqDir string, getenv func(string) string, home string) (string, error) {
	dir, source := strings.TrimSpace(reqDir), "Save-to setting"
	if dir == "" {
		dir, source = strings.TrimSpace(getenv("REACH_DL_DIR")), "REACH_DL_DIR"
	}
	if dir == "" {
		return filepath.Join(home, "Downloads"), nil
	}
	if dir == "~" || strings.HasPrefix(dir, "~/") {
		dir = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(dir, "~"), "/"))
	}
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("%s: %q is not an absolute path (use /... or ~/...)", source, dir)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("%s: %q does not exist", source, dir)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s: %q is not a directory", source, dir)
	}
	probe, err := os.CreateTemp(dir, ".reach-dl-probe-*")
	if err != nil {
		return "", fmt.Errorf("%s: %q is not writable", source, dir)
	}
	probe.Close()
	_ = os.Remove(probe.Name())
	return dir, nil
}
