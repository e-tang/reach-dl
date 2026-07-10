# reach-dl one-click downloader Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A sideloaded Chromium extension with a one-click toolbar button that downloads the video on the current page — locally, through the user's TYO Reach proxy, using their own site cookies — by handing off to a small Go native-messaging host that runs the user-installed `yt-dlp`.

**Architecture:** All code lives under `e-tang/reach-dl` (kept off the TYO brand). The browser launches a short-lived Go host over a native-messaging stdio pipe (no broker, no daemon, no listening port). The host resolves the Reach proxy port from the Reach config, writes the teleported cookies to a temp `cookies.txt` (0600, deleted after), and runs `yt-dlp --proxy … --cookies … <url>` into `~/Downloads`, streaming status back to the extension.

**Tech Stack:** Go 1.21+ (native host, single static binary), Chromium MV3 / vanilla JS (extension), bash (install script). `yt-dlp` is user-installed on `PATH` — never bundled or fetched.

---

## Spec reference

Design spec: `docs/superpowers/specs/2026-07-10-reach-dl-one-click-downloader-design.md`

## File structure

| Path | Responsibility |
| --- | --- |
| `host/go.mod` | Go module `github.com/e-tang/reach-dl/host`. |
| `host/types.go` | `Cookie`, `Request`, `OutMsg` shared types. |
| `host/nativemsg.go` | Native-messaging length-prefixed framing (read/write). |
| `host/config.go` | Reach config path + proxy-port resolution + Downloads dir. |
| `host/cookies.go` | Chrome cookie → Netscape `cookies.txt` jar. |
| `host/proxy.go` | "Is the Reach proxy listening?" TCP check. |
| `host/runner.go` | `yt-dlp` arg construction, percent parsing, download runner. |
| `host/handler.go` | Orchestrates one request; injectable deps for testing. |
| `host/main.go` | stdin/stdout native-messaging loop; wires real deps. |
| `host/*_test.go` | Unit tests per file. |
| `ext/manifest.json` | MV3 manifest (pinned key → stable extension ID). |
| `ext/background.js` | Service worker: click → collect url+cookies → connectNative → status. |
| `ext/icons/` | Toolbar icons (48/128). |
| `install/install-host.sh` | Build host, install native-messaging manifests per browser. |
| `.gitignore` | Ignore built host binary. |
| `README.md` | Add downloader install + usage section. |

## Native-messaging protocol (contract between extension and host)

Both directions: a 4-byte little-endian `uint32` length header, then that many bytes of UTF-8 JSON.

**Extension → host** (one message per click):
```json
{ "url": "https://www.youtube.com/watch?v=…",
  "cookies": [ { "domain": ".youtube.com", "name": "…", "value": "…", "path": "/",
                 "secure": true, "hostOnly": false, "httpOnly": true,
                 "expirationDate": 1789000000.0, "session": false } ] }
```

**Host → extension** (zero or more `progress`, then exactly one terminal `done`/`error`):
```json
{ "type": "progress", "percent": 42.3, "line": "[download]  42.3% of 20.10MiB" }
{ "type": "done", "path": "/home/user/Downloads/Title.mp4" }
{ "type": "error", "code": "reach-off", "detail": "nothing on 127.0.0.1:8082" }
```
Error `code` ∈ `reach-off` | `yt-dlp-missing` | `download-failed` | `bad-request` | `internal`.

---

## Task 1: Go module + shared types

**Files:**
- Create: `host/go.mod`
- Create: `host/types.go`
- Create: `.gitignore`

- [ ] **Step 1: Create the Go module**

Create `host/go.mod`:
```
module github.com/e-tang/reach-dl/host

go 1.21
```

- [ ] **Step 2: Create shared types**

Create `host/types.go`:
```go
package main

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
	URL     string   `json:"url"`
	Cookies []Cookie `json:"cookies"`
}

// OutMsg is a status message streamed back to the extension.
type OutMsg struct {
	Type    string  `json:"type"`              // "progress" | "done" | "error"
	Percent float64 `json:"percent,omitempty"`
	Line    string  `json:"line,omitempty"`
	Path    string  `json:"path,omitempty"`
	Code    string  `json:"code,omitempty"`
	Detail  string  `json:"detail,omitempty"`
}
```

- [ ] **Step 3: Create .gitignore**

