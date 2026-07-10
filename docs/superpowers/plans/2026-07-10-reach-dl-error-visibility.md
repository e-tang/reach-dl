# reach-dl error visibility & reliability pass — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make reach-dl download failures legible — surface `yt-dlp`'s real `ERROR:` line (not a misleading tail), write a full run log, teleport the browser User-Agent to fix Cloudflare `403`s, and hint to update `yt-dlp` on HTTP failures.

**Architecture:** No new processes. The extension adds `userAgent` to its existing `{url, cookies}` message; the Go host passes `--user-agent`, writes each run to a capped log file, and returns `yt-dlp`'s canonical `ERROR:` line plus the log path on failure. Wire contract change is additive and backward-compatible.

**Tech Stack:** Go 1.21+ (host), Chromium MV3 / vanilla JS (extension). Branch `feat/error-visibility` off `main`.

**Spec:** `docs/superpowers/specs/2026-07-10-reach-dl-error-visibility-design.md`

---

## File structure

| Path | Change |
| --- | --- |
| `host/types.go` | Add `Request.UserAgent`, `OutMsg.LogPath`. |
| `host/logging.go` | **New.** `LogPath()` + best-effort capped `AppendLog()`. |
| `host/logging_test.go` | **New.** Tests for append / truncate / best-effort. |
| `host/runner.go` | `BuildArgs` gains `userAgent`; `RunDownload` returns full output; `tail`→`ErrorLine`. |
| `host/runner_test.go` | Update `BuildArgs` tests; replace `tail` tests with `ErrorLine`. |
| `host/handler.go` | Wire `userAgent`, new `RunDownload` sig, `Log`/`LogPath` fields, run logging, `ErrorLine` detail. |
| `host/handler_test.go` | Update fake to new sigs; add logging + error-line assertions. |
| `host/main.go` | Wire `Log`/`LogPath` deps; new `RunDownload`. |
| `ext/background.js` | Send `userAgent`; enrich failure notification (hint + log path). |
| `README.md` | Troubleshooting: log file, `yt-dlp -U`, UA teleport. |

## Wire contract (additive)

Request gains optional `userAgent`; `OutMsg` gains optional `logPath` (set on `error`). Absent `userAgent` → host behaves exactly as today.

---

## Task 1: Add wire-contract fields

**Files:** Modify `host/types.go`

- [ ] **Step 1: Add the two fields**

In `host/types.go`, add `UserAgent` to `Request`:
```go
// Request is one download instruction from the extension.
type Request struct {
	URL       string   `json:"url"`
	Cookies   []Cookie `json:"cookies"`
	UserAgent string   `json:"userAgent"`
}
```
and `LogPath` to `OutMsg` (after `Detail`):
```go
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
```

- [ ] **Step 2: Verify it builds**

Run: `cd host && go vet ./...`
Expected: clean (no output).

- [ ] **Step 3: Commit**

```bash
git add host/types.go
git commit -m "feat(host): add Request.UserAgent and OutMsg.LogPath wire fields"
```

---

## Task 2: Run log (logging.go)

**Files:** Create `host/logging.go`, `host/logging_test.go`

- [ ] **Step 1: Write the failing test**

Create `host/logging_test.go`:
```go
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppendLogWritesAndAppends(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "reach-dl.log")
	AppendLog(path, "first\n")
	AppendLog(path, "second\n")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(data) != "first\nsecond\n" {
		t.Fatalf("got %q", data)
	}
}

func TestAppendLogTruncatesWhenOverCap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reach-dl.log")
	// Pre-fill past the cap.
	if err := os.WriteFile(path, []byte(strings.Repeat("x", logSizeCap+10)), 0600); err != nil {
		t.Fatal(err)
	}
	AppendLog(path, "fresh\n")
	data, _ := os.ReadFile(path)
	if string(data) != "fresh\n" {
		t.Fatalf("expected truncation to just the new entry, got %d bytes", len(data))
	}
}

func TestAppendLogBestEffortDoesNotPanicOnBadPath(t *testing.T) {
	// A regular file used as a parent dir makes MkdirAll fail; must be ignored.
	base := t.TempDir()
	blocker := filepath.Join(base, "afile")
	if err := os.WriteFile(blocker, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	AppendLog(filepath.Join(blocker, "reach-dl.log"), "nope\n") // must not panic or error out
}

func TestLogPathNonEmpty(t *testing.T) {
	if LogPath() == "" {
		t.Fatal("LogPath returned empty")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd host && go test -run 'TestAppendLog|TestLogPath' -v ./...`
