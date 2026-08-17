package main

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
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
//
// Parallel downloads run as separate host processes and can call this
// concurrently, so the stat-truncate-append sequence is wrapped in an
// advisory flock — otherwise one process's truncate can land mid-write of
// another and corrupt or drop entries. Unix-only (no Windows build target
// exists for this project today).
func AppendLog(path, entry string) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)

	if fi, err := f.Stat(); err == nil && fi.Size() > logSizeCap {
		_ = f.Truncate(0)
	}
	_, _ = f.WriteString(entry)
}