Create `.gitignore`:
```
/host/reach-dl-host
```

- [ ] **Step 4: Verify it builds**

Run: `cd host && go build ./...`
Expected: no output, exit 0.

- [ ] **Step 5: Commit**

```bash
git add host/go.mod host/types.go .gitignore
git commit -m "feat(host): scaffold Go module and shared native-messaging types"
```

---

## Task 2: Native-messaging framing

**Files:**
- Create: `host/nativemsg.go`
- Test: `host/nativemsg_test.go`

- [ ] **Step 1: Write the failing test**

Create `host/nativemsg_test.go`:
```go
package main

import (
	"bytes"
	"io"
	"testing"
)

func TestWriteThenReadRoundTrips(t *testing.T) {
	var buf bytes.Buffer
	payload := []byte(`{"type":"done","path":"/x"}`)
	if err := WriteMessage(&buf, payload); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := ReadMessage(&buf)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("got %q want %q", got, payload)
	}
}

func TestWriteUsesLittleEndianLengthPrefix(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteMessage(&buf, []byte("ab")); err != nil {
		t.Fatal(err)
	}
	got := buf.Bytes()
	want := []byte{0x02, 0x00, 0x00, 0x00, 'a', 'b'}
	if !bytes.Equal(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestReadReturnsEOFOnClosedPipe(t *testing.T) {
	_, err := ReadMessage(bytes.NewReader(nil))
	if err != io.EOF {
		t.Fatalf("got %v want EOF", err)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd host && go test -run TestWrite -v ./...`
Expected: FAIL — `undefined: WriteMessage` / `undefined: ReadMessage`.

- [ ] **Step 3: Write minimal implementation**

Create `host/nativemsg.go`:
```go
package main

import (
	"encoding/binary"
	"io"
)

// ReadMessage reads one native-messaging frame: a 4-byte little-endian length
// prefix followed by that many bytes. Returns io.EOF when the pipe is closed.
func ReadMessage(r io.Reader) ([]byte, error) {
	var lenBuf [4]byte
	if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
		return nil, err
	}
	n := binary.LittleEndian.Uint32(lenBuf[:])
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

// WriteMessage writes one native-messaging frame.
func WriteMessage(w io.Writer, b []byte) error {
	var lenBuf [4]byte
	binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(b)))
	if _, err := w.Write(lenBuf[:]); err != nil {
		return err
	}
	_, err := w.Write(b)
	return err
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `cd host && go test -run 'TestWrite|TestRead' -v ./...`
Expected: PASS (3 tests).

- [ ] **Step 5: Commit**

```bash
git add host/nativemsg.go host/nativemsg_test.go
git commit -m "feat(host): native-messaging length-prefixed framing"
```

---

## Task 3: Config path, proxy port, Downloads dir

**Files:**
- Create: `host/config.go`
- Test: `host/config_test.go`

- [ ] **Step 1: Write the failing test**

Create `host/config_test.go`:
```go
package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolvePortPrefersEnv(t *testing.T) {
	env := func(k string) string {
		if k == "REACH_PROXY_PORT" {
			return "9099"
		}
		return ""
	}
	if got := ResolvePort(env, "/does/not/exist"); got != 9099 {
		t.Fatalf("got %d want 9099", got)
	}
}