Expected: FAIL — `undefined: AppendLog` / `undefined: logSizeCap` / `undefined: LogPath`.

- [ ] **Step 3: Write the implementation**

Create `host/logging.go`:
```go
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

// AppendLog appends entry to the log at path. Best-effort: if the file already
// exceeds the size cap it is truncated first (bounded history); any error is
// ignored, because logging must never break a download.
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
```

- [ ] **Step 4: Run test to verify it passes**

Run: `cd host && go test -run 'TestAppendLog|TestLogPath' -v ./...`
Expected: PASS (4 tests).

- [ ] **Step 5: Commit**

```bash
git add host/logging.go host/logging_test.go
git commit -m "feat(host): best-effort capped run log (LogPath + AppendLog)"
```

---

## Task 3: Host wiring — UA arg, ErrorLine, full output, run logging

This task changes the `BuildArgs` and `RunDownload` signatures, which are called from `handler.go`/`main.go`, so all four `.go` files and both test files change together to keep the package compiling and tests green at the single commit.

**Files:** Modify `host/runner.go`, `host/handler.go`, `host/main.go`, `host/runner_test.go`, `host/handler_test.go`

- [ ] **Step 1: Update the tests first (they will fail to compile/pass)**

Replace the `TestBuildArgs` and the two `tail` tests in `host/runner_test.go`. The full new `host/runner_test.go`:
```go
package main

import (
	"reflect"
	"testing"
)

func TestBuildArgsNoUserAgent(t *testing.T) {
	got := BuildArgs(8082, "/tmp/j.txt", "https://v/watch?v=1", "")
	want := []string{
		"--proxy", "http://127.0.0.1:8082",
		"--cookies", "/tmp/j.txt",
		"--newline",
		"https://v/watch?v=1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestBuildArgsWithUserAgent(t *testing.T) {
	got := BuildArgs(8082, "/tmp/j.txt", "https://v/1", "Mozilla/5.0 (X11)")
	want := []string{
		"--proxy", "http://127.0.0.1:8082",
		"--cookies", "/tmp/j.txt",
		"--newline",
		"--user-agent", "Mozilla/5.0 (X11)",
		"https://v/1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestParsePercentExtractsDownloadPercent(t *testing.T) {
	pct, ok := ParsePercent("[download]  42.3% of 20.10MiB at 1.00MiB/s ETA 00:12")
	if !ok || pct != 42.3 {
		t.Fatalf("got %v,%v want 42.3,true", pct, ok)
	}
}

func TestParsePercentNoPercentLine(t *testing.T) {
	if _, ok := ParsePercent("[info] Downloading webpage"); ok {
		t.Fatal("expected ok=false on non-progress line")
	}
}

func TestParsePercentHundred(t *testing.T) {
	pct, ok := ParsePercent("[download] 100% of 20.10MiB in 00:03")
	if !ok || pct != 100 {
		t.Fatalf("got %v,%v want 100,true", pct, ok)
	}
}

func TestErrorLinePrefersLastErrorPrefixedLine(t *testing.T) {
	s := "[info] start\nERROR: unable to download webpage: HTTP Error 403: Forbidden\n[download] closing file"
	if got := ErrorLine(s); got != "ERROR: unable to download webpage: HTTP Error 403: Forbidden" {
		t.Fatalf("got %q", got)
	}
}

func TestErrorLineReturnsLastOfMultipleErrors(t *testing.T) {
	s := "ERROR: first\nnoise\nERROR: second"
	if got := ErrorLine(s); got != "ERROR: second" {
		t.Fatalf("got %q", got)
	}
}

func TestErrorLineFallsBackToLastNonEmpty(t *testing.T) {
	s := "line one\nlast line\n\n"
	if got := ErrorLine(s); got != "last line" {
		t.Fatalf("got %q", got)
	}
}

func TestErrorLineEmptyFallback(t *testing.T) {
	if got := ErrorLine("   \n\n"); got != "yt-dlp failed" {
		t.Fatalf("got %q", got)
	}
}
```

- [ ] **Step 2: Update `host/runner.go`**

