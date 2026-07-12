# reach-dl Configurable Download Destination Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let the user choose where downloads land: panel "Save to" setting → `REACH_DL_DIR` env → `~/Downloads`, with loud `bad-dir` errors instead of silent fallbacks.

**Architecture:** The panel persists a `downloadDir` string in `chrome.storage.local`; the service worker reads it at dispatch and sends it as a new optional `dir` request field; the Go host resolves and validates the destination per download (`ResolveDownloadDir` in config.go: precedence, `~` expansion, absolute-only, exists + is-dir + writable probe, never auto-created) and joins relative yt-dlp dest paths onto it so `done.path` is always absolute.

**Tech Stack:** Go stdlib (`go test -race`), plain ES-module JS, `node --test`.

**Spec:** `docs/superpowers/specs/2026-07-12-reach-dl-download-destination-design.md`

**Conventions (STATE.md §9):** never push; never commit `host/reach-dl-host`; wire strings single-sourced in `host/types.go`, mirrored in ext. Version bumping is a separate deliberate step (`./update-version.sh`) — this plan does not bump.

---

### Task 0: Branch + commit the spec

- [ ] **Step 1: Branch off main**

```bash
cd /data/tyolab/node/reach-dl
git checkout -b feat/download-dir
```

- [ ] **Step 2: Commit the spec**

```bash
git add docs/superpowers/specs/2026-07-12-reach-dl-download-destination-design.md
git commit -m "docs: spec for configurable download destination"
```

---

### Task 1: Host — `ResolveDownloadDir`

**Files:**
- Modify: `host/config.go` (add `ResolveDownloadDir`; delete the now-unused `DownloadsDir` in Task 2)
- Test: `host/config_test.go` (append)

- [ ] **Step 1: Write the failing tests**

Append to `host/config_test.go` (add imports `"path/filepath"`, `"strings"` if missing; `"os"` is already used by config tests — verify):

```go
func noEnv(string) string { return "" }

func TestResolveDownloadDirDefault(t *testing.T) {
	got, err := ResolveDownloadDir("", noEnv, "/home/u")
	if err != nil || got != filepath.Join("/home/u", "Downloads") {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestResolveDownloadDirRequestWinsOverEnv(t *testing.T) {
	req, env := t.TempDir(), t.TempDir()
	got, err := ResolveDownloadDir(req, func(k string) string {
		if k == "REACH_DL_DIR" {
			return env
		}
		return ""
	}, "/home/u")
	if err != nil || got != req {
		t.Fatalf("got %q, %v; want request dir %q", got, err, req)
	}
}

func TestResolveDownloadDirEnvFallback(t *testing.T) {
	env := t.TempDir()
	got, err := ResolveDownloadDir("", func(k string) string {
		if k == "REACH_DL_DIR" {
			return env
		}
		return ""
	}, "/home/u")
	if err != nil || got != env {
		t.Fatalf("got %q, %v; want env dir %q", got, err, env)
	}
}

func TestResolveDownloadDirTildeExpansion(t *testing.T) {
	home := t.TempDir()
	want := filepath.Join(home, "vids")
	if err := os.Mkdir(want, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := ResolveDownloadDir("~/vids", noEnv, home)
	if err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
}

func TestResolveDownloadDirRejectsRelative(t *testing.T) {
	_, err := ResolveDownloadDir("vids", noEnv, "/home/u")
	if err == nil || !strings.Contains(err.Error(), "absolute") ||
		!strings.Contains(err.Error(), "Save-to setting") {
		t.Fatalf("want absolute-path error naming the source, got %v", err)
	}
}

func TestResolveDownloadDirMissing(t *testing.T) {
	_, err := ResolveDownloadDir(filepath.Join(t.TempDir(), "nope"), noEnv, "/home/u")
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("want does-not-exist error, got %v", err)
	}
}

func TestResolveDownloadDirNotADir(t *testing.T) {
	f := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := ResolveDownloadDir(f, noEnv, "/home/u")
	if err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("want not-a-directory error, got %v", err)
	}
}

func TestResolveDownloadDirUnwritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	_, err := ResolveDownloadDir(dir, noEnv, "/home/u")
	if err == nil || !strings.Contains(err.Error(), "not writable") {
		t.Fatalf("want not-writable error, got %v", err)
	}
}

func TestResolveDownloadDirEnvErrorNamesSource(t *testing.T) {
	_, err := ResolveDownloadDir("", func(k string) string {
		if k == "REACH_DL_DIR" {
			return filepath.Join(t.TempDir(), "nope")
		}
		return ""
	}, "/home/u")
	if err == nil || !strings.Contains(err.Error(), "REACH_DL_DIR") {
		t.Fatalf("want error naming REACH_DL_DIR, got %v", err)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd /data/tyolab/node/reach-dl/host && go test -run TestResolveDownloadDir ./...`
