# reach-dl Side Panel + Queue + Pause/Resume Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the one-shot toolbar download with a side-panel download manager: a browser-lifetime sequential queue with per-item pause/resume/cancel, plus a context-menu entry.

**Architecture:** The MV3 service worker owns the queue (persisted in `chrome.storage.session`; the side panel is a pure view over it). One native-messaging connection per download attempt; pause/cancel = `port.disconnect()`, which the Go host observes as stdin EOF and kills the `yt-dlp` process group (keeping the `.part` file). Resume re-enqueues with a new additive wire field `continue: true`. Cookies are never stored — read fresh via `chrome.cookies.getAll({url})` at dispatch time.

**Tech Stack:** Go (native host, stdlib only, `go test -race`), plain ES-module JavaScript (extension, no framework), `node --test` for extension unit tests.

**Spec:** `docs/superpowers/specs/2026-07-12-reach-dl-side-panel-queue-design.md`

**Conventions (from STATE.md §9):** never push without being asked; never commit `host/reach-dl-host`; keep wire strings single-sourced in `host/types.go` and mirrored as literals in the extension.

---

### Task 0: Branch + commit the spec

**Files:**
- Commit: `docs/superpowers/specs/2026-07-12-reach-dl-side-panel-queue-design.md`

- [ ] **Step 1: Create the feature branch off main**

```bash
cd /data/tyolab/node/reach-dl
git checkout -b feat/side-panel-queue
```

- [ ] **Step 2: Commit the spec**

```bash
git add docs/superpowers/specs/2026-07-12-reach-dl-side-panel-queue-design.md
git commit -m "docs: spec for side panel + queue + pause/resume round"
```

---

### Task 1: Host — `continue` wire field and `--continue` flag

**Files:**
- Modify: `host/types.go` (add `Request.Continue`)
- Modify: `host/runner.go:21-31` (`BuildArgs` signature)
- Modify: `host/handler.go:50` (call site)
- Test: `host/runner_test.go`

- [ ] **Step 1: Write the failing tests**

In `host/runner_test.go`, update the two existing `BuildArgs` tests to pass the new final `bool` argument, and add one new test:

```go
func TestBuildArgsNoUserAgent(t *testing.T) {
	got := BuildArgs(8082, "/tmp/j.txt", "https://v/watch?v=1", "", false)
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
	got := BuildArgs(8082, "/tmp/j.txt", "https://v/1", "Mozilla/5.0 (X11)", false)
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

func TestBuildArgsWithContinue(t *testing.T) {
	got := BuildArgs(8082, "/tmp/j.txt", "https://v/1", "", true)
	want := []string{
		"--proxy", "http://127.0.0.1:8082",
		"--cookies", "/tmp/j.txt",
		"--newline",
		"--continue",
		"https://v/1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd /data/tyolab/node/reach-dl/host && go test -run TestBuildArgs ./...`
Expected: compile error (`too many arguments in call to BuildArgs`).

- [ ] **Step 3: Implement**

In `host/types.go`, add the field to `Request`:

```go
// Request is one download instruction from the extension.
type Request struct {
	URL       string   `json:"url"`
	Cookies   []Cookie `json:"cookies"`
	UserAgent string   `json:"userAgent"`
	Continue  bool     `json:"continue"` // resume a paused download's .part file
}
```

In `host/runner.go`, change `BuildArgs` (keep the existing doc comment, extend it):

```go
// BuildArgs builds the yt-dlp argument list for a proxied, cookie-authenticated
// download. --newline makes progress emit one line per update (parseable). A
// non-empty userAgent is passed as --user-agent so cookies bound to the
// browser's UA (e.g. Cloudflare cf_clearance) stay valid. cont adds
// --continue to resume a .part file from a paused download (yt-dlp's default,
// made explicit so user config can't override it).
func BuildArgs(port int, jar, url, userAgent string, cont bool) []string {
	args := []string{
		"--proxy", fmt.Sprintf("http://127.0.0.1:%d", port),
		"--cookies", jar,
		"--newline",
	}
	if cont {
		args = append(args, "--continue")
	}
	if userAgent != "" {
		args = append(args, "--user-agent", userAgent)
	}
	return append(args, url)
}
```

In `host/handler.go` line 50, update the call:

```go
	args := BuildArgs(port, jar, req.URL, req.UserAgent, req.Continue)
```

- [ ] **Step 4: Run the full host suite**

Run: `cd /data/tyolab/node/reach-dl/host && gofmt -l . && go vet ./... && go test -race ./...`
Expected: no gofmt output, PASS (all tests).

- [ ] **Step 5: Commit**

```bash
git add host/types.go host/runner.go host/handler.go host/runner_test.go
git commit -m "feat(host): accept continue flag -> yt-dlp --continue"
```

---

### Task 2: Host — cancelable `RunDownload` (process-group kill)

**Files:**
- Modify: `host/runner.go:49-80` (`RunDownload` gains a `stop` channel)
- Modify: `host/handler.go:18,51` (field signature + call; `Handle` gains a `stop` param)
- Modify: `host/main.go:55` (pass `nil` stop for now — replaced in Task 4)
- Test: `host/runner_test.go`, `host/handler_test.go` (mechanical fake updates)

- [ ] **Step 1: Write the failing test**

Add to `host/runner_test.go` (new imports: `"sync"`, `"time"`):

```go
// A stopped RunDownload must kill the whole process group (the shell AND its
// sleeping child — yt-dlp similarly spawns ffmpeg) and return promptly. If
// only the shell died, the child would hold the stdout pipe open for 30s and
// this test would time out.
func TestRunDownloadKillsProcessGroupOnStop(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "sleeper.sh")
	body := "#!/bin/sh\necho started\nsleep 30\n"
	if err := os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	started := make(chan struct{})
	var once sync.Once
	done := make(chan struct{})
	var runErr error
	go func() {
		_, _, runErr = RunDownload(script, nil, dir, stop, func(string) {
			once.Do(func() { close(started) })
		})
		close(done)
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("child never produced output")
	}
	close(stop)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("RunDownload did not return after stop — process group not killed")
	}
	if runErr == nil {
		t.Fatal("expected non-nil error from killed process")
	}
}
```