Full new `host/runner.go`:
```go
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

var percentRe = regexp.MustCompile(`\[download\]\s+([0-9]+(?:\.[0-9]+)?)%`)
var destRe = regexp.MustCompile(`^\[download\] Destination: (.+)$`)
var mergeRe = regexp.MustCompile(`^\[Merger\] Merging formats into "(.+)"$`)

// BuildArgs builds the yt-dlp argument list for a proxied, cookie-authenticated
// download. --newline makes progress emit one line per update (parseable). A
// non-empty userAgent is passed as --user-agent so cookies bound to the
// browser's UA (e.g. Cloudflare cf_clearance) stay valid.
func BuildArgs(port int, jar, url, userAgent string) []string {
	args := []string{
		"--proxy", fmt.Sprintf("http://127.0.0.1:%d", port),
		"--cookies", jar,
		"--newline",
	}
	if userAgent != "" {
		args = append(args, "--user-agent", userAgent)
	}
	return append(args, url)
}

// ParsePercent pulls the download percentage out of a yt-dlp progress line.
func ParsePercent(line string) (float64, bool) {
	m := percentRe.FindStringSubmatch(line)
	if m == nil {
		return 0, false
	}
	f, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	return f, true
}

// RunDownload executes yt-dlp in dir, calling onLine for each stdout line. It
// returns the best-guess output file path, the full combined stdout+stderr
// (for logging), and yt-dlp's exit error (nil on success).
func RunDownload(ytdlp string, args []string, dir string, onLine func(string)) (string, string, error) {
	cmd := exec.Command(ytdlp, args...)
	cmd.Dir = dir
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return "", "", err
	}
	var dest string
	var stdoutBuf strings.Builder
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		stdoutBuf.WriteString(line)
		stdoutBuf.WriteByte('\n')
		if m := destRe.FindStringSubmatch(line); m != nil {
			dest = m[1]
		}
		if m := mergeRe.FindStringSubmatch(line); m != nil {
			dest = m[1]
		}
		onLine(line)
	}
	output := stdoutBuf.String() + stderr.String()
	return dest, output, cmd.Wait()
}

// ErrorLine returns the most relevant single-line error from yt-dlp output:
// the last line beginning with "ERROR:" (yt-dlp's canonical error, e.g. a 403),
// else the last non-empty line, else a generic fallback. The full output is
// kept in the run log; this is only what we surface to the user.
func ErrorLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "ERROR:") {
			return strings.TrimSpace(lines[i])
		}
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			return strings.TrimSpace(lines[i])
		}
	}
	return "yt-dlp failed"
}
```

- [ ] **Step 3: Update `host/handler.go`**

Full new `host/handler.go`:
```go
package main

import (
	"fmt"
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
	RunDownload    func(ytdlp string, args []string, dir string, onLine func(string)) (string, string, error)
	DownloadsDir   func() string
	Log            func(entry string)
	LogPath        func() string
	Send           func(OutMsg)
}

func (h *Handler) Handle(req Request) {
	if req.URL == "" {
		h.Send(OutMsg{Type: MsgError, Code: CodeBadRequest, Detail: "no url"})
		return
	}
	port := h.ResolvePort()
	if !h.ProxyListening(port) {
		h.Send(OutMsg{Type: MsgError, Code: CodeReachOff, Detail: portMsg(port)})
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
	args := BuildArgs(port, jar, req.URL, req.UserAgent)
	dest, output, err := h.RunDownload(ytdlp, args, h.DownloadsDir(), func(line string) {
		if pct, ok := ParsePercent(line); ok {
			h.Send(OutMsg{Type: MsgProgress, Percent: pct, Line: line})
		}
	})
	h.logRun(req.URL, ytdlp, args, output, err)
	if err != nil {
		h.Send(OutMsg{Type: MsgError, Code: CodeDownloadFail,
			Detail: ErrorLine(output), LogPath: h.LogPath()})
		return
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
```

- [ ] **Step 4: Update `host/main.go`**

In `host/main.go`, wire the two new deps in the `Handler` literal (add after `DownloadsDir: DownloadsDir,`):
```go
		DownloadsDir: DownloadsDir,
		Log:          func(entry string) { AppendLog(LogPath(), entry) },
		LogPath:      LogPath,
		Send:         send,
```
`RunDownload: RunDownload` stays as-is (the identifier now refers to the new signature — no change to that line). No other edits to main.go.

- [ ] **Step 5: Update `host/handler_test.go`**