Expected: compile error (`undefined: ResolveDownloadDir`).

- [ ] **Step 3: Implement**

Add to `host/config.go` (import `"fmt"` joins the existing imports):

```go
// ResolveDownloadDir picks where downloads land: the request's dir (the
// panel's Save-to setting) -> REACH_DL_DIR -> ~/Downloads. An invalid value
// from either explicit source is an error, never a silent fallback — a typo
// must not scatter files somewhere unexpected. The default is not validated
// (matches previous behavior). Missing directories are never created.
func ResolveDownloadDir(reqDir string, getenv func(string) string, home string) (string, error) {
	dir, source := strings.TrimSpace(reqDir), "Save-to setting"
	if dir == "" {
		dir, source = strings.TrimSpace(getenv("REACH_DL_DIR")), "REACH_DL_DIR"
	}
	if dir == "" {
		return filepath.Join(home, "Downloads"), nil
	}
	if dir == "~" || strings.HasPrefix(dir, "~/") {
		dir = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(dir, "~"), "/"))
	}
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("%s: %q is not an absolute path (use /... or ~/...)", source, dir)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("%s: %q does not exist", source, dir)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s: %q is not a directory", source, dir)
	}
	probe, err := os.CreateTemp(dir, ".reach-dl-probe-*")
	if err != nil {
		return "", fmt.Errorf("%s: %q is not writable", source, dir)
	}
	probe.Close()
	_ = os.Remove(probe.Name())
	return dir, nil
}
```

- [ ] **Step 4: Run the suite**

Run: `cd /data/tyolab/node/reach-dl/host && gofmt -l . && go vet ./... && go test -race ./...`
Expected: clean, all PASS.

- [ ] **Step 5: Commit**

```bash
git add host/config.go host/config_test.go
git commit -m "feat(host): ResolveDownloadDir — request dir -> REACH_DL_DIR -> ~/Downloads, validated"
```

---

### Task 2: Host — `dir` wire field, `bad-dir` code, handler wiring, absolute done-path

**Files:**
- Modify: `host/types.go` (Request.Dir, CodeBadDir)
- Modify: `host/handler.go` (ResolveDir dep replaces DownloadsDir; bad-dir flow; dest join)
- Modify: `host/main.go` (wiring)
- Modify: `host/config.go` (delete now-unused `DownloadsDir`)
- Test: `host/handler_test.go`

- [ ] **Step 1: Write the failing tests**

In `host/handler_test.go`, replace the `DownloadsDir` line in `newFakeHandler` with:

```go
		ResolveDir: func(string) (string, error) { return "/home/u/Downloads", nil },
```

Add tests:

```go
func TestHandleBadDirEmitsBadDirAndSkipsDownload(t *testing.T) {
	h, sent := newFakeHandler()
	h.ResolveDir = func(string) (string, error) { return "", errStub }
	ran := false
	h.RunDownload = func(_ string, _ []string, _ string, _ <-chan struct{}, _ func(string)) (string, string, error) {
		ran = true
		return "", "", nil
	}
	h.Handle(Request{URL: "https://v/1", Dir: "/nope"}, nil)
	if (*sent)[0].Code != CodeBadDir {
		t.Fatalf("want bad-dir, got %+v", *sent)
	}
	if ran {
		t.Fatal("download must not run when the destination is invalid")
	}
}

func TestHandleResolvedDirReachesRunDownload(t *testing.T) {
	h, _ := newFakeHandler()
	gotReq, gotDir := "", ""
	h.ResolveDir = func(reqDir string) (string, error) { gotReq = reqDir; return "/mnt/vids", nil }
	h.RunDownload = func(_ string, _ []string, dir string, _ <-chan struct{}, _ func(string)) (string, string, error) {
		gotDir = dir
		return "/mnt/vids/v.mp4", "", nil
	}
	h.Handle(Request{URL: "https://v/1", Dir: "~/vids"}, nil)
	if gotReq != "~/vids" || gotDir != "/mnt/vids" {
		t.Fatalf("ResolveDir got %q, RunDownload got %q", gotReq, gotDir)
	}
}

func TestHandleDoneJoinsRelativeDest(t *testing.T) {
	h, sent := newFakeHandler()
	h.RunDownload = func(_ string, _ []string, _ string, _ <-chan struct{}, _ func(string)) (string, string, error) {
		return "Title.mp4", "[download] 100%\n", nil
	}
	h.Handle(Request{URL: "https://v/1"}, nil)
	if got := lastMsg(*sent).Path; got != "/home/u/Downloads/Title.mp4" {
		t.Fatalf("done path = %q; want joined absolute path", got)
	}
}

func TestHandleDoneKeepsAbsoluteDest(t *testing.T) {
	h, sent := newFakeHandler()
	h.Handle(Request{URL: "https://v/1"}, nil)
	if got := lastMsg(*sent).Path; got != "/home/u/Downloads/v.mp4" {
		t.Fatalf("done path = %q; absolute dest must pass through", got)
	}
}
```

