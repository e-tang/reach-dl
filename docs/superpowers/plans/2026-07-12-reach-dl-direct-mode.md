# reach-dl Direct Mode Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A "Download through TYO Reach" panel toggle (default ON); when off, downloads run without the proxy — the host skips the reach-off check and omits `--proxy`.

**Architecture:** One additive wire field `direct: true`. Panel persists `useReach` in `chrome.storage.local` (absent = true); `pump()` sends `direct` only when the toggle is off. The host gates its port-resolve/proxy-listening block on `!req.Direct`, and `BuildArgs` — now at the positional-param threshold an earlier review flagged — becomes struct-based (`RunSpec`).

**Tech Stack:** Go stdlib (`go test -race`), plain ES-module JS, `node --test`.

**Spec:** `docs/superpowers/specs/2026-07-12-reach-dl-direct-mode-design.md`

**Conventions (STATE.md §9):** never push; never commit `host/reach-dl-host`; wire strings single-sourced in `host/types.go`, mirrored in ext. No version bump in this plan.

---

### Task 0: Branch + commit the spec

- [ ] **Step 1: Branch off main**

```bash
cd /data/tyolab/node/reach-dl
git checkout main && git checkout -b feat/direct-mode
```

- [ ] **Step 2: Commit the spec**

```bash
git add docs/superpowers/specs/2026-07-12-reach-dl-direct-mode-design.md
git commit -m "docs: spec for direct mode (download without the Reach proxy)"
```

---

### Task 1: Host — `RunSpec` refactor + `direct` wire field

**Files:**
- Modify: `host/types.go` (Request.Direct)
- Modify: `host/runner.go` (`RunSpec`, `BuildArgs(RunSpec)`)
- Modify: `host/handler.go` (gate proxy block; struct call)
- Test: `host/runner_test.go`, `host/handler_test.go`

- [ ] **Step 1: Write the failing tests**

In `host/runner_test.go`, replace the three existing `BuildArgs` tests with struct-based equivalents plus two direct cases:

```go
func TestBuildArgsNoUserAgent(t *testing.T) {
	got := BuildArgs(RunSpec{Port: 8082, Jar: "/tmp/j.txt", URL: "https://v/watch?v=1"})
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
	got := BuildArgs(RunSpec{Port: 8082, Jar: "/tmp/j.txt", URL: "https://v/1", UserAgent: "Mozilla/5.0 (X11)"})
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
	got := BuildArgs(RunSpec{Port: 8082, Jar: "/tmp/j.txt", URL: "https://v/1", Continue: true})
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

func TestBuildArgsDirectOmitsProxy(t *testing.T) {
	got := BuildArgs(RunSpec{Direct: true, Jar: "/tmp/j.txt", URL: "https://v/1"})
	want := []string{
		"--cookies", "/tmp/j.txt",
		"--newline",
		"https://v/1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestBuildArgsDirectWithEverything(t *testing.T) {
	got := BuildArgs(RunSpec{Direct: true, Jar: "/tmp/j.txt", URL: "https://v/1",
		UserAgent: "UA", Continue: true})
	want := []string{
		"--cookies", "/tmp/j.txt",
		"--newline",
		"--continue",
		"--user-agent", "UA",
		"https://v/1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}
```

In `host/handler_test.go`, append:

```go
func TestHandleDirectSkipsProxyAndOmitsProxyFlag(t *testing.T) {
	h, sent := newFakeHandler()
	resolved, checked := false, false
	h.ResolvePort = func() int { resolved = true; return 8082 }
	h.ProxyListening = func(int) bool { checked = true; return false } // would fail the run if consulted
	var gotArgs []string
	h.RunDownload = func(_ string, args []string, _ string, _ <-chan struct{}, _ func(string)) (string, string, error) {
		gotArgs = args
		return "/home/u/Downloads/v.mp4", "", nil
	}
	h.Handle(Request{URL: "https://v/1", Direct: true}, nil)
	if resolved || checked {
		t.Fatalf("direct mode must not consult the proxy (resolved=%v checked=%v)", resolved, checked)
	}
	for _, a := range gotArgs {
		if a == "--proxy" {
			t.Fatalf("direct args contain --proxy: %v", gotArgs)
		}
	}
	if lastMsg(*sent).Type != MsgDone {
		t.Fatalf("want done, got %+v", *sent)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd /data/tyolab/node/reach-dl/host && go test -run 'TestBuildArgs|TestHandleDirect' ./...`