Full new `host/handler_test.go`:
```go
package main

import (
	"errors"
	"strings"
	"testing"
)

var errStub = errors.New("stub failure")

// newFakeHandler returns a handler with all deps stubbed to succeed, plus a
// pointer to the slice that collects emitted messages.
func newFakeHandler() (*Handler, *[]OutMsg) {
	var sent []OutMsg
	h := &Handler{
		ResolvePort:    func() int { return 8082 },
		ProxyListening: func(int) bool { return true },
		LookYtDlp:      func() (string, error) { return "/usr/bin/yt-dlp", nil },
		TempJar:        func() (string, error) { return "/tmp/reach-cookies-test.txt", nil },
		WriteJar:       func(string, []Cookie) error { return nil },
		RemoveJar:      func(string) error { return nil },
		RunDownload: func(_ string, _ []string, _ string, _ func(string)) (string, string, error) {
			return "/home/u/Downloads/v.mp4", "[download] 100%\n", nil
		},
		DownloadsDir: func() string { return "/home/u/Downloads" },
		Log:          func(string) {},
		LogPath:      func() string { return "/tmp/reach-dl.log" },
		Send:         func(m OutMsg) { sent = append(sent, m) },
	}
	return h, &sent
}

func lastMsg(sent []OutMsg) OutMsg {
	if len(sent) == 0 {
		return OutMsg{}
	}
	return sent[len(sent)-1]
}

func TestHandleSuccessEmitsDone(t *testing.T) {
	h, sent := newFakeHandler()
	h.Handle(Request{URL: "https://v/1"})
	if lastMsg(*sent).Type != MsgDone {
		t.Fatalf("got %q want done; msgs=%+v", lastMsg(*sent).Type, *sent)
	}
	if lastMsg(*sent).Path != "/home/u/Downloads/v.mp4" {
		t.Fatalf("done path wrong: %+v", lastMsg(*sent))
	}
}

func TestHandleEmptyURLIsBadRequest(t *testing.T) {
	h, sent := newFakeHandler()
	h.Handle(Request{URL: ""})
	if lastMsg(*sent).Code != CodeBadRequest {
		t.Fatalf("want bad-request error, got %+v", *sent)
	}
}

func TestHandleProxyOff(t *testing.T) {
	h, sent := newFakeHandler()
	h.ProxyListening = func(int) bool { return false }
	h.Handle(Request{URL: "https://v/1"})
	if (*sent)[0].Code != CodeReachOff {
		t.Fatalf("want reach-off, got %+v", *sent)
	}
}

func TestHandleYtDlpMissing(t *testing.T) {
	h, sent := newFakeHandler()
	h.LookYtDlp = func() (string, error) { return "", errStub }
	h.Handle(Request{URL: "https://v/1"})
	if (*sent)[0].Code != CodeYtDlpMissing {
		t.Fatalf("want yt-dlp-missing, got %+v", *sent)
	}
}

func TestHandleTempJarErrorIsInternal(t *testing.T) {
	h, sent := newFakeHandler()
	h.TempJar = func() (string, error) { return "", errStub }
	h.Handle(Request{URL: "https://v/1"})
	if (*sent)[0].Code != CodeInternal {
		t.Fatalf("want internal, got %+v", *sent)
	}
}

func TestHandleWriteJarErrorIsInternal(t *testing.T) {
	h, sent := newFakeHandler()
	h.WriteJar = func(string, []Cookie) error { return errStub }
	h.Handle(Request{URL: "https://v/1"})
	if (*sent)[0].Code != CodeInternal {
		t.Fatalf("want internal, got %+v", *sent)
	}
}

func TestHandleDownloadFailureUsesErrorLineAndLogPath(t *testing.T) {
	h, sent := newFakeHandler()
	h.RunDownload = func(_ string, _ []string, _ string, _ func(string)) (string, string, error) {
		return "", "[info] x\nERROR: unable to download: HTTP Error 403: Forbidden\ntail", errStub
	}
	h.Handle(Request{URL: "https://v/1"})
	got := lastMsg(*sent)
	if got.Code != CodeDownloadFail {
		t.Fatalf("want download-failed, got %+v", got)
	}
	if got.Detail != "ERROR: unable to download: HTTP Error 403: Forbidden" {
		t.Fatalf("detail not the ERROR line: %q", got.Detail)
	}
	if got.LogPath != "/tmp/reach-dl.log" {
		t.Fatalf("logPath not set: %q", got.LogPath)
	}
}

func TestHandleLogsEveryRun(t *testing.T) {
	h, _ := newFakeHandler()
	logged := ""
	h.Log = func(entry string) { logged = entry }
	h.Handle(Request{URL: "https://v/1"})
	if logged == "" {
		t.Fatal("expected a log entry to be written")
	}
	if !strings.Contains(logged, "https://v/1") || !strings.Contains(logged, "exit: ok") {
		t.Fatalf("log entry missing url or status: %q", logged)
	}
}

func TestHandleRemovesJarAfterDownload(t *testing.T) {
	h, _ := newFakeHandler()
	removed := ""
	h.RemoveJar = func(p string) error { removed = p; return nil }
	h.Handle(Request{URL: "https://v/1"})
	if removed != "/tmp/reach-cookies-test.txt" {
		t.Fatalf("jar not removed, got %q", removed)
	}
}
```

