package main

// Handler orchestrates a single download request. Every external interaction is
// a function field so tests can inject fakes.
type Handler struct {
	ResolvePort    func() int
	ProxyListening func(int) bool
	LookYtDlp      func() (string, error)
	TempJar        func() (string, error)
	WriteJar       func(string, []Cookie) error
	RemoveJar      func(string) error
	RunDownload    func(ytdlp string, args []string, dir string, onLine func(string)) (string, error)
	DownloadsDir   func() string
	Send           func(OutMsg)
}

func (h *Handler) Handle(req Request) {
	if req.URL == "" {
		h.Send(OutMsg{Type: MsgError, Code: CodeBadRequest, Detail: "no url"})
		return
	}
	port := h.ResolvePort()
	if !h.ProxyListening(port) {
		h.Send(OutMsg{Type: MsgError, Code: CodeReachOff,
			Detail: portMsg(port)})
		return
	}
	ytdlp, err := h.LookYtDlp()
	if err != nil {
		h.Send(OutMsg{Type: MsgError, Code: CodeYtDlpMissing})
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
	args := BuildArgs(port, jar, req.URL)
	path, err := h.RunDownload(ytdlp, args, h.DownloadsDir(), func(line string) {
		if pct, ok := ParsePercent(line); ok {
			h.Send(OutMsg{Type: MsgProgress, Percent: pct, Line: line})
		}
	})
	if err != nil {
		h.Send(OutMsg{Type: MsgError, Code: CodeDownloadFail, Detail: err.Error()})
		return
	}
	h.Send(OutMsg{Type: MsgDone, Path: path})
}