func TestResolvePortReadsConfigHTTPPort(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfg, []byte(`{"http_port": 8123, "other": 1}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got := ResolvePort(func(string) string { return "" }, cfg); got != 8123 {
		t.Fatalf("got %d want 8123", got)
	}
}

func TestResolvePortFallsBackToDefault(t *testing.T) {
	if got := ResolvePort(func(string) string { return "" }, "/does/not/exist"); got != 8082 {
		t.Fatalf("got %d want 8082", got)
	}
}

func TestResolvePortIgnoresBogusEnv(t *testing.T) {
	env := func(k string) string {
		if k == "REACH_PROXY_PORT" {
			return "not-a-number"
		}
		return ""
	}
	if got := ResolvePort(env, "/does/not/exist"); got != 8082 {
		t.Fatalf("got %d want 8082", got)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd host && go test -run TestResolvePort -v ./...`
Expected: FAIL — `undefined: ResolvePort`.

- [ ] **Step 3: Write minimal implementation**

Create `host/config.go`:
```go
package main

import (
	"encoding/json"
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
```

- [ ] **Step 4: Run test to verify it passes**

Run: `cd host && go test -run TestResolvePort -v ./...`
Expected: PASS (4 tests).

- [ ] **Step 5: Commit**

```bash
git add host/config.go host/config_test.go
git commit -m "feat(host): resolve proxy port from env/config, config + downloads paths"
```

---

## Task 4: Cookie → Netscape jar

**Files:**
- Create: `host/cookies.go`
- Test: `host/cookies_test.go`

- [ ] **Step 1: Write the failing test**

Create `host/cookies_test.go`:
```go
package main

import (
	"os"
	"strings"
	"testing"
)

func TestNetscapeLineHostOnlyCookie(t *testing.T) {
	c := Cookie{Domain: "youtube.com", Name: "SID", Value: "abc", Path: "/",
		Secure: true, HostOnly: true, ExpirationDate: 1789000000}
	// domain, includeSubdomains(FALSE for hostOnly), path, secure, expiry, name, value
	want := "youtube.com\tFALSE\t/\tTRUE\t1789000000\tSID\tabc"
	if got := NetscapeLine(c); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestNetscapeLineDomainCookieGetsLeadingDotAndTrueFlag(t *testing.T) {
	c := Cookie{Domain: "youtube.com", Name: "PREF", Value: "x", Path: "/",
		Secure: false, HostOnly: false, ExpirationDate: 1789000000}
	want := ".youtube.com\tTRUE\t/\tFALSE\t1789000000\tPREF\tx"
	if got := NetscapeLine(c); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestNetscapeLineSessionCookieHasZeroExpiry(t *testing.T) {
	c := Cookie{Domain: "youtube.com", Name: "s", Value: "1", Path: "/", Session: true}
	if got := NetscapeLine(c); !strings.Contains(got, "\t0\ts\t1") {
		t.Fatalf("session cookie expiry not zero: %q", got)
	}
}

func TestNetscapeLineHTTPOnlyGetsPrefix(t *testing.T) {
	c := Cookie{Domain: "youtube.com", Name: "SID", Value: "a", Path: "/", HTTPOnly: true, HostOnly: true}
	if got := NetscapeLine(c); !strings.HasPrefix(got, "#HttpOnly_") {
		t.Fatalf("missing #HttpOnly_ prefix: %q", got)
	}
}

func TestWriteJarWritesHeaderAndMode0600(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/cookies.txt"
	err := WriteJar(path, []Cookie{{Domain: "x.com", Name: "a", Value: "b", Path: "/", HostOnly: true}})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), "# Netscape HTTP Cookie File\n") {
		t.Fatalf("missing header: %q", data)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode = %v want 0600", info.Mode().Perm())
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd host && go test -run 'TestNetscape|TestWriteJar' -v ./...`
Expected: FAIL — `undefined: NetscapeLine` / `undefined: WriteJar`.

- [ ] **Step 3: Write minimal implementation**

Create `host/cookies.go`:
```go
package main

import (
	"fmt"
	"os"
	"strings"
)

// NetscapeLine renders one cookie as a Netscape cookies.txt line (the format
// yt-dlp reads via --cookies). httpOnly cookies get the #HttpOnly_ prefix that
// yt-dlp recognises.
func NetscapeLine(c Cookie) string {
	domain := c.Domain
	includeSub := "FALSE"
	if !c.HostOnly {
		includeSub = "TRUE"
		if !strings.HasPrefix(domain, ".") {
			domain = "." + domain
		}
	}
	secure := "FALSE"
	if c.Secure {
		secure = "TRUE"
	}
	var expiry int64
	if !c.Session {
		expiry = int64(c.ExpirationDate)
	}
	line := fmt.Sprintf("%s\t%s\t%s\t%s\t%d\t%s\t%s",
		domain, includeSub, c.Path, secure, expiry, c.Name, c.Value)
	if c.HTTPOnly {
		line = "#HttpOnly_" + line
	}
	return line
}

// WriteJar writes cookies to a Netscape cookie file at 0600.
func WriteJar(path string, cookies []Cookie) error {
	var b strings.Builder
	b.WriteString("# Netscape HTTP Cookie File\n")
	for _, c := range cookies {
		b.WriteString(NetscapeLine(c))
		b.WriteString("\n")
	}
	return os.WriteFile(path, []byte(b.String()), 0600)
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `cd host && go test -run 'TestNetscape|TestWriteJar' -v ./...`
Expected: PASS (5 tests).

- [ ] **Step 5: Commit**

```bash
git add host/cookies.go host/cookies_test.go
git commit -m "feat(host): teleported cookies -> Netscape jar (0600)"
```

---

## Task 5: Proxy-listening check

**Files:**
- Create: `host/proxy.go`
- Test: `host/proxy_test.go`

- [ ] **Step 1: Write the failing test**

Create `host/proxy_test.go`:
```go
package main

import (
	"net"
	"testing"
)

func TestProxyListeningTrueWhenSomethingListens(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	if !ProxyListening(port) {
		t.Fatalf("expected listening on %d", port)
	}
}

func TestProxyListeningFalseWhenNothingListens(t *testing.T) {
	// Grab a port then immediately release it so nothing is listening.
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	if ProxyListening(port) {
		t.Fatalf("expected nothing listening on %d", port)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd host && go test -run TestProxyListening -v ./...`
Expected: FAIL — `undefined: ProxyListening`.

- [ ] **Step 3: Write minimal implementation**

Create `host/proxy.go`:
```go
package main

import (
	"fmt"
	"net"
	"time"
)

// ProxyListening reports whether something accepts TCP on 127.0.0.1:port.
func ProxyListening(port int) bool {
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 500*time.Millisecond)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `cd host && go test -run TestProxyListening -v ./...`
Expected: PASS (2 tests).

- [ ] **Step 5: Commit**

```bash
git add host/proxy.go host/proxy_test.go
git commit -m "feat(host): TCP check that the Reach proxy is listening"
```

---

## Task 6: yt-dlp args, percent parsing, download runner

**Files:**
- Create: `host/runner.go`
- Test: `host/runner_test.go`

- [ ] **Step 1: Write the failing test**

Create `host/runner_test.go`:
```go
package main

import (
	"reflect"
	"testing"
)

func TestBuildArgs(t *testing.T) {
	got := BuildArgs(8082, "/tmp/j.txt", "https://v/watch?v=1")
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
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd host && go test -run 'TestBuildArgs|TestParsePercent' -v ./...`
Expected: FAIL — `undefined: BuildArgs` / `undefined: ParsePercent`.

- [ ] **Step 3: Write minimal implementation**

Create `host/runner.go`:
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
// download. --newline makes progress emit one line per update (parseable).
func BuildArgs(port int, jar, url string) []string {
	return []string{
		"--proxy", fmt.Sprintf("http://127.0.0.1:%d", port),
		"--cookies", jar,
		"--newline",
		url,
	}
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

// RunDownload executes yt-dlp in dir, calling onLine for each stdout line, and
// returns the best-guess output file path. On non-zero exit it returns an error
// whose message includes the tail of stderr.
func RunDownload(ytdlp string, args []string, dir string, onLine func(string)) (string, error) {
	cmd := exec.Command(ytdlp, args...)
	cmd.Dir = dir
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return "", err
	}
	var dest string
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if m := destRe.FindStringSubmatch(line); m != nil {
			dest = m[1]
		}
		if m := mergeRe.FindStringSubmatch(line); m != nil {
			dest = m[1]
		}
		onLine(line)
	}
	if err := cmd.Wait(); err != nil {
		return "", fmt.Errorf("%s: %w", tail(stderr.String()), err)
	}
	return dest, nil
}

// tail returns the last non-empty line of s (yt-dlp's error summary).
func tail(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			return lines[i]
		}
	}
	return "yt-dlp failed"
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `cd host && go test -run 'TestBuildArgs|TestParsePercent' -v ./...`
Expected: PASS (4 tests).

- [ ] **Step 5: Commit**

```bash
git add host/runner.go host/runner_test.go
git commit -m "feat(host): yt-dlp args, progress percent parsing, download runner"
```

---

## Task 7: Request handler + main loop

**Files:**
- Create: `host/handler.go`
- Create: `host/main.go`
- Test: `host/handler_test.go`

- [ ] **Step 1: Write the failing test**

Create `host/handler_test.go`:
```go
package main

import "testing"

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
		RunDownload:    func(_ string, _ []string, _ string, _ func(string)) (string, error) { return "/home/u/Downloads/v.mp4", nil },
		DownloadsDir:   func() string { return "/home/u/Downloads" },
		Send:           func(m OutMsg) { sent = append(sent, m) },
	}
	return h, &sent
}

func lastType(sent []OutMsg) string {
	if len(sent) == 0 {
		return ""
	}
	return sent[len(sent)-1].Type
}

func TestHandleSuccessEmitsDone(t *testing.T) {
	h, sent := newFakeHandler()
	h.Handle(Request{URL: "https://v/1"})
	if lastType(*sent) != "done" {
		t.Fatalf("got %q want done; msgs=%+v", lastType(*sent), *sent)
	}
	if (*sent)[len(*sent)-1].Path != "/home/u/Downloads/v.mp4" {
		t.Fatalf("done path wrong: %+v", (*sent)[len(*sent)-1])
	}
}

func TestHandleEmptyURLIsBadRequest(t *testing.T) {
	h, sent := newFakeHandler()
	h.Handle(Request{URL: ""})
	if lastType(*sent) != "error" || (*sent)[0].Code != "bad-request" {
		t.Fatalf("want bad-request error, got %+v", *sent)
	}
}

func TestHandleProxyOff(t *testing.T) {
	h, sent := newFakeHandler()
	h.ProxyListening = func(int) bool { return false }
	h.Handle(Request{URL: "https://v/1"})
	if (*sent)[0].Code != "reach-off" {
		t.Fatalf("want reach-off, got %+v", *sent)
	}
}

func TestHandleYtDlpMissing(t *testing.T) {
	h, sent := newFakeHandler()
	h.LookYtDlp = func() (string, error) { return "", errStub }
	h.Handle(Request{URL: "https://v/1"})
	if (*sent)[0].Code != "yt-dlp-missing" {
		t.Fatalf("want yt-dlp-missing, got %+v", *sent)
	}
}

func TestHandleDownloadFailure(t *testing.T) {
	h, sent := newFakeHandler()
	h.RunDownload = func(_ string, _ []string, _ string, _ func(string)) (string, error) {
		return "", errStub
	}
	h.Handle(Request{URL: "https://v/1"})
	if (*sent)[0].Code != "download-failed" {
		t.Fatalf("want download-failed, got %+v", *sent)
	}
}

func TestHandleRemovesJarAfterDownload(t *testing.T) {
	h, sent := newFakeHandler()
	removed := ""
	h.RemoveJar = func(p string) error { removed = p; return nil }
	h.Handle(Request{URL: "https://v/1"})
	if removed != "/tmp/reach-cookies-test.txt" {
		t.Fatalf("jar not removed; sent=%+v", *sent)
	}
}

var errStub = &stubErr{}

type stubErr struct{}

func (*stubErr) Error() string { return "stub failure" }
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd host && go test -run TestHandle -v ./...`
Expected: FAIL — `undefined: Handler`.

- [ ] **Step 3: Write the handler**

Create `host/handler.go`:
```go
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
		h.Send(OutMsg{Type: "error", Code: "bad-request", Detail: "no url"})
		return
	}
	port := h.ResolvePort()
	if !h.ProxyListening(port) {
		h.Send(OutMsg{Type: "error", Code: "reach-off",
			Detail: portMsg(port)})
		return
	}
	ytdlp, err := h.LookYtDlp()
	if err != nil {
		h.Send(OutMsg{Type: "error", Code: "yt-dlp-missing"})
		return
	}
	jar, err := h.TempJar()
	if err != nil {
		h.Send(OutMsg{Type: "error", Code: "internal", Detail: err.Error()})
		return
	}
	defer h.RemoveJar(jar)
	if err := h.WriteJar(jar, req.Cookies); err != nil {
		h.Send(OutMsg{Type: "error", Code: "internal", Detail: err.Error()})
		return
	}
	args := BuildArgs(port, jar, req.URL)
	path, err := h.RunDownload(ytdlp, args, h.DownloadsDir(), func(line string) {
		if pct, ok := ParsePercent(line); ok {
			h.Send(OutMsg{Type: "progress", Percent: pct, Line: line})
		}
	})
	if err != nil {
		h.Send(OutMsg{Type: "error", Code: "download-failed", Detail: err.Error()})
		return
	}
	h.Send(OutMsg{Type: "done", Path: path})
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `cd host && go test -run TestHandle -v ./...`
Expected: FAIL — `undefined: portMsg`. Add the helper below, then it passes.

- [ ] **Step 5: Write main + the small helper**

Create `host/main.go`:
```go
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
		Send:         send,
	}
	for {
		msg, err := ReadMessage(in)
		if err != nil {
			return // EOF: browser closed the pipe
		}
		var req Request
		if err := json.Unmarshal(msg, &req); err != nil {
			send(OutMsg{Type: "error", Code: "bad-request", Detail: err.Error()})
			continue
		}
		h.Handle(req)
	}
}
```

- [ ] **Step 6: Run tests + build**

Run: `cd host && go test ./... && go build -o reach-dl-host .`
Expected: all tests PASS; binary `host/reach-dl-host` produced.

- [ ] **Step 7: Smoke-test the native-messaging loop by hand**

Run (sends a length-prefixed bad-JSON frame and checks the host answers a framed error, not a crash):
```bash
cd host && printf '\x02\x00\x00\x00{}' | ./reach-dl-host | xxd | head -2
```
Expected: a 4-byte length prefix followed by JSON containing `"code":"reach-off"` **or** `"bad-request"` (depends whether Reach is running) — the point is it emits one framed message and exits cleanly on EOF.

- [ ] **Step 8: Commit**

```bash
git add host/handler.go host/main.go host/handler_test.go
git commit -m "feat(host): request handler + native-messaging main loop"
```

---

## Task 8: Chromium extension

**Files:**
- Create: `ext/manifest.json`
- Create: `ext/background.js`
- Create: `ext/icons/icon48.png`, `ext/icons/icon128.png`

- [ ] **Step 1: Create the manifest**

Create `ext/manifest.json`:
```json
{
  "manifest_version": 3,
  "name": "reach-dl",
  "version": "0.1.0",
  "description": "Save the video you're watching — locally, through your TYO Reach proxy, with your own login.",
  "permissions": ["cookies", "nativeMessaging", "notifications"],
  "host_permissions": ["<all_urls>"],
  "background": { "service_worker": "background.js" },
  "action": { "default_title": "Save this video with reach-dl" },
  "icons": { "48": "icons/icon48.png", "128": "icons/icon128.png" }
}
```

> Note: `<all_urls>` host permission is required so `chrome.cookies.getAll` can read cookies for whatever video site is in the active tab. We still only ever collect cookies for the *active tab's* domain (see background.js). This is a deliberate, documented scope for a sideloaded personal tool.

- [ ] **Step 2: Create the service worker**

Create `ext/background.js`:
```js
const HOST = "com.e_tang.reach_dl";
const INSTALL_URL = "https://github.com/e-tang/reach-dl#install";