- [ ] **Step 6: Run tests + build**

Run: `cd host && gofmt -l . && go vet ./... && go test ./...`
Expected: gofmt prints nothing; vet clean; all tests PASS.

- [ ] **Step 7: Commit**

```bash
git add host/runner.go host/runner_test.go host/handler.go host/handler_test.go host/main.go
git commit -m "feat(host): pass --user-agent, surface ERROR line, write run log"
```

---

## Task 4: Extension — send User-Agent, enrich failure notification

**Files:** Modify `ext/background.js`

- [ ] **Step 1: Send the User-Agent**

In `ext/background.js`, change the final post to include the browser UA:
```js
  port.postMessage({ url: tab.url, cookies, userAgent: navigator.userAgent });
```

- [ ] **Step 2: Pass logPath into the error text**

In the `error` branch of `port.onMessage`, pass `msg.logPath`:
```js
    } else if (msg.type === "error") {
      terminated = true;
      busy = false;
      setBadge("✗", "#cc2222");
      notify("reach-dl", errorText(msg.code, msg.detail, msg.logPath));
      clearBadgeLater();
    }
```

- [ ] **Step 3: Enrich `errorText` with the staleness hint + log path**

Replace the `errorText` function with:
```js
function errorText(code, detail, logPath) {
  switch (code) {
    case "reach-off":
      return "Turn TYO Reach ON, then click again.";
    case "yt-dlp-missing":
      return "yt-dlp isn't installed. Setup: " + INSTALL_URL;
    case "bad-request":
      return "Nothing to download on this page.";
    default: {
      let msg = "Download failed: " + (detail || "unknown error");
      if (looksHttpError(detail)) {
        msg += "\n· your yt-dlp may be out of date — run: yt-dlp -U";
      }
      if (logPath) {
        msg += "\n· full log: " + logPath;
      }
      return msg;
    }
  }
}

function looksHttpError(detail) {
  return !!detail && /HTTP Error|Forbidden|\b4\d\d\b|\b5\d\d\b/.test(detail);
}
```

- [ ] **Step 4: Validate**

Run:
```bash
node --check ext/background.js && echo JS_OK
```
Expected: `JS_OK` (no syntax errors).

- [ ] **Step 5: Commit**

```bash
git add ext/background.js
git commit -m "feat(ext): teleport User-Agent; show real error, yt-dlp -U hint, log path"
```

---

## Task 5: README — troubleshooting section

**Files:** Modify `README.md`

- [ ] **Step 1: Add a troubleshooting subsection**

In `README.md`, under the "One-click browser download" section's `### Notes`, add these bullets (after the existing "Progress badge caveat" bullet):
```markdown
- **When a download fails.** The notification shows `yt-dlp`'s actual error and
  a link to the full log at `~/.local/share/reach-dl/reach-dl.log` (macOS:
  `~/Library/Logs/reach-dl/reach-dl.log`). Most `403`/HTTP failures are a stale
  `yt-dlp` — run `yt-dlp -U` first. For Cloudflare-fronted sites the extension
  sends your browser's User-Agent along with your cookies, so `cf_clearance`
  stays valid automatically.
```

- [ ] **Step 2: Verify it reads cleanly**

Run: `sed -n '/When a download fails/,+6p' README.md`
Expected: the new bullet prints intact.

- [ ] **Step 3: Commit**

```bash
git add README.md
git commit -m "docs: troubleshooting — run log location, yt-dlp -U, UA teleport"
```

---

## Definition of done

- `cd host && gofmt -l .` prints nothing; `go vet ./...` clean; `go test ./...` all green (existing + new logging/error-line/UA/logging-in-handler tests).
- `host/reach-dl-host` still builds; binary remains gitignored.
- `node --check ext/background.js` passes.
- A forced failure surfaces `yt-dlp`'s `ERROR:` line + (for HTTP errors) the `yt-dlp -U` hint + the log path; the run is recorded in the log file.
- `userAgent` is sent by the extension and appears as `--user-agent` in the logged command; absent UA leaves behavior unchanged.
- No `yt-dlp` binary bundled or fetched; wire change is additive/backward-compatible.