Expected: compile errors (`undefined: RunSpec`, `unknown field Direct`).

- [ ] **Step 3: Implement**

`host/types.go` — add to `Request` after `Dir`:

```go
	Direct    bool     `json:"direct"` // true -> no --proxy; download over the machine's own connection
```

`host/runner.go` — replace `BuildArgs` with:

```go
// RunSpec describes one yt-dlp invocation.
type RunSpec struct {
	Port      int    // Reach proxy port; ignored when Direct
	Direct    bool   // true -> no --proxy (the user turned the Reach toggle off)
	Jar       string // Netscape cookies.txt path
	URL       string
	UserAgent string
	Continue  bool
}

// BuildArgs builds the yt-dlp argument list for a cookie-authenticated
// download, proxied through Reach unless s.Direct. --newline makes progress
// emit one line per update (parseable). A non-empty UserAgent is passed as
// --user-agent so cookies bound to the browser's UA (e.g. Cloudflare
// cf_clearance) stay valid. Continue adds --continue to resume a .part file
// (yt-dlp's default, made explicit so user config can't override it).
func BuildArgs(s RunSpec) []string {
	var args []string
	if !s.Direct {
		args = append(args, "--proxy", fmt.Sprintf("http://127.0.0.1:%d", s.Port))
	}
	args = append(args, "--cookies", s.Jar, "--newline")
	if s.Continue {
		args = append(args, "--continue")
	}
	if s.UserAgent != "" {
		args = append(args, "--user-agent", s.UserAgent)
	}
	return append(args, s.URL)
}
```

`host/handler.go` — in `Handle`, replace the port/proxy block:

```go
	port := h.ResolvePort()
	if !h.ProxyListening(port) {
		h.Send(OutMsg{Type: MsgError, Code: CodeReachOff, Detail: portMsg(port)})
		return
	}
```

with:

```go
	port := 0
	if !req.Direct {
		port = h.ResolvePort()
		if !h.ProxyListening(port) {
			h.Send(OutMsg{Type: MsgError, Code: CodeReachOff, Detail: portMsg(port)})
			return
		}
	}
```

and the `BuildArgs` call with:

```go
	args := BuildArgs(RunSpec{Port: port, Direct: req.Direct, Jar: jar,
		URL: req.URL, UserAgent: req.UserAgent, Continue: req.Continue})
```

- [ ] **Step 4: Run the suite**

Run: `cd /data/tyolab/node/reach-dl/host && gofmt -l . && go vet ./... && go test -race ./...`
Expected: clean, all PASS (existing proxied-path tests unchanged in behavior).

- [ ] **Step 5: Commit**

```bash
git add host/types.go host/runner.go host/handler.go host/runner_test.go host/handler_test.go
git commit -m "feat(host): direct mode — skip proxy check and --proxy; BuildArgs takes RunSpec"
```

---

### Task 2: Ext — toggle in the panel, `direct` on the wire

**Files:**
- Modify: `ext/background.js` (pump reads `useReach`)
- Modify: `ext/panel.html`, `ext/panel.css`, `ext/panel.js` (checkbox)

- [ ] **Step 1: background.js** — in `pump()`, replace the settings-read block:

```js
  let downloadDir = "";
  try {
    ({ downloadDir = "" } = await chrome.storage.local.get("downloadDir"));
  } catch (e) {
    return fail("Couldn't read settings: " + e.message);
  }
  const dir = (downloadDir || "").trim();
```

with:

```js
  let downloadDir = "";
  let useReach = true; // absent = true: existing users stay proxied
  try {
    ({ downloadDir = "", useReach = true } =
      await chrome.storage.local.get(["downloadDir", "useReach"]));
  } catch (e) {
    return fail("Couldn't read settings: " + e.message);
  }
  const dir = (downloadDir || "").trim();
```

and in `port.postMessage({...})`, after the `...(dir ? { dir } : {}),` line add:

```js
    ...(useReach === false ? { direct: true } : {}),
```

- [ ] **Step 2: panel.html** — insert above the `<label id="saveto">` line:

```html
    <label id="usereach">
      <input id="reach" type="checkbox" checked>
      Download through TYO Reach
    </label>
```

- [ ] **Step 3: panel.css** — append:

```css
#usereach { display: flex; align-items: center; gap: 6px; margin-bottom: 6px; color: #555; }
```

- [ ] **Step 4: panel.js** — after `const dirInput = …` add:

```js
const reachInput = document.getElementById("reach");
```

In `load()`, extend the `chrome.storage.local.get` to both keys and set the checkbox:

```js
  const { downloadDir = "", useReach = true } =
    await chrome.storage.local.get(["downloadDir", "useReach"]);
  dirInput.value = downloadDir;
  reachInput.checked = useReach !== false;
```

(replacing the existing `downloadDir`-only get + `dirInput.value` assignment; keep the surrounding order — `render(queue)` first, settings after.)

After the `dirInput` listeners add:

```js
reachInput.addEventListener("change", () => {
  chrome.storage.local.set({ useReach: reachInput.checked })
    .catch((e) => showCommandError(e.message));
});
```

- [ ] **Step 5: Verify**

Run: `cd /data/tyolab/node/reach-dl/ext && node --check background.js && node --check panel.js && node --test`
Expected: clean, 15/15 pass.

- [ ] **Step 6: Commit**

```bash
cd /data/tyolab/node/reach-dl && git add ext/background.js ext/panel.html ext/panel.css ext/panel.js
git commit -m "feat(ext): Download-through-Reach toggle; send direct:true when off"
```

---

### Task 3: Docs, verification, merge

**Files:**
- Modify: `README.md`, `docs/STATE.md`

- [ ] **Step 1: README** — in the browser-download-manager section: document the toggle (default ON; off = download over your own connection — no Reach quota used, but also no geo-unblocking and your own IP does the fetching); invert the quota advice (keep the toggle OFF for videos that aren't geo-blocked); with the toggle ON, Reach must be running or rows show "Turn TYO Reach ON".

- [ ] **Step 2: STATE.md** — §2: note the direct branch in the flow (`[--proxy …]` now conditional); §3: update `ext/panel.*` (Reach toggle, `useReach` key), `ext/background.js` (sends `direct`), `host/runner.go` (RunSpec) rows; §4: add `"direct": true` to the request example (optional; absent = proxied) — no new error codes; §5: smoke-test items (toggle off + Reach stopped → download succeeds; toggle on + Reach stopped → reach-off row; fresh profile default is ON); §6: add pass 5 with spec/plan links; update test counts after running the suites; update "Last updated".

- [ ] **Step 3: Full verification**

```bash
cd /data/tyolab/node/reach-dl/host && gofmt -l . && go vet ./... && go test -race -count=1 ./...
cd /data/tyolab/node/reach-dl/ext && node --test && node --check background.js && node --check panel.js
cd /data/tyolab/node/reach-dl/host && go build -o /tmp/reach-dl-host-check . && rm /tmp/reach-dl-host-check
```

- [ ] **Step 4: Commit docs; merge (no push)**

```bash
cd /data/tyolab/node/reach-dl && git add README.md docs/STATE.md && git commit -m "docs: direct-mode toggle usage; STATE.md updates"
git checkout main && git merge --no-ff feat/direct-mode -m "Merge branch 'feat/direct-mode': download-through-Reach toggle"
```

- [ ] **Step 5: Remind the user**: rebuild the host (`./install/install-host.sh <EXTENSION_ID>` — the host binary changed), reload the extension, manual smoke items, and the deliberate version bump (`./update-version.sh minor && ./build.sh`) when ready.

---

## Verification notes for the executor

- Wire literal sync: `"direct"` in ext must match `host/types.go`'s json tag.
- `TestHandleDirectSkipsProxyAndOmitsProxyFlag` deliberately makes `ProxyListening` return false — proving direct mode never consults it (the run would fail with reach-off if it did).
- Existing proxied-path tests must pass unchanged apart from the mechanical `RunSpec` migration.