chrome.action.onClicked.addListener(async (tab) => {
  if (!tab || !tab.url || !/^https?:/i.test(tab.url)) {
    notify("reach-dl", "No downloadable page in this tab.");
    return;
  }

  let cookies = [];
  try {
    const domain = new URL(tab.url).hostname;
    const all = await chrome.cookies.getAll({ domain });
    cookies = all.map((c) => ({
      domain: c.domain, name: c.name, value: c.value, path: c.path,
      secure: c.secure, hostOnly: c.hostOnly, httpOnly: c.httpOnly,
      expirationDate: c.expirationDate, session: c.session,
    }));
  } catch (e) {
    notify("reach-dl", "Couldn't read cookies: " + e.message);
    return;
  }

  setBadge("…", "#888888");

  let port;
  try {
    port = chrome.runtime.connectNative(HOST);
  } catch (e) {
    setBadge("✗", "#cc2222");
    notify("reach-dl", "Native host not installed. Setup: " + INSTALL_URL);
    return;
  }

  let terminated = false;
  port.onMessage.addListener((msg) => {
    if (msg.type === "progress") {
      setBadge(Math.round(msg.percent) + "%", "#888888");
    } else if (msg.type === "done") {
      terminated = true;
      setBadge("✓", "#22aa22");
      notify("Saved to Downloads", msg.path || "");
      clearBadgeLater();
    } else if (msg.type === "error") {
      terminated = true;
      setBadge("✗", "#cc2222");
      notify("reach-dl", errorText(msg.code, msg.detail));
      clearBadgeLater();
    }
  });

  port.onDisconnect.addListener(() => {
    if (terminated) return;
    setBadge("✗", "#cc2222");
    const err = chrome.runtime.lastError && chrome.runtime.lastError.message;
    notify("reach-dl", "Host disconnected. " + (err || "Is it installed? " + INSTALL_URL));
    clearBadgeLater();
  });

  port.postMessage({ url: tab.url, cookies });
});

