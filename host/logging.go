package main

import (
	"os"
	"path/filepath"
	"runtime"
)

const logSizeCap = 256 * 1024 // bytes; truncate before appending past this

// LogPath returns the reach-dl run-log location for this OS.
func LogPath() string {
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Logs", "reach-dl", "reach-dl.log")
	}
	dir := os.Getenv("XDG_DATA_HOME")
	if dir == "" {
		dir = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(dir, "reach-dl", "reach-dl.log")
}

// AppendLog appends entry to the log at path. Best-effort: if the file exceeds
// the cap it is reset to empty before appending, keeping size bounded; any error
// is ignored, because logging must never break a download.
func AppendLog(path, entry string) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return
	}
	if fi, err := os.Stat(path); err == nil && fi.Size() > logSizeCap {
		_ = os.Truncate(path, 0)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(entry)
}
