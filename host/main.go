package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
)

func portMsg(port int) string {
	return fmt.Sprintf("nothing on 127.0.0.1:%d", port)
}

func main() {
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
	for {
		msg, err := ReadMessage(in)
		if err != nil {
			return // EOF: browser closed the pipe
		}
		var req Request
		if err := json.Unmarshal(msg, &req); err != nil {
			send(OutMsg{Type: MsgError, Code: CodeBadRequest, Detail: err.Error()})
			continue
		}
		h.Handle(req, nil)
	}
}