Also update the existing subprocess test's call (line 96) to the new signature:

```go
	dest, output, err := RunDownload(script, nil, dir, nil, func(string) {})
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd /data/tyolab/node/reach-dl/host && go test -run TestRunDownload ./...`
Expected: compile error (wrong number of arguments to `RunDownload`).

- [ ] **Step 3: Implement**

In `host/runner.go` (new imports: `"syscall"`, `"time"`), replace `RunDownload`:

```go
// RunDownload executes yt-dlp in dir, calling onLine for each stdout line. It
// returns the best-guess output file path, the full combined stdout+stderr
// (for logging), and yt-dlp's exit error (nil on success).
//
// Closing stop kills the child's whole process group — yt-dlp plus any
// ffmpeg it spawned — with SIGINT (yt-dlp's interrupt handling keeps the
// .part file for resume), escalating to SIGKILL after a 3s grace. A nil stop
// channel disables cancellation.
func RunDownload(ytdlp string, args []string, dir string, stop <-chan struct{}, onLine func(string)) (string, string, error) {
	cmd := exec.Command(ytdlp, args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return "", "", err
	}
	finished := make(chan struct{})
	go func() {
		select {
		case <-stop:
			pgid := cmd.Process.Pid // == pgid because Setpgid
			_ = syscall.Kill(-pgid, syscall.SIGINT)
			select {
			case <-finished:
			case <-time.After(3 * time.Second):
				_ = syscall.Kill(-pgid, syscall.SIGKILL)
			}
		case <-finished:
		}
	}()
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
	waitErr := cmd.Wait()
	close(finished)
	output := stdoutBuf.String() + stderr.String()
	return dest, output, waitErr
}
```

In `host/handler.go`, update the injectable field (line 18) and `Handle` (lines 25, 51):

```go
	RunDownload    func(ytdlp string, args []string, dir string, stop <-chan struct{}, onLine func(string)) (string, string, error)
```

```go
func (h *Handler) Handle(req Request, stop <-chan struct{}) {
```

```go
	dest, output, err := h.RunDownload(ytdlp, args, h.DownloadsDir(), stop, func(line string) {
```

In `host/handler_test.go`, mechanically update both `RunDownload` fakes (lines 22 and 97) to the new signature — e.g.:

```go
		RunDownload: func(_ string, _ []string, _ string, _ <-chan struct{}, _ func(string)) (string, string, error) {
			return "/home/u/Downloads/v.mp4", "[download] 100%\n", nil
		},
```

and every `h.Handle(Request{...})` call to `h.Handle(Request{...}, nil)`.

In `host/main.go` line 55, pass a nil stop for now (Task 4 replaces this loop):

```go
		h.Handle(req, nil)
```

- [ ] **Step 4: Run the full host suite**

Run: `cd /data/tyolab/node/reach-dl/host && gofmt -l . && go vet ./... && go test -race ./...`
Expected: no gofmt output, PASS including `TestRunDownloadKillsProcessGroupOnStop` (finishes in ~seconds, not 30s).

- [ ] **Step 5: Commit**

```bash
git add host/runner.go host/handler.go host/handler_test.go host/runner_test.go host/main.go
git commit -m "feat(host): cancelable RunDownload — SIGINT the yt-dlp process group on stop"
```

---

### Task 3: Host — interrupted-run handling in `Handler`

**Files:**
- Modify: `host/handler.go:56-62`
- Test: `host/handler_test.go`

- [ ] **Step 1: Write the failing test**

Add to `host/handler_test.go`:

```go
// A run interrupted by pause/cancel (stop closed) must be logged but send
// nothing: the port is already closed, and an "error" would be wrong anyway.
func TestHandleInterruptedRunLogsButSendsNothing(t *testing.T) {
	h, sent := newFakeHandler()
	logged := ""
	h.Log = func(e string) { logged = e }
	h.RunDownload = func(_ string, _ []string, _ string, _ <-chan struct{}, _ func(string)) (string, string, error) {
		return "", "[download] 12.0% of 20MiB\n", errors.New("signal: interrupt")
	}
	stop := make(chan struct{})
	close(stop)
	h.Handle(Request{URL: "https://v/1"}, stop)
	if len(*sent) != 0 {
		t.Fatalf("expected no messages on interrupted run, got %+v", *sent)
	}
	if !strings.Contains(logged, "interrupted") {
		t.Fatalf("log entry should mark the run interrupted: %q", logged)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd /data/tyolab/node/reach-dl/host && go test -run TestHandleInterrupted ./...`
Expected: FAIL — an `error` message is sent and the log lacks "interrupted".

- [ ] **Step 3: Implement**

In `host/handler.go`, after the `h.RunDownload(...)` call (line 55) and before `h.logRun`, detect interruption:

```go
	select {
	case <-stop:
		// pause/cancel: the browser closed the port; nobody is listening.
		h.logRun(req.URL, ytdlp, args, output+"\n[reach-dl] interrupted (pause/cancel)", err)
		return
	default:
	}
	h.logRun(req.URL, ytdlp, args, output, err)
```