function errorText(code, detail) {
  switch (code) {
    case "reach-off":
      return "Turn TYO Reach ON, then click again.";
    case "yt-dlp-missing":
      return "yt-dlp isn't installed. Setup: " + INSTALL_URL;
    case "bad-request":
      return "Nothing to download on this page.";
    default:
      return "Download failed: " + (detail || "unknown error");
  }
}

function setBadge(text, color) {
  chrome.action.setBadgeText({ text });
  chrome.action.setBadgeBackgroundColor({ color });
}

function clearBadgeLater() {
  setTimeout(() => chrome.action.setBadgeText({ text: "" }), 8000);
}

function notify(title, message) {
  chrome.notifications.create({
    type: "basic",
    iconUrl: "icons/icon128.png",
    title,
    message: message || "",
  });
}
```

- [ ] **Step 3: Add toolbar icons**

Create `ext/icons/icon48.png` and `ext/icons/icon128.png`. Reuse an existing reach icon if one is available; otherwise generate simple placeholders:
```bash
mkdir -p ext/icons
command -v convert >/dev/null && {
  convert -size 128x128 xc:'#1e88e5' -gravity center -pointsize 64 -fill white -annotate 0 '⬇' ext/icons/icon128.png
  convert ext/icons/icon128.png -resize 48x48 ext/icons/icon48.png
}
```
If ImageMagick isn't present, drop in any two square PNGs at 48×48 and 128×128 named as above.

- [ ] **Step 4: Load unpacked and smoke-test manually**

1. Brave/Chrome → `chrome://extensions` → enable Developer mode → **Load unpacked** → select `ext/`.
2. Copy the generated **extension ID** shown on the card (needed in Task 9).
3. The button should appear in the toolbar. Clicking it before the host is installed should show the "Native host not installed / Host disconnected" notification — confirming the extension wiring works.

