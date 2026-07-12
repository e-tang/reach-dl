package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
)

func portMsg(port int) string {
	return fmt.Sprintf("nothing on 127.0.0.1:%d", port)
}

func main() {
	// A progress write can hit a just-closed stdout (port disconnected);
	// without this the runtime re-raises SIGPIPE fatally and the host dies
	// before it can SIGINT the yt-dlp process group.
	signal.Ignore(syscall.SIGPIPE)

	in := bufio.NewReader(os.Stdin)
	var sendMu sync.Mutex
	send := func(m OutMsg) {
		b, err := json.Marshal(m)
		if err != nil {
			return
		}
		// The watcher's busy rejection and the handler's progress sends run on
		// different goroutines; WriteMessage does two Writes (length, payload),
		// so interleaved calls would corrupt the frame stream.
		sendMu.Lock()
		defer sendMu.Unlock()
		_ = WriteMessage(os.Stdout, b)
	}
	h := &Handler{
		ResolvePort:    func() int { return ResolvePort(os.Getenv, ConfigPath()) },
		ProxyListening: ProxyListening,
		LookYtDlp:      func() (string, error) { return exec.LookPath("yt-dlp") },
		TempJar: func() (string, error) {
			f, err := os.CreateTemp("", "reach-cookies-*.txt")
			if err != nil {
				return "", err
			}
			name := f.Name()
			f.Close()
			return name, nil
		},
		WriteJar:    WriteJar,
		RemoveJar:   os.Remove,
		RunDownload: RunDownload,
		ResolveDir: func(reqDir string) (string, error) {
			home, _ := os.UserHomeDir()
			return ResolveDownloadDir(reqDir, os.Getenv, home)
		},
		Log:     func(entry string) { AppendLog(LogPath(), entry) },
		LogPath: LogPath,
		Send:    send,
	}
	serve(in, h.Handle, send)
}