(A nil `stop` channel is never ready in `select`, so the default branch keeps today's behavior.)

- [ ] **Step 4: Run the full host suite**

Run: `cd /data/tyolab/node/reach-dl/host && gofmt -l . && go vet ./... && go test -race ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add host/handler.go host/handler_test.go
git commit -m "feat(host): log interrupted runs, send nothing on a closed port"
```

---

### Task 4: Host — `serve` loop: kill the child on stdin EOF

**Files:**
- Create: `host/serve.go`
- Create: `host/serve_test.go`
- Modify: `host/main.go:45-57` (replace the read loop with `serve`; ignore SIGPIPE)
- Modify: `host/handler.go` (gate progress sends once stop fires)
- Test: `host/handler_test.go`

**Added during execution (Task 3 quality review):** once the port disconnects, buffered progress lines still reach `h.Send`; a write to the closed stdout raises SIGPIPE, which the Go runtime treats as fatal for fd 1/2 — the host could die before SIGINTing yt-dlp, orphaning the download. Fix both ends: `signal.Ignore(syscall.SIGPIPE)` in `main`, and a stop-gate in the progress closure:

```go
	dest, output, err := h.RunDownload(ytdlp, args, h.DownloadsDir(), stop, func(line string) {
		select {
		case <-stop:
			return // port closed; a write would only be dropped (or SIGPIPE us)
		default:
		}
		if pct, ok := ParsePercent(line); ok {
			h.Send(OutMsg{Type: MsgProgress, Percent: pct, Line: line})
		}
	})
```

Covered by extending `TestHandleInterruptedRunLogsButSendsNothing`'s fake to invoke `onLine("[download] 12.0% of 20MiB at 1MiB/s")` before returning — the assertion `len(*sent) != 0` then also proves progress is suppressed after stop.

- [ ] **Step 1: Write the failing tests**

Create `host/serve_test.go`:

```go
package main

import (
	"bytes"
	"io"
	"testing"
	"time"
)

func frame(t *testing.T, json string) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := WriteMessage(&buf, []byte(json)); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestServeHandlesSequentialRequests(t *testing.T) {
	var in bytes.Buffer
	in.Write(frame(t, `{"url":"https://v/1"}`))
	in.Write(frame(t, `{"url":"https://v/2"}`))
	var urls []string
	serve(&in, func(req Request, _ <-chan struct{}) { urls = append(urls, req.URL) }, func(OutMsg) {})
	if len(urls) != 2 || urls[0] != "https://v/1" || urls[1] != "https://v/2" {
		t.Fatalf("got %v", urls)
	}
}

func TestServeBadJSONSendsBadRequest(t *testing.T) {
	var in bytes.Buffer
	in.Write(frame(t, `{not json`))
	var sent []OutMsg
	serve(&in, func(Request, <-chan struct{}) {}, func(m OutMsg) { sent = append(sent, m) })
	if len(sent) != 1 || sent[0].Code != CodeBadRequest {
		t.Fatalf("want one bad-request, got %+v", sent)
	}
}

// EOF while a request is running (the browser disconnected the port —
// pause/cancel or shutdown) must close the request's stop channel, then wait
// for the handler to finish cleanup before returning.
func TestServeEOFMidRunClosesStopAndWaits(t *testing.T) {
	pr, pw := io.Pipe()
	stopped := make(chan struct{})
	cleanupDone := false
	served := make(chan struct{})
	go func() {
		serve(pr, func(_ Request, stop <-chan struct{}) {
			<-stop
			close(stopped)
			cleanupDone = true // serve must not return before this
		}, func(OutMsg) {})
		close(served)
	}()
	if _, err := pw.Write(frame(t, `{"url":"https://v/1"}`)); err != nil {
		t.Fatal(err)
	}
	pw.Close() // EOF mid-run
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("stop channel not closed on EOF")
	}
	select {
	case <-served:
	case <-time.After(2 * time.Second):
		t.Fatal("serve did not return after handler finished")
	}
	if !cleanupDone {
		t.Fatal("serve returned before handler cleanup completed")
	}
}

func TestServeRejectsSecondRequestWhileBusy(t *testing.T) {
	pr, pw := io.Pipe()
	release := make(chan struct{})
	var sent []OutMsg
	sentCh := make(chan OutMsg, 4)
	served := make(chan struct{})
	go func() {
		serve(pr, func(_ Request, _ <-chan struct{}) { <-release }, func(m OutMsg) { sentCh <- m })
		close(served)
	}()
	pw.Write(frame(t, `{"url":"https://v/1"}`))
	pw.Write(frame(t, `{"url":"https://v/2"}`)) // arrives while first still runs
	select {
	case m := <-sentCh:
		sent = append(sent, m)
	case <-time.After(2 * time.Second):
		t.Fatal("no busy rejection sent")
	}
	if sent[0].Code != CodeBadRequest {
		t.Fatalf("want bad-request busy rejection, got %+v", sent[0])
	}
	close(release)
	pw.Close()
	select {
	case <-served:
	case <-time.After(2 * time.Second):
		t.Fatal("serve did not return")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd /data/tyolab/node/reach-dl/host && go test -run TestServe ./...`
Expected: compile error (`undefined: serve`).

- [ ] **Step 3: Implement**

Create `host/serve.go`.

> **Amended during execution:** the originally planned implementation (`go handle(...)` + a bare `select{<-done, <-frames}`) had a deterministic bug — with back-to-back frames buffered, the already-running reader goroutine reliably beat the freshly spawned handler goroutine, and a legitimate sequential request was rejected as "busy". The landed implementation (see `host/serve.go` @ 308751d) instead runs `handle` synchronously in serve's goroutine while a per-request watcher goroutine reads ahead; a frame arriving mid-run is held through a 30 ms `busyGrace` window — if `handle` finishes within it, the frame is the *next* request (kept as `pending`); otherwise it's rejected as busy. `pending`/`eof` hand-offs are synchronized via the watcher's done channel. EOF mid-run still closes `stop` and waits for handler cleanup before returning. The four tests are unchanged and pass; the grace path only affects a client that violates the one-request-per-connection protocol, which the real extension never does.


In `host/main.go`, replace the whole `for { ... }` loop (lines 45–56) with:

```go
	serve(in, h.Handle, send)
```

(`bufio`, `encoding/json` may become unused in main.go — `in` still needs `bufio`; remove the `encoding/json` import only if the compiler says it's unused; `send` still marshals, so it stays.)

- [ ] **Step 4: Run the full host suite**

Run: `cd /data/tyolab/node/reach-dl/host && gofmt -l . && go vet ./... && go test -race ./...`
Expected: PASS, race-clean.

- [ ] **Step 5: Commit**

```bash
git add host/serve.go host/serve_test.go host/main.go
git commit -m "feat(host): serve loop kills the running download on stdin EOF"
```

---

### Task 5: Extension — pure queue state machine (`queue.js`)

**Files:**
- Create: `ext/package.json` (makes `.js` ES modules for node; Chrome ignores it)
- Create: `ext/queue.js`
- Test: `ext/queue.test.js`

- [ ] **Step 1: Create `ext/package.json`**

```json
{ "name": "reach-dl-ext", "private": true, "type": "module" }
```

- [ ] **Step 2: Write the failing tests**

Create `ext/queue.test.js`:

```js
import test from "node:test";
import assert from "node:assert/strict";
import {
  STATUS, makeItem, nextRunnable, updateItem, removeItem,
  clearFinished, reconcile, summarize, badgeFor,
} from "./queue.js";

test("makeItem creates a queued item with defaults", () => {
  const it = makeItem("https://v/1", "My video", 1720755600000);
  assert.equal(it.url, "https://v/1");
  assert.equal(it.title, "My video");
  assert.equal(it.status, STATUS.QUEUED);
  assert.equal(it.percent, 0);
  assert.equal(it.resume, false);
  assert.match(it.id, /^q_1720755600000_/);
});

test("makeItem ids are unique", () => {
  const a = makeItem("https://v/1", "", 1);
  const b = makeItem("https://v/1", "", 1);
  assert.notEqual(a.id, b.id);
});

test("nextRunnable returns first queued item, skipping others", () => {
  const q = [
    { id: "a", status: STATUS.DONE },
    { id: "b", status: STATUS.PAUSED },
    { id: "c", status: STATUS.QUEUED },
    { id: "d", status: STATUS.QUEUED },
  ];
  assert.equal(nextRunnable(q).id, "c");
  assert.equal(nextRunnable([{ id: "x", status: STATUS.PAUSED }]), null);
});

test("updateItem patches only the matching item, immutably", () => {
  const q = [{ id: "a", percent: 0 }, { id: "b", percent: 0 }];
  const q2 = updateItem(q, "b", { percent: 50 });
  assert.equal(q2[1].percent, 50);
  assert.equal(q[1].percent, 0);
  assert.equal(q2[0], q[0]);
});

test("removeItem drops the matching item", () => {
  const q = [{ id: "a" }, { id: "b" }];
  assert.deepEqual(removeItem(q, "a").map((i) => i.id), ["b"]);
});

test("clearFinished drops done/error/canceled, keeps the rest", () => {
  const q = [
    { id: "a", status: STATUS.DONE },
    { id: "b", status: STATUS.ERROR },
    { id: "c", status: STATUS.CANCELED },
    { id: "d", status: STATUS.QUEUED },
    { id: "e", status: STATUS.PAUSED },
    { id: "f", status: STATUS.RUNNING },
  ];
  assert.deepEqual(clearFinished(q).map((i) => i.id), ["d", "e", "f"]);
});

test("reconcile turns running (dead worker) into paused+resume", () => {
  const q = reconcile([
    { id: "a", status: STATUS.RUNNING, resume: false },
    { id: "b", status: STATUS.QUEUED, resume: false },
  ]);
  assert.equal(q[0].status, STATUS.PAUSED);
  assert.equal(q[0].resume, true);
  assert.equal(q[1].status, STATUS.QUEUED);
});

test("summarize counts by status", () => {
  const s = summarize([
    { status: STATUS.QUEUED }, { status: STATUS.QUEUED }, { status: STATUS.RUNNING },
  ]);
  assert.equal(s.queued, 2);
  assert.equal(s.running, 1);
  assert.equal(s.done, 0);
});

test("badgeFor: running percent > queued count > empty", () => {
  assert.equal(badgeFor([{ status: STATUS.RUNNING, percent: 42.3 }]).text, "42%");
  assert.equal(badgeFor([{ status: STATUS.QUEUED }, { status: STATUS.QUEUED }]).text, "2");
  assert.equal(badgeFor([{ status: STATUS.DONE }]).text, "");
});
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `cd /data/tyolab/node/reach-dl/ext && node --test`
Expected: FAIL — cannot find module `./queue.js`.

- [ ] **Step 4: Implement**

Create `ext/queue.js`:

```js
// Pure queue state machine — no chrome.* APIs, unit-tested with node --test.
// The service worker owns the queue (chrome.storage.session); the panel and
// badge render it. Statuses: queued -> running -> done|error, running ->
// paused (resume:true) -> queued, running -> canceled.

export const STATUS = {
  QUEUED: "queued",
  RUNNING: "running",
  PAUSED: "paused",
  DONE: "done",
  ERROR: "error",
  CANCELED: "canceled",
};

export function makeItem(url, title, now) {
  return {
    id: "q_" + now + "_" + Math.random().toString(36).slice(2, 8),
    url,
    title: title || "",
    addedAt: now,
    status: STATUS.QUEUED,
    percent: 0,
    path: null,
    error: null,
    resume: false,
  };
}

export function nextRunnable(queue) {
  return queue.find((it) => it.status === STATUS.QUEUED) || null;
}

export function updateItem(queue, id, patch) {
  return queue.map((it) => (it.id === id ? { ...it, ...patch } : it));
}

export function removeItem(queue, id) {
  return queue.filter((it) => it.id !== id);
}

const FINISHED = new Set([STATUS.DONE, STATUS.ERROR, STATUS.CANCELED]);

export function clearFinished(queue) {
  return queue.filter((it) => !FINISHED.has(it.status));
}

// An item left "running" means the service worker died mid-download: the
// native port died with it, the host killed yt-dlp, and the .part file on
// disk is resumable.
export function reconcile(queue) {
  return queue.map((it) =>
    it.status === STATUS.RUNNING ? { ...it, status: STATUS.PAUSED, resume: true } : it
  );
}

export function summarize(queue) {
  const s = { queued: 0, running: 0, paused: 0, done: 0, error: 0, canceled: 0 };
  for (const it of queue) s[it.status] = (s[it.status] || 0) + 1;
  return s;
}

export function badgeFor(queue) {
  const running = queue.find((it) => it.status === STATUS.RUNNING);
  if (running) return { text: Math.round(running.percent) + "%", color: "#888888" };
  const s = summarize(queue);
  if (s.queued > 0) return { text: String(s.queued), color: "#888888" };
  return { text: "", color: "#888888" };
}
```

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd /data/tyolab/node/reach-dl/ext && node --test`
Expected: all tests pass.

- [ ] **Step 6: Commit**

```bash
git add ext/package.json ext/queue.js ext/queue.test.js
git commit -m "feat(ext): pure queue state machine with node --test coverage"
```

---

### Task 6: Extension — shared error text module (`errors.js`)

**Files:**
- Create: `ext/errors.js` (extracted from `ext/background.js:74-97` so the panel can render the same messages)
- Test: `ext/errors.test.js`

- [ ] **Step 1: Write the failing tests**

Create `ext/errors.test.js`:

```js
import test from "node:test";
import assert from "node:assert/strict";
import { errorText } from "./errors.js";

test("reach-off tells the user to turn Reach on", () => {
  assert.match(errorText("reach-off", "", ""), /Turn TYO Reach ON/);
});

test("yt-dlp-missing points at install docs", () => {
  assert.match(errorText("yt-dlp-missing", "", ""), /yt-dlp isn't installed/);
});

test("bad-request says nothing to download", () => {
  assert.match(errorText("bad-request", "", ""), /Nothing to download/);
});

test("download-failed with HTTP error adds the yt-dlp -U hint and log path", () => {
  const msg = errorText("download-failed", "ERROR: HTTP Error 403: Forbidden", "/tmp/x.log");
  assert.match(msg, /403/);
  assert.match(msg, /yt-dlp -U/);
  assert.match(msg, /\/tmp\/x\.log/);
});

test("download-failed without HTTP marker omits the -U hint", () => {
  const msg = errorText("download-failed", "ERROR: no video found", "");
  assert.doesNotMatch(msg, /yt-dlp -U/);
});
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd /data/tyolab/node/reach-dl/ext && node --test`
Expected: FAIL — cannot find module `./errors.js`.

- [ ] **Step 3: Implement**

Create `ext/errors.js` — the bodies move verbatim from `background.js` (which loses them in Task 7):

```js
// User-facing error rendering, shared by the service worker (notifications)
// and the side panel (error rows). Codes come from host/types.go.

export const INSTALL_URL = "https://github.com/e-tang/reach-dl#install";

export function errorText(code, detail, logPath) {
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

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd /data/tyolab/node/reach-dl/ext && node --test`
Expected: all tests pass.

- [ ] **Step 5: Commit**

```bash
git add ext/errors.js ext/errors.test.js
git commit -m "feat(ext): extract shared error-text module"
```

---

### Task 7: Extension — manifest + service worker becomes the queue owner

**Files:**
- Modify: `ext/manifest.json`
- Modify: `ext/background.js` (full rewrite)

- [ ] **Step 1: Update the manifest**

Replace `ext/manifest.json` with:

```json
{
  "manifest_version": 3,
  "name": "reach-dl",
  "version": "0.2.0",
  "description": "Save the video you're watching — locally, through your TYO Reach proxy, with your own login.",
  "permissions": ["cookies", "nativeMessaging", "notifications", "storage", "sidePanel", "contextMenus"],
  "host_permissions": ["<all_urls>"],
  "background": { "service_worker": "background.js", "type": "module" },
  "action": { "default_title": "Save this video with reach-dl" },
  "side_panel": { "default_path": "panel.html" },
  "icons": { "48": "icons/icon48.png", "128": "icons/icon128.png" }
}
```

(New: `storage`, `sidePanel`, `contextMenus` permissions; module service worker; `side_panel`; version bump to 0.2.0.)

- [ ] **Step 2: Rewrite `ext/background.js`**

Replace the whole file:

```js
// Service worker: owns the download queue. Single source of truth is
// chrome.storage.session (survives worker restarts, dies with the browser —
// by design, see docs/STATE.md §7 decision 1). The side panel is a pure view;
// it sends {cmd,...} runtime messages handled here.
//
// One native connection per download attempt. Pause/cancel = disconnect the
// port; the host sees stdin EOF and SIGINTs the yt-dlp process group, keeping
// the .part file. Resume re-enqueues with continue:true. Cookies are read
// fresh at dispatch (never stored). Wire strings mirror host/types.go.

import {
  STATUS, makeItem, nextRunnable, updateItem, removeItem,
  clearFinished, reconcile, badgeFor,
} from "./queue.js";
import { errorText, INSTALL_URL } from "./errors.js";

const HOST = "com.e_tang.reach_dl";
const MENU_ID = "reach-dl-save";

// --- queue storage -----------------------------------------------------
// Mutations run through a promise chain so concurrent events (port messages,
// panel commands) can't interleave their read-modify-write on storage.

let chain = Promise.resolve();

function mutateQueue(fn) {
  const next = chain.then(async () => {
    const { queue = [] } = await chrome.storage.session.get("queue");
    const updated = fn(queue);
    if (updated) {
      await chrome.storage.session.set({ queue: updated });
      applyBadge(updated);
    }
  });
  chain = next.catch(() => {});
  return next;
}

function applyBadge(queue) {
  const b = badgeFor(queue);
  chrome.action.setBadgeText({ text: b.text });
  chrome.action.setBadgeBackgroundColor({ color: b.color });
}

// --- active download ---------------------------------------------------
// In-memory only: if the worker dies, the port dies with it, the host kills
// yt-dlp, and boot() reconciles the stale "running" item to paused.

let active = null; // { id, port } — port is null until connectNative succeeds

async function pump() {
  if (active) return;
  let item = null;
  // Claim the item inside the serialized mutation: mutateQueue runs its fns
  // one at a time, so checking `active` and setting it in the same sync fn
  // makes the claim atomic — two concurrent pump() calls can't both take it.
  await mutateQueue((queue) => {
    if (active) return null;
    item = nextRunnable(queue);
    if (!item) return null;
    active = { id: item.id, port: null };
    return updateItem(queue, item.id, { status: STATUS.RUNNING, percent: 0 });
  });
  if (!item || !active || active.id !== item.id) return;
  const fail = (detail) => {
    active = null;
    return mutateQueue((q) => updateItem(q, item.id, {
      status: STATUS.ERROR,
      error: { code: "internal", detail, logPath: "" },
    })).then(pump);
  };

  let cookies = [];
  try {
    const all = await chrome.cookies.getAll({ url: item.url });
    cookies = all.map((c) => ({
      domain: c.domain, name: c.name, value: c.value, path: c.path,
      secure: c.secure, hostOnly: c.hostOnly, httpOnly: c.httpOnly,
      expirationDate: c.expirationDate, session: c.session,
    }));
  } catch (e) {
    return fail("Couldn't read cookies: " + e.message);
  }

  // The user may have paused/canceled during the cookie read; the claim is
  // gone then, and starting the host would orphan the download.
  if (!active || active.id !== item.id) return;

  let port;
  try {
    port = chrome.runtime.connectNative(HOST);
  } catch (e) {
    return fail("Native host not installed. Setup: " + INSTALL_URL);
  }
  active.port = port;

  port.onMessage.addListener((msg) => onHostMessage(item.id, msg));
  port.onDisconnect.addListener(() => onHostDisconnect(item.id));

  port.postMessage({
    url: item.url,
    cookies,
    userAgent: navigator.userAgent,
    continue: !!item.resume,
  });
}

function onHostMessage(id, msg) {
  if (msg.type === "progress") {
    mutateQueue((q) => updateItem(q, id, {
      percent: Number.isFinite(msg.percent) ? msg.percent : 0,
    }));
  } else if (msg.type === "done") {
    finish(id, { status: STATUS.DONE, percent: 100, path: msg.path || "" });
    notify("Saved to Downloads", msg.path || "");
  } else if (msg.type === "error") {
    finish(id, {
      status: STATUS.ERROR,
      error: { code: msg.code || "", detail: msg.detail || "", logPath: msg.logPath || "" },
    });
    if (msg.logPath) chrome.storage.session.set({ logPath: msg.logPath });
    notify("reach-dl", errorText(msg.code, msg.detail, msg.logPath));
  }
}

// finish handles a terminal host message for the active item.
function finish(id, patch) {
  const a = active;
  if (a && a.id === id) {
    active = null;
    if (a.port) { try { a.port.disconnect(); } catch (e) { /* already gone */ } }
  }
  mutateQueue((q) => updateItem(q, id, patch)).then(pump);
}

// onHostDisconnect fires only when the HOST side goes away unexpectedly
// (self-initiated disconnects don't fire it, and finish() clears `active`
// before disconnecting, so normal completion returns early here).
function onHostDisconnect(id) {
  if (!active || active.id !== id) return;
  active = null;
  const err = chrome.runtime.lastError && chrome.runtime.lastError.message;
  const detail = "Host disconnected. " + (err || "Is it installed? " + INSTALL_URL);
  notify("reach-dl", detail);
  mutateQueue((q) => updateItem(q, id, {
    status: STATUS.ERROR,
    error: { code: "internal", detail, logPath: "" },
  })).then(pump);
}

// --- commands (from the panel, the toolbar, the context menu) -----------

async function enqueue(url, title) {
  if (!url || !/^https?:/i.test(url)) {
    notify("reach-dl", "No downloadable page in this tab.");
    return;
  }
  await mutateQueue((q) => {
    const dup = q.find((it) => it.url === url &&
      (it.status === STATUS.QUEUED || it.status === STATUS.RUNNING));
    return dup ? null : q.concat(makeItem(url, title, Date.now()));
  });
  return pump();
}

// pause keeps the .part for resume; cancel just stops. Both work on the
// active item (disconnect -> host kills yt-dlp) or a queued one (pure state).
function pauseOrCancel(id, intent) {
  if (active && active.id === id) {
    const a = active;
    active = null;
    if (a.port) { try { a.port.disconnect(); } catch (e) { /* already gone */ } }
  }
  const patch = intent === "pause"
    ? { status: STATUS.PAUSED, resume: true }
    : { status: STATUS.CANCELED };
  return mutateQueue((q) => updateItem(q, id, patch)).then(pump);
}

chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
  handleCommand(msg).then(() => sendResponse({ ok: true }));
  return true;
});

async function handleCommand(msg) {
  switch (msg.cmd) {
    case "enqueue":
      return enqueue(msg.url, msg.title);
    case "pause":
      return pauseOrCancel(msg.id, "pause");
    case "cancel":
      return pauseOrCancel(msg.id, "cancel");
    case "resume":
    case "retry":
      await mutateQueue((q) =>
        updateItem(q, msg.id, { status: STATUS.QUEUED, resume: true, error: null }));
      return pump();
    case "remove":
      if (active && active.id === msg.id) return; // panel never offers this
      return mutateQueue((q) => removeItem(q, msg.id));
    case "clearFinished":
      return mutateQueue((q) => clearFinished(q));
  }
}

// --- entry points --------------------------------------------------------

chrome.action.onClicked.addListener((tab) => {
  // sidePanel.open must be called inside the user gesture — no await first.
  if (tab && tab.windowId !== undefined) {
    chrome.sidePanel.open({ windowId: tab.windowId }).catch(() => {});
  }
  enqueue(tab && tab.url, tab && tab.title);
});

chrome.runtime.onInstalled.addListener(() => {
  chrome.contextMenus.create({
    id: MENU_ID,
    title: "Save with reach-dl",
    contexts: ["page", "link", "video"],
  });
});

chrome.contextMenus.onClicked.addListener((info, tab) => {
  if (info.menuItemId !== MENU_ID) return;
  if (tab && tab.windowId !== undefined) {
    chrome.sidePanel.open({ windowId: tab.windowId }).catch(() => {});
  }
  enqueue(info.linkUrl || info.srcUrl || info.pageUrl, tab && tab.title);
});

function notify(title, message) {
  chrome.notifications.create({
    type: "basic",
    iconUrl: "icons/icon128.png",
    title,
    message: message || "",
  });
}

// Boot: reconcile items orphaned by a worker restart, then resume pumping.
async function boot() {
  await mutateQueue((q) => reconcile(q));
  return pump();
}
boot();
```

> **Amended during execution (final review):** the landed code always sends `continue: true` — see the spec's execution notes; `resume` remains the state-machine flag only. Fire-and-forget promise tails got `.catch(console.error)`, and resume/retry now guard the item's current status.

- [ ] **Step 3: Verify syntax and existing tests**

Run: `cd /data/tyolab/node/reach-dl/ext && node --check background.js && node --test`
Expected: no syntax errors; queue/errors tests still pass.

- [ ] **Step 4: Commit**

```bash
git add ext/manifest.json ext/background.js
git commit -m "feat(ext): service worker owns a session queue; side panel + context menu entry points"
```

---

### Task 8: Extension — side panel view

**Files:**
- Create: `ext/panel.html`
- Create: `ext/panel.css`
- Create: `ext/panel.js`

- [ ] **Step 1: Create `ext/panel.html`**

```html
<!DOCTYPE html>
<html>
<head>
  <meta charset="utf-8">
  <title>reach-dl</title>
  <link rel="stylesheet" href="panel.css">
</head>
<body>
  <header>
    <h1>reach-dl</h1>
    <div id="summary"></div>
  </header>
  <ul id="list"></ul>
  <footer>
    <button id="clear">Clear finished</button>
    <div id="logpath"></div>
  </footer>
  <script type="module" src="panel.js"></script>
</body>
</html>
```

- [ ] **Step 2: Create `ext/panel.css`**

```css
* { box-sizing: border-box; margin: 0; }
body {
  font: 13px/1.4 system-ui, sans-serif;
  color: #222;
  display: flex;
  flex-direction: column;
  height: 100vh;
}
header { padding: 10px 12px; border-bottom: 1px solid #ddd; }
h1 { font-size: 14px; }
#summary { color: #666; margin-top: 2px; }
#list { list-style: none; padding: 0; overflow-y: auto; flex: 1; }
.item { padding: 10px 12px; border-bottom: 1px solid #eee; }
.title {
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.status { color: #555; margin: 3px 0; white-space: pre-line; word-break: break-all; }
.item.error .status { color: #b32020; }
.item.done .status { color: #1c7c1c; }
.bar { height: 5px; background: #eee; border-radius: 3px; overflow: hidden; margin: 4px 0; }
.fill { height: 100%; background: #4a7dcf; }
.controls { margin-top: 4px; display: flex; gap: 6px; }
.controls button, footer button {
  font: inherit;
  padding: 2px 10px;
  border: 1px solid #bbb;
  border-radius: 4px;
  background: #fafafa;
  cursor: pointer;
}
.controls button:hover, footer button:hover { background: #eee; }
footer { padding: 8px 12px; border-top: 1px solid #ddd; }
#logpath { color: #888; margin-top: 6px; user-select: all; word-break: break-all; }
```

> **Amended during execution:** the landed panel.js additionally surfaces `{ok:false}` command responses (added to background.js by the Task 7 review) via a `showCommandError` helper that paints the summary line red until the next queue render; panel.css gained the matching `#summary.error` rule.

- [ ] **Step 3: Create `ext/panel.js`**

```js
// Side panel: renders the queue from chrome.storage.session and sends
// {cmd,id} commands to the service worker. No state of its own.

import { STATUS, summarize } from "./queue.js";
import { errorText } from "./errors.js";

const list = document.getElementById("list");
const summary = document.getElementById("summary");
const logpath = document.getElementById("logpath");

function send(cmd, id) {
  chrome.runtime.sendMessage({ cmd, id });
}

document.getElementById("clear").addEventListener("click", () => send("clearFinished"));

chrome.storage.onChanged.addListener((changes, area) => {
  if (area !== "session") return;
  if (changes.queue) render(changes.queue.newValue || []);
  if (changes.logPath) logpath.textContent = "Log: " + changes.logPath.newValue;
});

async function load() {
  const { queue = [], logPath = "" } = await chrome.storage.session.get(["queue", "logPath"]);
  render(queue);
  if (logPath) logpath.textContent = "Log: " + logPath;
}

function render(queue) {
  const s = summarize(queue);
  const parts = [];
  if (s.running) parts.push(s.running + " downloading");
  if (s.queued) parts.push(s.queued + " queued");
  if (s.paused) parts.push(s.paused + " paused");
  summary.textContent = queue.length
    ? parts.join(" · ") || "idle"
    : "Queue is empty — click the toolbar button on a video page.";
  list.replaceChildren(...queue.map(row));
}

function row(item) {
  const li = document.createElement("li");
  li.className = "item " + item.status;

  const title = document.createElement("div");
  title.className = "title";
  title.textContent = item.title || hostOf(item.url);
  title.title = item.url;
  li.appendChild(title);

  const status = document.createElement("div");
  status.className = "status";
  status.textContent = statusText(item);
  li.appendChild(status);

  if (item.status === STATUS.RUNNING) {
    const bar = document.createElement("div");
    bar.className = "bar";
    const fill = document.createElement("div");
    fill.className = "fill";
    fill.style.width = Math.max(0, Math.min(100, item.percent)) + "%";
    bar.appendChild(fill);
    li.appendChild(bar);
  }

  li.appendChild(controls(item));
  return li;
}

function statusText(item) {
  switch (item.status) {
    case STATUS.QUEUED: return "Queued";
    case STATUS.RUNNING: return Math.round(item.percent) + "%";
    case STATUS.PAUSED: return "Paused — resumable";
    case STATUS.DONE: return "Saved: " + (item.path || "");
    case STATUS.CANCELED: return "Canceled";
    case STATUS.ERROR: {
      const e = item.error || {};
      return errorText(e.code, e.detail, e.logPath);
    }
    default: return item.status;
  }
}

function controls(item) {
  const div = document.createElement("div");
  div.className = "controls";
  const btn = (label, cmd) => {
    const b = document.createElement("button");
    b.textContent = label;
    b.addEventListener("click", () => send(cmd, item.id));
    div.appendChild(b);
  };
  switch (item.status) {
    case STATUS.RUNNING: btn("Pause", "pause"); btn("Cancel", "cancel"); break;
    case STATUS.PAUSED: btn("Resume", "resume"); btn("Remove", "remove"); break;
    case STATUS.ERROR: btn("Retry", "retry"); btn("Remove", "remove"); break;
    case STATUS.QUEUED: btn("Remove", "remove"); break;
    default: btn("Remove", "remove");
  }
  return div;
}

function hostOf(url) {
  try { return new URL(url).hostname; } catch (e) { return url; }
}

load();
```

- [ ] **Step 4: Verify syntax and tests**

Run: `cd /data/tyolab/node/reach-dl/ext && node --check panel.js && node --test`
Expected: no syntax errors; all tests pass.

- [ ] **Step 5: Commit**

```bash
git add ext/panel.html ext/panel.css ext/panel.js
git commit -m "feat(ext): side panel — queue rows, progress, pause/resume/cancel controls"
```

---

### Task 9: Docs — README + STATE.md

**Files:**
- Modify: `README.md`
- Modify: `docs/STATE.md`

- [ ] **Step 1: Update README.md**

Update the usage section to describe: the toolbar button now opens the side panel and enqueues the current tab; the "Save with reach-dl" context-menu entry; downloads run one at a time; Pause keeps a `.part` file in `~/Downloads` and Resume continues it; the queue lives for the browser session — after a browser restart, re-add the URL and the download resumes from the `.part` file; canceling keeps the `.part` (reach-dl never deletes files). Keep the existing install and troubleshooting sections; the log-path and `yt-dlp -U` guidance is unchanged.

- [ ] **Step 2: Update docs/STATE.md**

- §2: describe the side-panel/queue architecture (SW owns queue in `chrome.storage.session`, one native connection per download, pause = disconnect → host SIGINTs the process group).
- §3: add the new files (`ext/queue.js`, `ext/errors.js`, `ext/panel.*`, `ext/package.json`, `ext/*.test.js`, `host/serve.go`).
- §4: add `continue` to the Request example; note the one-request-per-connection lifecycle and kill-on-EOF.
- §5: add `cd ext && node --test` to the test commands.
- §6: add this pass as item 3 with links to the spec and this plan.
- §7: replace the "deferred" content with the *new* next steps (quality/format selection spec, detection badge) since the panel round is now built.
- Update "Last updated" and the push-state line.

- [ ] **Step 3: Commit**

```bash
git add README.md docs/STATE.md
git commit -m "docs: side panel + queue usage; update STATE.md"
```

---

### Task 10: Final verification + merge

- [ ] **Step 1: Full verification**

```bash
cd /data/tyolab/node/reach-dl/host && gofmt -l . && go vet ./... && go test -race ./...
cd /data/tyolab/node/reach-dl/ext && node --test && node --check background.js && node --check panel.js
cd /data/tyolab/node/reach-dl/host && go build -o reach-dl-host . && rm reach-dl-host
```

Expected: no gofmt output, vet clean, all Go tests PASS race-clean, all node tests pass, host builds. (The built binary is gitignored — the build/rm is only a compile check.)

- [ ] **Step 2: Merge to main (no push)**

Use superpowers:finishing-a-development-branch. Default per repo convention:

```bash
git checkout main && git merge --no-ff feat/side-panel-queue -m "Merge branch 'feat/side-panel-queue': side panel, queue, pause/resume"
```

Do NOT push — publishing is the user's call (STATE.md).

- [ ] **Step 3: Note the manual smoke test for the user**

The end-to-end browser test needs a GUI (STATE.md §5): reload the unpacked extension (the manifest changed — a full reload, and re-run `install/install-host.sh <EXTENSION_ID>` to rebuild the host binary), then: enqueue two videos → sequential downloads; pause mid-download → `.part` in `~/Downloads` → resume completes it; cancel; error row shows the real error + log path; context menu works; downloads continue with the panel closed.

---

## Verification notes for the executor

- Host tests spawn real subprocesses (`/bin/sh`) — they need a Unix environment; `syscall.Setpgid`/`syscall.Kill` are Unix-only, which matches the project (installer is a shell script; no Windows support today).
- `chrome.storage.session` is only visible to extension contexts (SW + panel) by default — no `setAccessLevel` call needed since the panel is an extension page.
- If `chrome.sidePanel.open()` rejects when called from `action.onClicked` on the target Chromium version, the documented fallback (spec §5) is `chrome.sidePanel.setPanelBehavior({ openPanelOnActionClick: true })` at boot plus keeping the enqueue in `onClicked`; verify during the manual smoke test.
- Wire-string sync check (STATE.md §9): `progress|done|error`, `continue`, and the error codes in `ext/` must match `host/types.go` constants exactly.
