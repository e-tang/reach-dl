package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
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
	send := func(m OutMsg) {
		b, err := json.Marshal(m)
		if err != nil {
			return
		}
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
		WriteJar:     WriteJar,
		RemoveJar:    os.Remove,
		RunDownload:  RunDownload,
		DownloadsDir: DownloadsDir,
		Log:          func(entry string) { AppendLog(LogPath(), entry) },
		LogPath:      LogPath,
		Send:         send,
	}
	serve(in, h.Handle, send)
}