- [ ] **Step 5: Commit**

```bash
git add ext/
git commit -m "feat(ext): MV3 one-click extension — collect url+cookies, connectNative, status"
```

---

## Task 9: Install script (host binary + native-messaging manifests)

**Files:**
- Create: `install/install-host.sh`

- [ ] **Step 1: Write the install script**

Create `install/install-host.sh`:
```bash
#!/usr/bin/env bash
#
# install-host.sh <EXTENSION_ID>
#
# Builds the reach-dl native host and installs its native-messaging manifest for
# every Chromium-family browser found on this machine. Pass the extension ID
# shown on chrome://extensions after loading ext/ unpacked.
#
set -euo pipefail

HOST_NAME="com.e_tang.reach_dl"
ext_id="${1:-}"
[ -n "$ext_id" ] || { echo "usage: install-host.sh <EXTENSION_ID>" >&2; exit 1; }

command -v go >/dev/null || { echo "go not found — install Go to build the host" >&2; exit 1; }

repo_root="$(cd "$(dirname "$0")/.." && pwd)"
bin_dir="$HOME/.local/bin"
mkdir -p "$bin_dir"
bin_path="$bin_dir/reach-dl-host"

echo "building host -> $bin_path"
( cd "$repo_root/host" && go build -o "$bin_path" . )

# Native-messaging manifest directories per browser/OS.
case "$(uname -s)" in
  Darwin)
    base="$HOME/Library/Application Support"
    dirs=(
      "$base/Google/Chrome/NativeMessagingHosts"
      "$base/BraveSoftware/Brave-Browser/NativeMessagingHosts"
      "$base/Chromium/NativeMessagingHosts"
    ) ;;
  *)
    base="$HOME/.config"
    dirs=(
      "$base/google-chrome/NativeMessagingHosts"
      "$base/BraveSoftware/Brave-Browser/NativeMessagingHosts"
      "$base/chromium/NativeMessagingHosts"
    ) ;;
esac

manifest_json() {
  cat <<EOF
{
  "name": "$HOST_NAME",
  "description": "reach-dl native host",
  "path": "$bin_path",
  "type": "stdio",
  "allowed_origins": [ "chrome-extension://$ext_id/" ]
}
EOF
}

installed=0
for parent in "${dirs[@]}"; do
  browser_dir="$(dirname "$parent")"
  [ -d "$browser_dir" ] || continue        # only for browsers that exist
  mkdir -p "$parent"
  manifest_json > "$parent/$HOST_NAME.json"
  echo "installed manifest -> $parent/$HOST_NAME.json"
  installed=$((installed + 1))
done

[ "$installed" -gt 0 ] || echo "warning: no Chromium-family browser dirs found" >&2
echo "done. Restart the browser if the button was already loaded."
```

