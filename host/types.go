package main

// OutMsg.Type values
const (
	MsgProgress = "progress"
	MsgDone     = "done"
	MsgError    = "error"
)

// OutMsg.Code values (error messages)
const (
	CodeBadRequest   = "bad-request"
	CodeReachOff     = "reach-off"
	CodeYtDlpMissing = "yt-dlp-missing"
	CodeDownloadFail = "download-failed"
	CodeInternal     = "internal"
	CodeBadDir       = "bad-dir"
)

// Cookie is the subset of a chrome.cookies.Cookie the extension sends us.
type Cookie struct {
	Domain         string  `json:"domain"`
	Name           string  `json:"name"`
	Value          string  `json:"value"`
	Path           string  `json:"path"`
	Secure         bool    `json:"secure"`
	HostOnly       bool    `json:"hostOnly"`
	HTTPOnly       bool    `json:"httpOnly"`
	ExpirationDate float64 `json:"expirationDate"` // unix seconds; 0/absent for session cookies
	Session        bool    `json:"session"`
}

// Request is one download instruction from the extension.
type Request struct {
	URL       string   `json:"url"`
	Cookies   []Cookie `json:"cookies"`
	UserAgent string   `json:"userAgent"`
	Continue  bool     `json:"continue"` // resume a paused download's .part file
	Dir       string   `json:"dir"`      // download destination; empty -> host-side resolution
	Direct    bool     `json:"direct"`   // true -> no --proxy; download over the machine's own connection
}

// OutMsg is a status message streamed back to the extension.
type OutMsg struct {
	Type    string  `json:"type"` // "progress" | "done" | "error"
	Percent float64 `json:"percent,omitempty"`
	Line    string  `json:"line,omitempty"`
	Path    string  `json:"path,omitempty"`
	Code    string  `json:"code,omitempty"`
	Detail  string  `json:"detail,omitempty"`
	LogPath string  `json:"logPath,omitempty"`
}
