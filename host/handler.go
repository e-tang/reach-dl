package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// Handler orchestrates a single download request. Every external interaction is
// a function field so tests can inject fakes.
type Handler struct {
	ResolvePort    func() int
	ProxyListening func(int) bool
	LookYtDlp      func() (string, error)
	TempJar        func() (string, error)
	WriteJar       func(string, []Cookie) error
	RemoveJar      func(string) error
	RunDownload    func(ytdlp string, args []string, dir string, stop <-chan struct{}, onLine func(string)) (string, string, error)
	ResolveDir     func(reqDir string) (string, error)
	Log            func(entry string)
	LogPath        func() string
	Send           func(OutMsg)
}

func (h *Handler) Handle(req Request, stop <-chan struct{}) {
	if req.URL == "" {
		h.Send(OutMsg{Type: MsgError, Code: CodeBadRequest, Detail: "no url"})
		return
	}
	port := 0
	if !req.Direct {
		port = h.ResolvePort()
		if !h.ProxyListening(port) {
			h.Send(OutMsg{Type: MsgError, Code: CodeReachOff, Detail: portMsg(port)})
			return
		}
	}
	ytdlp, err := h.LookYtDlp()
	if err != nil {
		h.Send(OutMsg{Type: MsgError, Code: CodeYtDlpMissing})
		return
	}
	dir, err := h.ResolveDir(req.Dir)
	if err != nil {
		h.Send(OutMsg{Type: MsgError, Code: CodeBadDir, Detail: err.Error()})
		return
	}
	jar, err := h.TempJar()
	if err != nil {
		h.Send(OutMsg{Type: MsgError, Code: CodeInternal, Detail: err.Error()})
		return
	}
	defer h.RemoveJar(jar)
	if err := h.WriteJar(jar, req.Cookies); err != nil {
		h.Send(OutMsg{Type: MsgError, Code: CodeInternal, Detail: err.Error()})
		return
	}
	args := BuildArgs(RunSpec{Port: port, Direct: req.Direct, Jar: jar,
		URL: req.URL, UserAgent: req.UserAgent, Continue: req.Continue})
	dest, output, err := h.RunDownload(ytdlp, args, dir, stop, func(line string) {
		select {
		case <-stop:
			return // port closed; a write would only be dropped (or SIGPIPE us)
		default:
		}
		if pct, ok := ParsePercent(line); ok {
			h.Send(OutMsg{Type: MsgProgress, Percent: pct, Line: line})
		}
	})
	select {
	case <-stop:
		// pause/cancel: the browser closed the port; nobody is listening.
		h.logRun(req.URL, ytdlp, args, output+"\n[reach-dl] interrupted (pause/cancel)", err)
		return
	default:
	}
	h.logRun(req.URL, ytdlp, args, output, err)
	if err != nil {
		h.Send(OutMsg{Type: MsgError, Code: CodeDownloadFail,
			Detail: ErrorLine(output), LogPath: h.LogPath()})
		return
	}
	if dest != "" && !filepath.IsAbs(dest) {
		dest = filepath.Join(dir, dest)
	}
	h.Send(OutMsg{Type: MsgDone, Path: dest})
}

// logRun appends one run record (command, full output, exit status) to the log.
func (h *Handler) logRun(url, ytdlp string, args []string, output string, err error) {
	status := "exit: ok"
	if err != nil {
		status = "exit: " + err.Error()
	}
	entry := fmt.Sprintf("== %s %s\n$ %s %s\n%s\n%s\n\n",
		time.Now().UTC().Format(time.RFC3339), url,
		ytdlp, strings.Join(args, " "),
		strings.TrimRight(output, "\n"), status)
	h.Log(entry)
}