- [ ] **Step 2: Make it executable and dry-check syntax**

Run:
```bash
chmod +x install/install-host.sh
bash -n install/install-host.sh && echo "syntax ok"
```
Expected: `syntax ok`.

- [ ] **Step 3: Run it end-to-end with the real extension ID**

Run (substitute the ID copied in Task 8):
```bash
./install/install-host.sh <EXTENSION_ID>
```
Expected: builds `~/.local/bin/reach-dl-host`, prints one "installed manifest" line per installed browser.

- [ ] **Step 4: Full manual verification**

1. Turn TYO Reach **ON**.
2. Ensure `yt-dlp` is on `PATH` (`yt-dlp --version`).
3. Open a YouTube watch page, click the reach-dl button.
4. Expect the badge to tick `…` → `NN%` → `✓` and the file to appear in `~/Downloads`.
5. Turn Reach **off**, click again → "Turn TYO Reach ON" notification.

- [ ] **Step 5: Commit**

```bash
git add install/install-host.sh
git commit -m "feat(install): build host + install native-messaging manifests per browser"
```

---

## Task 10: README documentation

**Files:**
- Modify: `README.md`

- [ ] **Step 1: Append the one-click downloader section**

Add to `README.md` (after the existing CLI usage), keeping framing neutral ("save the video you're watching"):
```markdown
## One-click browser download (optional)

A sideloaded Chromium extension adds a toolbar button that saves the video on
the current page — locally, through your Reach proxy, using your own login.
Nothing leaves your machine: the page URL and your site cookies go straight to a
local helper that runs `yt-dlp` on your own computer.

**Legitimate uses only** — your own uploads, Creative Commons, public-domain, or
fair-use clips. Respect each site's terms and copyright.

### Install

1. **Install `yt-dlp`** on your `PATH`: <https://github.com/yt-dlp/yt-dlp#installation>
   (Keep it current — `yt-dlp -U` — sites change often.)
2. **Load the extension:** open `chrome://extensions` (Brave/Chrome), enable
   *Developer mode*, click *Load unpacked*, and choose the `ext/` folder. Copy
   the **extension ID** shown on the card.
