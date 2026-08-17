# Parallel Downloads Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make the reach-dl download queue's concurrency configurable — sequential (today's behavior), per-site-serial/cross-site-parallel, or fully parallel with a user-set cap — via two new panel toggles.

**Architecture:** `ext/background.js`'s single `active` variable becomes an `activeDownloads` Map keyed by item id, so more than one native connection/`yt-dlp` process can run at once. `ext/queue.js` gains three pure helpers (`hostnameOf`, extended `nextRunnable`, `clampMaxConcurrent`) that encode the site-grouping and capacity rules, shared by both `background.js` and `panel.js`. `host/logging.go` gets an `flock` around its stat/truncate/append sequence, because parallel host processes can now genuinely race on the shared log file (previously impossible with one process at a time).

**Tech Stack:** Chrome MV3 extension (vanilla JS, ES modules, `node --test`), Go native-messaging host (`go test -race`).

Full design: `docs/superpowers/specs/2026-08-17-reach-dl-parallel-downloads-design.md`

---

### Task 1: `queue.js` — site grouping + concurrency helpers

**Files:**
- Modify: `ext/queue.js`
- Test: `ext/queue.test.js`

- [ ] **Step 1: Write the failing tests**

Add to `ext/queue.test.js` (after the existing `nextRunnable` test, before `updateItem`'s):

```js
test("hostnameOf extracts the hostname", () => {
  assert.equal(hostnameOf("https://example.com/watch?v=1"), "example.com");
  assert.equal(hostnameOf("https://sub.example.com/x"), "sub.example.com");
});

test("hostnameOf falls back to the raw value on a malformed URL", () => {
  assert.equal(hostnameOf("not-a-url"), "not-a-url");
});

test("nextRunnable skips a queued item whose hostname is already running", () => {
  const q = [
    { id: "a", status: STATUS.QUEUED, url: "https://site-a.com/1" },
    { id: "b", status: STATUS.QUEUED, url: "https://site-b.com/1" },
  ];
  const running = new Set(["site-a.com"]);
  assert.equal(nextRunnable(q, running).id, "b");
});

test("nextRunnable with an empty running set behaves like the default", () => {
  const q = [
    { id: "a", status: STATUS.QUEUED, url: "https://site-a.com/1" },
  ];
  assert.equal(nextRunnable(q, new Set()).id, "a");
  assert.equal(nextRunnable(q).id, "a");
});

test("nextRunnable returns null when every queued item's hostname is running", () => {
  const q = [{ id: "a", status: STATUS.QUEUED, url: "https://site-a.com/1" }];
  assert.equal(nextRunnable(q, new Set(["site-a.com"])), null);
});

test("clampMaxConcurrent bounds to 1-20 and rounds", () => {
  assert.equal(clampMaxConcurrent(6), 6);
  assert.equal(clampMaxConcurrent(0), 1);
  assert.equal(clampMaxConcurrent(-5), 1);
  assert.equal(clampMaxConcurrent(50), 20);
  assert.equal(clampMaxConcurrent(3.7), 4);
  assert.equal(clampMaxConcurrent(NaN), 6);
  assert.equal(clampMaxConcurrent(undefined), 6);
});
```

Update the import line at the top of `ext/queue.test.js` to pull in the new exports:

```js
import {
  STATUS, makeItem, nextRunnable, updateItem, removeItem,
  clearFinished, reconcile, summarize, badgeFor, hostnameOf, clampMaxConcurrent,
} from "./queue.js";
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `cd ext && node --test`
Expected: FAIL — `hostnameOf is not defined` / `clampMaxConcurrent is not defined` (import errors), and the new `nextRunnable(q, running)` tests fail since the second parameter doesn't exist yet.

- [ ] **Step 3: Implement `hostnameOf`, extend `nextRunnable`, add `clampMaxConcurrent`**

In `ext/queue.js`, replace:

```js
export function nextRunnable(queue) {
  return queue.find((it) => it.status === STATUS.QUEUED) || null;
}
```

with:

```js
export function hostnameOf(url) {
  try {
    return new URL(url).hostname;
  } catch (e) {
    return url;
  }
}

// runningHostnames: hostnames of currently-running items to skip over — used
// for per-site-serial/cross-site-parallel mode. Empty (default) preserves the
// original "first queued item, period" behavior.
export function nextRunnable(queue, runningHostnames = new Set()) {
  return queue.find((it) =>
    it.status === STATUS.QUEUED && !runningHostnames.has(hostnameOf(it.url))
  ) || null;
}

// Bounds the "full parallel" concurrency cap to a sane range; used by both
// the service worker (enforcing it) and the panel (clamping the number input).
export function clampMaxConcurrent(n) {
  const v = Number.isFinite(n) ? Math.round(n) : 6;
  return Math.min(20, Math.max(1, v));
}
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `cd ext && node --test`
Expected: PASS, all tests green (existing + new).

- [ ] **Step 5: Commit**

```bash
git add ext/queue.js ext/queue.test.js
git commit -m "feat(ext): site-grouping and concurrency-cap helpers in queue.js"
```

---

### Task 2: `queue.js` — `badgeFor` shows a count when more than one item is running

**Files:**
- Modify: `ext/queue.js`
- Test: `ext/queue.test.js`

- [ ] **Step 1: Write the failing test**

Add to `ext/queue.test.js`:

```js
test("badgeFor shows the running count (not a percent) when more than one is running", () => {
  const q = [
    { status: STATUS.RUNNING, percent: 10 },
    { status: STATUS.RUNNING, percent: 90 },
    { status: STATUS.QUEUED },
  ];
  assert.equal(badgeFor(q).text, "3");
});

test("badgeFor still shows percent when exactly one is running", () => {
  assert.equal(badgeFor([{ status: STATUS.RUNNING, percent: 55 }]).text, "55%");
});
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `cd ext && node --test`
Expected: FAIL — the three-running-items case currently returns the first running item's percent ("10%"), not "3".

- [ ] **Step 3: Implement the multi-running branch**

In `ext/queue.js`, replace:

```js
export function badgeFor(queue) {
  const running = queue.find((it) => it.status === STATUS.RUNNING);
  if (running) return { text: Math.round(running.percent) + "%", color: "#888888" };
  const s = summarize(queue);
  if (s.queued > 0) return { text: String(s.queued), color: "#888888" };
  return { text: "", color: "#888888" };
}
```

with:

```js
export function badgeFor(queue) {
  const running = queue.filter((it) => it.status === STATUS.RUNNING);
  if (running.length === 1) {
    return { text: Math.round(running[0].percent) + "%", color: "#888888" };
  }
  if (running.length > 1) return { text: String(running.length), color: "#888888" };
  const s = summarize(queue);
  if (s.queued > 0) return { text: String(s.queued), color: "#888888" };
  return { text: "", color: "#888888" };
}
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `cd ext && node --test`
Expected: PASS, all tests green.

- [ ] **Step 5: Commit**

```bash
git add ext/queue.js ext/queue.test.js
git commit -m "feat(ext): badgeFor shows a running count with multiple concurrent downloads"
```

---

### Task 3: `host/logging.go` — lock the log file against concurrent writers

**Files:**
- Modify: `host/logging.go`
- Test: `host/logging_test.go`

- [ ] **Step 1: Write the failing test**

Add to `host/logging_test.go`. First update its imports:

```go
import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)
```

Then add:

```go
func TestAppendLogConcurrentWritesDoNotCorrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reach-dl.log")
	const n = 20
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			AppendLog(path, fmt.Sprintf("line-%d\n", i))
		}(i)
	}
	wg.Wait()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) != n {
		t.Fatalf("expected %d complete, non-interleaved lines, got %d: %q", n, len(lines), data)
	}
	seen := map[string]bool{}
	for _, line := range lines {
		if seen[line] {
			t.Fatalf("duplicate/corrupted line %q in %q", line, data)
		}
		seen[line] = true
	}
}
```

- [ ] **Step 2: Run the test to verify it fails (or is flaky) under `-race`**

Run: `cd host && go test -race -run TestAppendLogConcurrentWritesDoNotCorrupt ./...`
Expected: FAIL or DATA RACE — the unlocked stat/truncate/append sequence can interleave under 20 concurrent goroutines (this may pass occasionally by luck; if it passes on a given run, that's expected flakiness of an unlocked race — proceed to Step 3 regardless).

- [ ] **Step 3: Lock the stat/truncate/append sequence**

Replace the full contents of `host/logging.go` with:

```go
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
```

- [ ] **Step 4: Run the full logging test suite, race-enabled**

Run: `cd host && go test -race -run TestAppendLog ./...`
Expected: PASS — all four existing tests (`TestAppendLogWritesAndAppends`, `TestAppendLogTruncatesWhenOverCap`, `TestAppendLogBestEffortDoesNotPanicOnBadPath`, `TestLogPathNonEmpty`) plus the new `TestAppendLogConcurrentWritesDoNotCorrupt`, race-clean.

- [ ] **Step 5: Run the full host suite to confirm nothing else broke**

Run: `cd host && gofmt -l . && go vet ./... && go test -race ./...`
Expected: `gofmt -l .` prints nothing (already formatted), `go vet` clean, all tests PASS.

- [ ] **Step 6: Commit**

```bash
git add host/logging.go host/logging_test.go
git commit -m "fix(host): flock the run-log against concurrent host processes"
```

---

### Task 4: `background.js` — concurrent download slots

**Files:**
- Modify: `ext/background.js`

No new automated tests here — `background.js` is exercised end-to-end via manual browser testing (Task 6), consistent with how it's tested today (`chrome.*` APIs aren't mocked; `queue.js`/`errors.js` are the pieces pulled out specifically to be unit-testable). Verification for this task is a syntax check plus the full `ext` suite to confirm the `queue.js` contract it depends on didn't regress.

- [ ] **Step 1: Replace the active-download tracking and `pump()`**

In `ext/background.js`, update the import line:

```js
import {
  STATUS, makeItem, nextRunnable, updateItem, removeItem,
  clearFinished, reconcile, badgeFor, hostnameOf, clampMaxConcurrent,
} from "./queue.js";
```

Replace the entire block from `// --- active download ---` through the end of `pump()` (i.e. from the `// --- active download ---` comment down to the closing `}` of the original `pump` function) with:

```js
// --- active downloads ----------------------------------------------------
// In-memory only: if the worker dies, every open port dies with it, the host
// kills each yt-dlp child, and boot() reconciles the stale "running" items to
// paused. Keyed by item id so any number of downloads can be active at once.

const activeDownloads = new Map(); // id -> { id, port, hostname } — port null until connectNative succeeds

// capacity: how many downloads may run at once. blockSameSite: whether a
// queued item must wait for a same-hostname item to finish before starting.
async function concurrencySettings() {
  const { parallel = true, fullParallel = false, maxConcurrent = 6 } =
    await chrome.storage.local.get(["parallel", "fullParallel", "maxConcurrent"]);
  const capacity = !parallel ? 1 : fullParallel ? clampMaxConcurrent(maxConcurrent) : Infinity;
  const blockSameSite = parallel && !fullParallel;
  return { capacity, blockSameSite };
}

async function pump() {
  const { capacity, blockSameSite } = await concurrencySettings();
  if (activeDownloads.size >= capacity) return;
  let item = null;
  // Claim the item inside the serialized mutation: mutateQueue runs its fns
  // one at a time, so checking capacity/site and claiming in the same sync fn
  // makes the claim atomic — concurrent pump() calls can't double-claim.
  try {
    await mutateQueue((queue) => {
      if (activeDownloads.size >= capacity) return null;
      const runningHostnames = blockSameSite
        ? new Set([...activeDownloads.values()].map((a) => a.hostname))
        : new Set();
      item = nextRunnable(queue, runningHostnames);
      if (!item) return null;
      activeDownloads.set(item.id, { id: item.id, port: null, hostname: hostnameOf(item.url) });
      return updateItem(queue, item.id, { status: STATUS.RUNNING, percent: 0 });
    });
  } catch (e) {
    // Claim write failed: release the claim so the pump isn't silently wedged.
    const claimed = item && activeDownloads.get(item.id);
    if (claimed && claimed.port === null) activeDownloads.delete(item.id);
    throw e;
  }
  if (!item || !activeDownloads.has(item.id)) return;

  // A claimed slot may leave room for another (different-site, or under the
  // full-parallel cap) — try to fill it right away rather than waiting for
  // this download to finish.
  pump().catch(console.error);

  const fail = (detail) => {
    activeDownloads.delete(item.id);
    notify("reach-dl", detail);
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

  let downloadDir = "";
  let useReach = true; // absent = true: existing users stay proxied
  try {
    ({ downloadDir = "", useReach = true } =
      await chrome.storage.local.get(["downloadDir", "useReach"]));
  } catch (e) {
    return fail("Couldn't read settings: " + e.message);
  }
  const dir = (downloadDir || "").trim();

  // The user may have paused/canceled during the cookie read; the claim is
  // gone then, and starting the host would orphan the download.
  if (!activeDownloads.has(item.id)) return;

  let port;
  try {
    port = chrome.runtime.connectNative(HOST);
  } catch (e) {
    return fail("Native host not installed. Setup: " + INSTALL_URL);
  }
  activeDownloads.get(item.id).port = port;

  port.onMessage.addListener((msg) => onHostMessage(item.id, msg));
  port.onDisconnect.addListener(() => onHostDisconnect(item.id));

  port.postMessage({
    url: item.url,
    cookies,
    userAgent: navigator.userAgent,
    // Always resume an existing .part (yt-dlp's default, but a user's
    // --no-continue config would otherwise silently break the re-add-after-
    // browser-restart resume story the README promises).
    continue: true,
    ...(dir ? { dir } : {}),
    ...(useReach === false ? { direct: true } : {}),
  });
}
```

- [ ] **Step 2: Update `onHostMessage`'s neighbors — `finish` and `onHostDisconnect`**

Replace:

```js
// finish handles a terminal host message for the active item.
function finish(id, patch) {
  const a = active;
  if (a && a.id === id) {
    active = null;
    if (a.port) { try { a.port.disconnect(); } catch (e) { /* already gone */ } }
  }
  mutateQueue((q) => updateItem(q, id, patch)).then(pump).catch(console.error);
}

// onHostDisconnect fires only when the HOST side goes away unexpectedly
// (self-initiated disconnects don't fire it, and finish() clears `active`
// before disconnecting, so normal completion returns early here).
function onHostDisconnect(id) {
  const err = chrome.runtime.lastError && chrome.runtime.lastError.message;
  if (!active || active.id !== id) return;
  active = null;
  const needsInstallHint = !err || /not found|not installed/i.test(err);
  const detail = "Host disconnected. " + (err || "") +
    (needsInstallHint ? " Is it installed? " + INSTALL_URL : "");
  notify("reach-dl", detail);
  mutateQueue((q) => updateItem(q, id, {
    status: STATUS.ERROR,
    error: { code: "internal", detail, logPath: "" },
  })).then(pump).catch(console.error);
}
```

with:

```js
// finish handles a terminal host message for the given item.
function finish(id, patch) {
  const a = activeDownloads.get(id);
  if (a) {
    activeDownloads.delete(id);
    if (a.port) { try { a.port.disconnect(); } catch (e) { /* already gone */ } }
  }
  mutateQueue((q) => updateItem(q, id, patch)).then(pump).catch(console.error);
}

// onHostDisconnect fires only when the HOST side goes away unexpectedly
// (self-initiated disconnects don't fire it, and finish() clears the item
// from activeDownloads before disconnecting, so normal completion returns
// early here).
function onHostDisconnect(id) {
  const err = chrome.runtime.lastError && chrome.runtime.lastError.message;
  if (!activeDownloads.has(id)) return;
  activeDownloads.delete(id);
  const needsInstallHint = !err || /not found|not installed/i.test(err);
  const detail = "Host disconnected. " + (err || "") +
    (needsInstallHint ? " Is it installed? " + INSTALL_URL : "");
  notify("reach-dl", detail);
  mutateQueue((q) => updateItem(q, id, {
    status: STATUS.ERROR,
    error: { code: "internal", detail, logPath: "" },
  })).then(pump).catch(console.error);
}
```

- [ ] **Step 3: Update `pauseOrCancel` and the `remove` command handler**

Replace:

```js
// pause keeps the .part for resume; cancel just stops. Both work on the
// active item (disconnect -> host kills yt-dlp) or a queued one (pure state).
// The active check runs inside the serialized mutation — the same chain
// pump() claims in — so a command can't slip between claim and connect.
function pauseOrCancel(id, intent) {
  const patch = intent === "pause"
    ? { status: STATUS.PAUSED, resume: true }
    : { status: STATUS.CANCELED };
  return mutateQueue((q) => {
    if (active && active.id === id) {
      const a = active;
      active = null;
      if (a.port) { try { a.port.disconnect(); } catch (e) { /* already gone */ } }
    }
    return updateItem(q, id, patch);
  }).then(pump);
}
```

with:

```js
// pause keeps the .part for resume; cancel just stops. Both work on an active
// item (disconnect -> host kills yt-dlp) or a queued one (pure state). The
// activeDownloads check runs inside the serialized mutation — the same chain
// pump() claims in — so a command can't slip between claim and connect.
function pauseOrCancel(id, intent) {
  const patch = intent === "pause"
    ? { status: STATUS.PAUSED, resume: true }
    : { status: STATUS.CANCELED };
  return mutateQueue((q) => {
    const a = activeDownloads.get(id);
    if (a) {
      activeDownloads.delete(id);
      if (a.port) { try { a.port.disconnect(); } catch (e) { /* already gone */ } }
    }
    return updateItem(q, id, patch);
  }).then(pump);
}
```

Then, in `handleCommand`, replace:

```js
    case "remove":
      return mutateQueue((q) => {
        if (active && active.id === msg.id) return null; // panel never offers this
        return removeItem(q, msg.id);
      });
```

with:

```js
    case "remove":
      return mutateQueue((q) => {
        if (activeDownloads.has(msg.id)) return null; // panel never offers this
        return removeItem(q, msg.id);
      });
```

- [ ] **Step 4: Confirm no stray references to the old `active` variable remain**

Run: `cd ext && grep -n "\bactive\b" background.js`
Expected: no output (every reference is now `activeDownloads`).

- [ ] **Step 5: Syntax-check and run the ext suite**

Run: `cd ext && node --check background.js && node --test`
Expected: `node --check` prints nothing (valid syntax); `node --test` PASS (all `queue.js`/`errors.js` tests — `background.js` itself has no unit tests, consistent with today).

- [ ] **Step 6: Commit**

```bash
git add ext/background.js
git commit -m "feat(ext): concurrent download slots — per-site-serial or full-parallel-with-cap"
```

---

### Task 5: Panel UI — the two new toggles

**Files:**
- Modify: `ext/panel.html`
- Modify: `ext/panel.css`
- Modify: `ext/panel.js`

- [ ] **Step 1: Add the checkboxes to the footer**

In `ext/panel.html`, replace:

```html
    <label id="usereach">
      <input id="reach" type="checkbox" checked>
      Download through TYO Reach
    </label>
    <label id="saveto">
```

with:

```html
    <label id="usereach">
      <input id="reach" type="checkbox" checked>
      Download through TYO Reach
    </label>
    <label id="parallel">
      <input id="parallelToggle" type="checkbox" checked>
      Download in parallel across sites
    </label>
    <label id="fullparallel">
      <input id="fullParallelToggle" type="checkbox">
      Full parallel (ignore site) — max
      <input id="maxConcurrent" type="number" min="1" max="20" value="6">
      concurrent
    </label>
    <label id="saveto">
```

- [ ] **Step 2: Style the new rows**

Append to `ext/panel.css`:

```css
#parallel { display: flex; align-items: center; gap: 6px; margin-bottom: 6px; color: #555; }
#fullparallel { display: flex; align-items: center; gap: 6px; margin: 0 0 8px 20px; color: #555; }
#fullparallel.disabled { opacity: 0.5; }
#fullparallel input[type="number"] {
  width: 42px;
  font: inherit;
  padding: 2px 4px;
  border: 1px solid #bbb;
  border-radius: 4px;
}
```

- [ ] **Step 3: Wire the checkboxes in `panel.js`**

In `ext/panel.js`, update the import line:

```js
import { STATUS, summarize, clampMaxConcurrent } from "./queue.js";
```

Add DOM references alongside the existing ones (after the `reachInput` line):

```js
const parallelInput = document.getElementById("parallelToggle");
const fullParallelInput = document.getElementById("fullParallelToggle");
const fullParallelRow = document.getElementById("fullparallel");
const maxConcurrentInput = document.getElementById("maxConcurrent");
```

Add, after the existing `reachInput.addEventListener(...)` block:

```js
function updateFullParallelEnabled() {
  const enabled = parallelInput.checked;
  fullParallelInput.disabled = !enabled;
  maxConcurrentInput.disabled = !enabled || !fullParallelInput.checked;
  fullParallelRow.classList.toggle("disabled", !enabled);
}

parallelInput.addEventListener("change", () => {
  updateFullParallelEnabled();
  chrome.storage.local.set({ parallel: parallelInput.checked })
    .catch((e) => showCommandError(e.message));
});

fullParallelInput.addEventListener("change", () => {
  updateFullParallelEnabled();
  chrome.storage.local.set({ fullParallel: fullParallelInput.checked })
    .catch((e) => showCommandError(e.message));
});

maxConcurrentInput.addEventListener("change", () => {
  const value = clampMaxConcurrent(Number(maxConcurrentInput.value));
  maxConcurrentInput.value = value;
  chrome.storage.local.set({ maxConcurrent: value })
    .catch((e) => showCommandError(e.message));
});
```

- [ ] **Step 4: Load the settings on panel open**

Replace:

```js
async function load() {
  const { queue = [], logPath = "" } = await chrome.storage.session.get(["queue", "logPath"]);
  render(queue);
  if (logPath) logpath.textContent = "Log: " + logPath;
  const { downloadDir = "", useReach = true } =
    await chrome.storage.local.get(["downloadDir", "useReach"]);
  dirInput.value = downloadDir;
  reachInput.checked = useReach !== false;
}
```

with:

```js
async function load() {
  const { queue = [], logPath = "" } = await chrome.storage.session.get(["queue", "logPath"]);
  render(queue);
  if (logPath) logpath.textContent = "Log: " + logPath;
  const {
    downloadDir = "", useReach = true,
    parallel = true, fullParallel = false, maxConcurrent = 6,
  } = await chrome.storage.local.get(
    ["downloadDir", "useReach", "parallel", "fullParallel", "maxConcurrent"]
  );
  dirInput.value = downloadDir;
  reachInput.checked = useReach !== false;
  parallelInput.checked = parallel !== false;
  fullParallelInput.checked = fullParallel === true;
  maxConcurrentInput.value = clampMaxConcurrent(maxConcurrent);
  updateFullParallelEnabled();
}
```

- [ ] **Step 5: Syntax-check and run the ext suite**

Run: `cd ext && node --check panel.js && node --check background.js && node --test`
Expected: both `node --check` calls print nothing; `node --test` PASS.

- [ ] **Step 6: Commit**

```bash
git add ext/panel.html ext/panel.css ext/panel.js
git commit -m "feat(ext): panel toggles for parallel-across-sites and full-parallel-with-cap"
```

---

### Task 6: Manual browser verification

**Files:** none (manual QA — cannot be done by a headless agent; needs a real Chromium browser with the extension loaded and the host installed per `docs/STATE.md` §5)

- [ ] **Step 1: Reload the extension and reinstall the host**

In `chrome://extensions`, reload the unpacked `ext/` extension (manifest/background/panel all changed). Rebuild and reinstall the native host: `./install/install-host.sh <EXTENSION_ID>` (rebuilds `host/reach-dl-host` with the logging fix), then restart the browser.

- [ ] **Step 2: Default state (parallel on, full-parallel off) — cross-site parallel, same-site serial**

Open the side panel footer and confirm "Download in parallel across sites" is checked by default and "Full parallel" is unchecked and its row is greyed out with the number input disabled. Queue two videos from two different sites (e.g. two different domains) and confirm both rows show `RUNNING` (downloading) at the same time. Then queue two videos from the *same* site and confirm only the first shows `RUNNING` — the second stays `Queued` until the first finishes or is removed.

- [ ] **Step 3: Full parallel with a low cap**

Check "Full parallel", set the number field to `2`, and queue 3+ videos from the *same* site. Confirm exactly 2 rows show `RUNNING` at once and the rest wait, and that as one finishes, the next queued item (even same-site) starts immediately rather than waiting for all active ones to finish.

- [ ] **Step 4: Parallel off — today's behavior preserved**

Uncheck "Download in parallel across sites" (this also disables/greys the Full parallel row). Queue 3 videos from different sites and confirm they still run strictly one at a time, matching the pre-change behavior.

- [ ] **Step 5: Toolbar badge**

With 2+ items running (from Step 2 or 3), confirm the toolbar badge shows the running *count* (e.g. `"2"`), not a percent. With exactly one running, confirm it shows that item's percent as before.

- [ ] **Step 6: Pause/cancel/resume still target the right item under concurrency**

With two different-site downloads running at once, Pause one specific row and confirm only that download stops (the other keeps progressing) and its `.part` file is kept; Resume it and confirm it picks back up. Cancel the other and confirm it stops cleanly. This exercises the `activeDownloads` map lookups added in Task 4.

- [ ] **Step 7: Settings persist across panel close/reopen**

Set Full parallel on with max `3`, close the side panel, reopen it, and confirm both checkboxes and the number field still reflect the saved values (persisted via `chrome.storage.local`, loaded in `panel.js`'s `load()`).

---

### Task 7: Update `docs/STATE.md`

**Files:**
- Modify: `docs/STATE.md`

- [ ] **Step 1: Update the architecture note in §2**

Replace:

```
- **Sequential by design.** One native connection — and one running `yt-dlp` — at a time; the Reach gateway is single-instance, tuned for browsing not bulk transfer. Concurrency is deliberately deferred (§7).
```

with:

```
- **Configurable concurrency.** A panel toggle (`chrome.storage.local` key `parallel`, default ON) controls whether more than one native connection/`yt-dlp` process can run at once. `parallel` on with `fullParallel` off (default): at most one download per hostname runs at a time, but different sites run concurrently, uncapped. `fullParallel` also on: site grouping is ignored and up to `maxConcurrent` (default 6, clamped 1–20) downloads run at once, same site included. `parallel` off: the original one-at-a-time behavior.
```

- [ ] **Step 2: Update the `ext/queue.js` row in §3's file map**

Replace:

```
| `ext/queue.js` | New — pure queue state machine (no `chrome.*` calls): `makeItem`, `nextRunnable`, `updateItem`, `removeItem`, `clearFinished`, `reconcile`, `summarize`, `badgeFor`. Shared by the service worker and `node --test`. |
```

with:

```
| `ext/queue.js` | Pure queue state machine (no `chrome.*` calls): `makeItem`, `nextRunnable` (now takes an optional `runningHostnames` set for per-site-serial mode), `updateItem`, `removeItem`, `clearFinished`, `reconcile`, `summarize`, `badgeFor` (shows a running *count* when >1 item is running), `hostnameOf`, `clampMaxConcurrent`. Shared by the service worker, the panel, and `node --test`. |
```

- [ ] **Step 3: Update the `ext/background.js` row**

Replace:

```
| `ext/background.js` | Service worker: owns the queue in `chrome.storage.session`; sequential worker (dispatch/pause/cancel/resume); reads cookies fresh per dispatch; one `connectNative` per download attempt, sending the Save-to folder as an optional `dir` field (read from `chrome.storage.local`, key `downloadDir`) and, when the Reach toggle is off (`chrome.storage.local` key `useReach === false`), an optional `direct: true` field; context-menu + toolbar entry points; badge; notifications; reconciles stale `running` items on boot. |
```

with:

```
| `ext/background.js` | Service worker: owns the queue in `chrome.storage.session`; a reentrant worker (`pump()`) dispatches into an `activeDownloads` map keyed by item id, honoring the `parallel`/`fullParallel`/`maxConcurrent` settings (§2) for how many downloads and which sites may run at once; reads cookies fresh per dispatch; one `connectNative` per download attempt, sending the Save-to folder as an optional `dir` field (read from `chrome.storage.local`, key `downloadDir`) and, when the Reach toggle is off (`chrome.storage.local` key `useReach === false`), an optional `direct: true` field; context-menu + toolbar entry points; badge; notifications; reconciles stale `running` items on boot. |
```

- [ ] **Step 4: Update the panel row**

Replace:

```
| `ext/panel.html` / `ext/panel.css` / `ext/panel.js` | The side panel: renders the queue from `chrome.storage.session` via `onChanged`, sends `{cmd,id}` runtime messages for pause/resume/cancel/retry/remove/clearFinished. Footer also has a **Save-to** text field (`#dir`), persisted to `chrome.storage.local` (`downloadDir`) on Enter/blur; empty = default `~/Downloads`; and a **"Download through TYO Reach"** checkbox (`#reach`), persisted to `chrome.storage.local` (`useReach`) on change — default ON (absent/true = proxied), unchecked = direct. Otherwise no state of its own. |
```

with:

```
| `ext/panel.html` / `ext/panel.css` / `ext/panel.js` | The side panel: renders the queue from `chrome.storage.session` via `onChanged`, sends `{cmd,id}` runtime messages for pause/resume/cancel/retry/remove/clearFinished. Footer also has a **Save-to** text field (`#dir`), persisted to `chrome.storage.local` (`downloadDir`) on Enter/blur; empty = default `~/Downloads`; a **"Download through TYO Reach"** checkbox (`#reach`), persisted to `chrome.storage.local` (`useReach`) on change — default ON (absent/true = proxied), unchecked = direct; a **"Download in parallel across sites"** checkbox (`#parallelToggle` → `parallel`, default ON) and a nested **"Full parallel"** checkbox + max-concurrent number field (`#fullParallelToggle`/`#maxConcurrent` → `fullParallel`/`maxConcurrent`, default OFF/6, disabled unless `parallel` is checked). Otherwise no state of its own. |
```

- [ ] **Step 5: Update the `host/logging.go` row**

Replace:

```
| `host/logging.go` | `LogPath()` (OS-specific) + best-effort size-capped `AppendLog()`. |
```

with:

```
| `host/logging.go` | `LogPath()` (OS-specific) + best-effort size-capped, `flock`-serialized `AppendLog()` — safe against concurrent host processes writing at once under parallel downloads. |
```

- [ ] **Step 6: Add the new pass to §6 "What's shipped"**

After item 5 (Direct mode) and before the `## 7. Deferred / next` heading, insert:

```

6. **Parallel downloads** (`feat/parallel-downloads`, complete, not yet merged). Adds two panel toggles: **"Download in parallel across sites"** (default ON) allows more than one download to run at once, one per hostname, with different sites running concurrently and no total cap; a nested **"Full parallel"** toggle (default OFF) ignores site grouping entirely and caps total concurrency at a user-set `maxConcurrent` (default 6, clamped 1–20). Turning the parallel toggle off restores the original strictly-sequential behavior. `ext/background.js`'s single `active` var became an `activeDownloads` map keyed by item id; `ext/queue.js` gained `hostnameOf`/`clampMaxConcurrent` and an extended `nextRunnable(queue, runningHostnames)`. Also fixes a latent host-side race: `host/logging.go`'s `AppendLog()` now holds an `flock` across its stat/truncate/append sequence, since parallel host processes can now genuinely write to the shared log concurrently. See §2 for the architecture note, §3 for the touched files, and no wire-contract change — entirely extension-side plus the one host logging fix.
   - Spec: `docs/superpowers/specs/2026-08-17-reach-dl-parallel-downloads-design.md`
   - Plan: `docs/superpowers/plans/2026-08-17-reach-dl-parallel-downloads.md`
```

- [ ] **Step 7: Remove the now-resolved deferred item from §7**

Replace:

```
1. **Quality/format selection.** A new wire request type (host runs `yt-dlp -J`/`-F` to list formats) and a picker in the panel row before an item is confirmed into the queue. This is a wire-contract addition and a new UI surface — wants its own spec before implementation.
2. **Detection badge + count.** A content script that sniffs `<video>` tags / HLS manifests on the page to light up the toolbar icon proactively (the way Video DownloadHelper does), rather than requiring the user to already know there's something to save. Big new surface (`content_scripts` on `<all_urls>`) and only ever heuristic — yt-dlp remains the real arbiter of what's actually downloadable. Needs its own design pass.
3. **Concurrency > 1.** Deliberately out of scope while the Reach gateway is single-instance (tuned for browsing, not parallel bulk transfer). Revisit only if the gateway's constraints change.
```

with:

```
1. **Quality/format selection.** A new wire request type (host runs `yt-dlp -J`/`-F` to list formats) and a picker in the panel row before an item is confirmed into the queue. This is a wire-contract addition and a new UI surface — wants its own spec before implementation.
2. **Detection badge + count.** A content script that sniffs `<video>` tags / HLS manifests on the page to light up the toolbar icon proactively (the way Video DownloadHelper does), rather than requiring the user to already know there's something to save. Big new surface (`content_scripts` on `<all_urls>`) and only ever heuristic — yt-dlp remains the real arbiter of what's actually downloadable. Needs its own design pass.
```

- [ ] **Step 8: Update the "Last updated" date and push-state line at the top**

Replace:

```
**Last updated:** 2026-07-12
```

with:

```
**Last updated:** 2026-08-17
```

- [ ] **Step 9: Commit**

```bash
git add docs/STATE.md
git commit -m "docs: STATE.md updates for parallel downloads"
```

---

### Task 8: Final full-suite verification

**Files:** none

- [ ] **Step 1: Run everything**

```bash
cd host && gofmt -l . && go vet ./... && go test -race ./...
cd ../ext && node --test && node --check background.js && node --check panel.js
```

Expected: `gofmt -l .` empty, `go vet` clean, all Go tests PASS race-clean; all `node --test` tests PASS; both `node --check` calls silent.

- [ ] **Step 2: Confirm the working tree is clean**

```bash
git status
```

Expected: nothing to commit — every task above already committed its own changes.