(`TestHandleDoneKeepsAbsoluteDest` relies on `newFakeHandler`'s stock fake returning the absolute `/home/u/Downloads/v.mp4` — it pins pass-through behavior.)

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd /data/tyolab/node/reach-dl/host && go test -run TestHandle ./...`
Expected: compile error (`unknown field ResolveDir` / `unknown field Dir`).

- [ ] **Step 3: Implement**

`host/types.go` — add to `Request` and the code constants:

```go
	Dir       string   `json:"dir"` // download destination; empty -> host-side resolution
```

```go
	CodeBadDir       = "bad-dir"
```

`host/handler.go` — replace the `DownloadsDir func() string` field with:

```go
	ResolveDir     func(reqDir string) (string, error)
```

In `Handle`, after the `LookYtDlp` block and before `TempJar`, insert:

```go
	dir, err := h.ResolveDir(req.Dir)
	if err != nil {
		h.Send(OutMsg{Type: MsgError, Code: CodeBadDir, Detail: err.Error()})
		return
	}
```

Change the RunDownload call's third argument from `h.DownloadsDir()` to `dir`, and replace the final done send with:

```go
	if dest != "" && !filepath.IsAbs(dest) {
		dest = filepath.Join(dir, dest)
	}
	h.Send(OutMsg{Type: MsgDone, Path: dest})
```

(add `"path/filepath"` to handler.go's imports).

`host/main.go` — replace the `DownloadsDir: DownloadsDir,` wiring with:

```go
		ResolveDir: func(reqDir string) (string, error) {
			home, _ := os.UserHomeDir()
			return ResolveDownloadDir(reqDir, os.Getenv, home)
		},
```

`host/config.go` — delete the now-unused `DownloadsDir` function.

- [ ] **Step 4: Run the suite**

Run: `cd /data/tyolab/node/reach-dl/host && gofmt -l . && go vet ./... && go test -race ./...`
Expected: clean, all PASS (existing done test still passes — its fake returns an absolute path).

- [ ] **Step 5: Commit**

```bash
git add host/types.go host/handler.go host/main.go host/config.go host/handler_test.go
git commit -m "feat(host): dir wire field + bad-dir errors; done path always absolute"
```

---

### Task 3: Ext — `bad-dir` error text

**Files:**
- Modify: `ext/errors.js`
- Test: `ext/errors.test.js`

- [ ] **Step 1: Write the failing test**

Append to `ext/errors.test.js`:

```js
test("bad-dir shows the host detail and points at the Save-to field", () => {
  const msg = errorText("bad-dir", 'Save-to setting: "/nope" does not exist', "");
  assert.match(msg, /\/nope/);
  assert.match(msg, /Download folder problem/);
  assert.match(msg, /Save-to folder in the panel/);
});
```

(The detail string itself contains "Save-to setting", so the assertions match the case's fixed prefix and pointer line — strings the `default` fallthrough cannot produce.)

- [ ] **Step 2: Run to verify it fails**

Run: `cd /data/tyolab/node/reach-dl/ext && node --test`
Expected: the new test FAILS — an unknown code falls through to `default` and renders "Download failed: …", which matches neither `/Download folder problem/` nor `/Save-to folder in the panel/`.

- [ ] **Step 3: Implement**

In `ext/errors.js`, add a case before `default`:

```js
    case "bad-dir":
      return "Download folder problem: " + (detail || "invalid folder") +
        "\n· fix the Save-to folder in the panel (leave empty for ~/Downloads)";
```

- [ ] **Step 4: Run tests**

Run: `cd /data/tyolab/node/reach-dl/ext && node --test`
Expected: all pass (15 total).

- [ ] **Step 5: Commit**

```bash
git add ext/errors.js ext/errors.test.js
git commit -m "feat(ext): bad-dir error text points at the Save-to setting"
```

---

### Task 4: Ext — service worker sends `dir`

**Files:**
- Modify: `ext/background.js` (pump: read setting at dispatch)

- [ ] **Step 1: Implement**

In `pump()`, after the cookie-read block and BEFORE the "user may have paused/canceled" recheck, insert:

```js
  let downloadDir = "";
  try {
    ({ downloadDir = "" } = await chrome.storage.local.get("downloadDir"));
  } catch (e) {
    return fail("Couldn't read settings: " + e.message);
  }
  const dir = (downloadDir || "").trim();
```

And extend the `port.postMessage({...})` object — after the `continue: true,` line add:

```js
    ...(dir ? { dir } : {}),
```

- [ ] **Step 2: Verify**

Run: `cd /data/tyolab/node/reach-dl/ext && node --check background.js && node --test`
Expected: clean, all tests pass.

- [ ] **Step 3: Commit**

```bash
git add ext/background.js
git commit -m "feat(ext): send Save-to dir with each download request"
```

---

### Task 5: Ext — panel "Save to" input

**Files:**
- Modify: `ext/panel.html` (footer)
- Modify: `ext/panel.css`
- Modify: `ext/panel.js`

- [ ] **Step 1: panel.html** — replace the `<footer>` block with:

```html
  <footer>
    <label id="saveto">
      Save to
      <input id="dir" type="text" placeholder="~/Downloads (default)" spellcheck="false">
    </label>
    <button id="clear">Clear finished</button>
    <div id="logpath"></div>
  </footer>
```

- [ ] **Step 2: panel.css** — append:

```css
#saveto { display: flex; align-items: center; gap: 6px; margin-bottom: 8px; color: #555; }
#saveto input {
  flex: 1;
  font: inherit;
  padding: 3px 6px;
  border: 1px solid #bbb;
  border-radius: 4px;
}
```

- [ ] **Step 3: panel.js** — after the `logpath` const add:

```js
const dirInput = document.getElementById("dir");
```

Replace `load()` with:

```js
async function load() {
  const { queue = [], logPath = "" } = await chrome.storage.session.get(["queue", "logPath"]);
  const { downloadDir = "" } = await chrome.storage.local.get("downloadDir");
  render(queue);
  dirInput.value = downloadDir;
  if (logPath) logpath.textContent = "Log: " + logPath;
}
```

After the `#clear` listener add:

```js
// Save on change (fires on blur after an edit); Enter commits via blur. The
// host validates per download — an invalid folder shows as a bad-dir row.
dirInput.addEventListener("change", () => {
  const value = dirInput.value.trim();
  dirInput.value = value;
  chrome.storage.local.set({ downloadDir: value })
    .catch((e) => showCommandError(e.message));
});
dirInput.addEventListener("keydown", (e) => {
  if (e.key === "Enter") dirInput.blur();
});
```

- [ ] **Step 4: Verify**

Run: `cd /data/tyolab/node/reach-dl/ext && node --check panel.js && node --test`
Expected: clean, all pass.

- [ ] **Step 5: Commit**

```bash
git add ext/panel.html ext/panel.css ext/panel.js
git commit -m "feat(ext): Save-to folder setting in the panel footer"
```

---

### Task 6: Docs, verification, merge

**Files:**
- Modify: `README.md`, `docs/STATE.md`

- [ ] **Step 1: README** — in the browser-download-manager section, document: the Save-to field (panel footer; empty = `~/Downloads`; `~/` allowed; folder must already exist — reach-dl never creates it); the `REACH_DL_DIR` env fallback when the field is empty (must be set in the environment the browser/host sees); invalid folders fail the download with a clear "Download folder problem" row.

- [ ] **Step 2: STATE.md** — §3: update `host/config.go` row (`ResolveDownloadDir`, `DownloadsDir` removed) and panel/background rows (Save-to setting, `dir` dispatch). §4: add `"dir"` to the request example (optional; empty → REACH_DL_DIR → ~/Downloads) and `bad-dir` to the code list. §5: add "set a Save-to folder → file lands there; bad folder → clear error row; clear field → default; REACH_DL_DIR respected" to the manual smoke test. Update "Last updated".

- [ ] **Step 3: Full verification**

```bash
cd /data/tyolab/node/reach-dl/host && gofmt -l . && go vet ./... && go test -race -count=1 ./...
cd /data/tyolab/node/reach-dl/ext && node --test && node --check background.js && node --check panel.js
cd /data/tyolab/node/reach-dl/host && go build -o /tmp/reach-dl-host-check . && rm /tmp/reach-dl-host-check
```

- [ ] **Step 4: Commit docs, merge (no push)**

```bash
cd /data/tyolab/node/reach-dl && git add README.md docs/STATE.md && git commit -m "docs: Save-to destination usage; STATE.md wire/file-map updates"
git checkout main && git merge --no-ff feat/download-dir -m "Merge branch 'feat/download-dir': configurable download destination"
```

- [ ] **Step 5: Remind the user**: manual smoke test items from STATE.md §5, and that a version bump (`./update-version.sh minor && ./build.sh`) is their deliberate follow-up call.

---

## Verification notes for the executor

- The unwritable-dir test must skip as root (`os.Geteuid() == 0`) — CI/dev containers sometimes run as root and chmod would not bite.
- Wire sync check: `"dir"` and `"bad-dir"` literals in ext must match `host/types.go`.
- `TestHandleDoneKeepsAbsoluteDest` intentionally duplicates the stock success test's shape — it exists to pin pass-through once the join logic lands; keep both.