3. **Install the native host:** with Go installed, run
   `./install/install-host.sh <EXTENSION_ID>`. Restart the browser.

### Use

Turn TYO Reach **on**, open a video page, and click the toolbar button. The badge
shows progress; the file lands in your `Downloads` folder.

### Notes

- **Same machine only, by design.** Your cookies (login tokens) never travel over
  a network — they go browser → local pipe → `yt-dlp`. There's no server or
  broker involved.
- **Data quota.** Downloads through Reach count against your plan and videos are
  big — only proxy the ones that are actually geo-blocked.
- **"yt-dlp isn't installed"** in a notification means step 1 above is missing.
```

- [ ] **Step 2: Verify it renders**

Run: `command -v mdcat >/dev/null && mdcat README.md | tail -40 || sed -n '/One-click/,$p' README.md | head -40`
Expected: the new section prints without broken markdown.

- [ ] **Step 3: Commit**

```bash
git add README.md
git commit -m "docs: one-click downloader install + usage (neutral framing)"
```

---

## Definition of done

- `cd host && go test ./...` — all green.
- `cd host && go build -o reach-dl-host .` — clean single binary.
- Extension loads unpacked on Brave + Chrome; button visible.
- With Reach on + `yt-dlp` present: clicking on a video page saves a file to `~/Downloads`, badge shows `…`→`%`→`✓`.
- Error paths verified: Reach off → "Turn Reach on"; `yt-dlp` absent → install link; host absent → "not installed".
- Cookie jar written 0600 and removed after every run (success and error).
- No `yt-dlp` binary bundled or fetched anywhere in the repo.
```
