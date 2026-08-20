# reach-dl — current state (handoff)

**Last updated:** 2026-08-19
**Repo:** `github.com/e-tang/reach-dl` (public, personal/community — deliberately *not* under the TYO Reach brand)
**Local checkout:** `/data/tyolab/node/reach-dl`, branch `main` (feature work happens on `feat/*` branches, merged locally with `--no-ff`)
**Push state:** everything through the **configurable download destination pass** (ext v0.3.0) is merged to `main` and **pushed to `origin/main`**. The **direct-mode pass** (`feat/direct-mode`) is complete and about to be merged locally, not yet pushed. Remember: pushing publishes publicly.

This document is the single-page orientation for anyone (human or agent) resuming work. Authoritative design/plan docs are under `docs/superpowers/` (linked below).

---

## 1. What it is

A **local, private download manager** for [TYO Reach](https://reach.tyo.com.au) users. A sideloaded Chromium extension adds a side panel with a queue; the toolbar button just opens the panel (click "Download this page" there to queue the active tab), or a "Save with reach-dl" context-menu entry queues the current page/link/video immediately — downloaded through the user's Reach proxy, using their own site cookies, entirely on their own machine.

**Core principle — local-only:** the page URL and cookies go *browser → local OS pipe → `yt-dlp`*, never over a network. There is **no server, no broker, no daemon**. The browser launches a short-lived Go host over native messaging for each download attempt; the host runs the user-installed `yt-dlp` and exits. This is the product's privacy story, not an implementation accident.

`yt-dlp` is **user-installed** on `PATH` — the project never bundles or fetches it (deliberate, for liability distance; see §8).

## 2. Architecture

Three components — the service worker owns the queue, the panel is a pure view, the host runs one download per native connection — one additive wire contract, no persistent processes.

```
[panel Download button / context menu]  ──▶  ext/background.js (MV3 service worker)
   (toolbar click just opens the panel — it no longer enqueues by itself)
   owns the queue: chrome.storage.session, key "queue" (survives SW restarts,
   dies with the browser by design)
   reentrant worker, up to N concurrent (ext/queue.js is the pure, unit-tested
   state machine): for each runnable item allowed by the current capacity —
     reads cookies fresh: chrome.cookies.getAll({url})     (never stored)
        │  chrome.runtime.connectNative("com.e_tang.reach_dl")   (one connection per attempt)
        ▼
   host/  (Go, ~/.local/bin/reach-dl-host) — serve() loop (host/serve.go)
     resolve Reach proxy port (env REACH_PROXY_PORT → TYOReach config http_port → 8082) — skipped in direct mode
     verify proxy listening; write teleported cookies to a temp Netscape jar (0600, deleted after) — proxy check skipped in direct mode
     run: yt-dlp [--proxy http://127.0.0.1:<port>] (omitted in direct mode) --cookies <jar> [--continue] [--user-agent <ua>] --newline <url>
     append full run output to the log; stream progress/done/error back up the pipe
        ▼
   file → ~/Downloads;  cookies never leave the machine

[ext/panel.html/js — side panel]  ── pure view: renders chrome.storage.session
   via chrome.storage.onChanged, sends {cmd,...} runtime messages (enqueue via
   its own Download button or the context menu; pause/resume/cancel/retry/
   remove/clearFinished from the panel) back to the service worker. No queue
   state of its own.
```

- **Pause = disconnect.** The panel's Pause (or Cancel) sends a command; the service worker calls `port.disconnect()` on that item's native connection. `serve()` sees stdin EOF, SIGINTs the whole `yt-dlp` process group (`Setpgid`, so ffmpeg children die too), escalating to SIGKILL after a 3s grace — this keeps the `.part` file. Cancel is the same mechanism, just a different terminal status; it also keeps the `.part` (reach-dl never deletes files).
- **Resume** re-enqueues the item with `resume:true`; the worker sends `"continue": true` on the next connection, and yt-dlp's `--continue` picks the `.part` file back up.
- **"Download through TYO Reach" toggle, default ON.** The panel footer checkbox is explicit, opt-out: absent/true = proxied through Reach (unchanged behavior); off sends `"direct": true` and the host skips port resolution and the proxy-listening check and omits `--proxy` entirely — the download runs over the machine's own connection, no Reach quota, no geo-unblocking. Deliberate decision: no silent fallback — toggle ON with Reach not running still surfaces `reach-off`, never auto-drops to direct.
- **Configurable concurrency.** A panel toggle (`chrome.storage.local` key `parallel`, default ON) controls whether more than one native connection/`yt-dlp` process can run at once. `parallel` on with `fullParallel` off (default): at most one download per hostname runs at a time, but different sites run concurrently, uncapped. `fullParallel` also on: site grouping is ignored and up to `maxConcurrent` (default 6, clamped 1–20) downloads run at once, same site included. `parallel` off: the original one-at-a-time behavior.
- **Cookies never stored.** Not in the queue item, not on disk, not in `chrome.storage.session` — `chrome.cookies.getAll({url})` is called fresh at the moment an item is dispatched (needs no open tab).
- **Queue is browser-session-lived.** On SW restart, `reconcile()` (in `ext/queue.js`) turns any stale `running` item into `paused`+`resume:true` — the old worker's port died with it, so the host already killed its child.
- **install/install-host.sh** builds the host and registers the native-messaging manifest per Chromium-family browser.
- **Fixed extension ID.** `ext/manifest.json` pins a `key` (public key only — the matching private key lives at `install/keys/reach-dl-ext-key.pem`, gitignored, never committed), so Chrome derives the same extension ID (`gaeiigfgfbdmhgcpphodngdgdnmkbnjg`) every time the extension is loaded unpacked, regardless of which directory/path it's loaded from. Before this, every reload from a new path (e.g. a git worktree) got a random new ID, silently breaking the native host's `allowed_origins` and producing a "Host disconnected. Access... forbidden" error until `install-host.sh` was re-run with the new ID. Now `install-host.sh` only needs to run once per machine (or again if the host binary itself needs rebuilding).

## 3. File map

| Path | Responsibility |
| --- | --- |
| `ext/manifest.json` | MV3 manifest (version tracked in `version.json`, don't hardcode it here — see `update-version.sh`). Permissions `cookies`, `nativeMessaging`, `notifications`, `storage`, `sidePanel`, `contextMenus`; `host_permissions: ["<all_urls>"]`; `background.service_worker` is now a module; `side_panel.default_path = panel.html`. |
| `ext/background.js` | Service worker: owns the queue in `chrome.storage.session`; a reentrant worker (`pump()`) dispatches into an `activeDownloads` map keyed by item id, honoring the `parallel`/`fullParallel`/`maxConcurrent` settings (§2) for how many downloads and which sites may run at once; reads cookies fresh per dispatch; one `connectNative` per download attempt, sending the Save-to folder as an optional `dir` field (read from `chrome.storage.local`, key `downloadDir`) and, when the Reach toggle is off (`chrome.storage.local` key `useReach === false`), an optional `direct: true` field; context-menu + toolbar entry points; badge; notifications; reconciles stale `running` items on boot. |
| `ext/queue.js` | Pure queue state machine (no `chrome.*` calls): `makeItem`, `nextRunnable` (now takes an optional `runningHostnames` set for per-site-serial mode), `updateItem`, `removeItem`, `clearFinished`, `reconcile`, `summarize`, `badgeFor` (shows a running *count* when >1 item is running), `hostnameOf`, `clampMaxConcurrent`. Shared by the service worker, the panel, and `node --test`. |
| `ext/errors.js` | New — `errorText(code, detail, logPath)`, extracted so the service worker (notifications) and the panel (error rows) render identical messages; mirrors `host/types.go` error codes. |
| `ext/panel.html` / `ext/panel.css` / `ext/panel.js` | The side panel: renders the queue from `chrome.storage.session` via `onChanged`, sends `{cmd,id}` runtime messages for pause/resume/cancel/retry/remove/clearFinished. Footer also has a **Save-to** text field (`#dir`), persisted to `chrome.storage.local` (`downloadDir`) on Enter/blur; empty = default `~/Downloads`; a **"Download through TYO Reach"** checkbox (`#reach`), persisted to `chrome.storage.local` (`useReach`) on change — default ON (absent/true = proxied), unchecked = direct; a **"Download in parallel across sites"** checkbox (`#parallelToggle` → `parallel`, default ON) and a nested **"Full parallel"** checkbox + max-concurrent number field (`#fullParallelToggle`/`#maxConcurrent` → `fullParallel`/`maxConcurrent`, default OFF/6, disabled unless `parallel` is checked). Otherwise no state of its own. |
| `ext/package.json` | New — `{"type":"module"}` so `node --test` treats `ext/*.js` as ES modules; ignored by Chrome. |
| `ext/queue.test.js` / `ext/errors.test.js` | `node --test` unit tests for `queue.js` and `errors.js` (23 tests total). |
| `ext/icons/` | Toolbar icons (48/128 PNG). |
| `host/main.go` | Wires real dependencies into `Handler`; hands the stdin reader to `serve()`; ignores SIGPIPE. |
| `host/serve.go` | New — the native-messaging serve loop: reads one framed request, runs `Handle` synchronously while a watcher goroutine reads ahead for EOF (closes the request's stop channel, kills the download) or a next frame (rejected as "busy" via a short grace window if it arrives mid-run — the real extension never does this). |
| `host/handler.go` | Orchestrates one request (injectable deps for testing) with a `stop <-chan struct{}`; logs every run; a run interrupted by pause/cancel is logged ("interrupted (pause/cancel)") and sends nothing (port already closed); gates progress sends once `stop` fires to avoid a SIGPIPE race. |
| `host/types.go` | Wire types: `Request{url,cookies,userAgent,continue}`, `OutMsg{type,percent,line,path,code,detail,logPath}`, `Cookie`, and the `Msg*`/`Code*` constants (single-sourced wire strings). |
| `host/nativemsg.go` | 4-byte little-endian length-prefixed framing (read/write). |
| `host/config.go` | `ResolvePort` (proxy-port resolution + TYOReach config path) and `ResolveDownloadDir` — request `dir` (panel's Save-to setting) → `REACH_DL_DIR` env var → `~/Downloads`; validates the resolved path (absolute, exists, is a directory, writable-probed) and returns a loud error naming the source/path/problem rather than falling back silently. Folders are never created. (Old bare `DownloadsDir` helper removed.) |
| `host/cookies.go` | Chrome cookie → Netscape `cookies.txt` jar (0600). |
| `host/proxy.go` | "Is the Reach proxy listening?" TCP check. |
| `host/runner.go` | `BuildArgs(RunSpec)` — `RunSpec{Port, Direct, Jar, URL, UserAgent, Continue}`; omits `--proxy` when `Direct` (incl. `--continue`, `--user-agent` otherwise); `RunDownload` is cancelable — starts the child with `Setpgid: true` and, on `stop`, SIGINTs the process group (keeps the `.part`), SIGKILL after a 3s grace; `ParsePercent`, `ErrorLine`. |
| `host/logging.go` | `LogPath()` (OS-specific) + best-effort size-capped, `flock`-serialized `AppendLog()` — safe against concurrent host processes writing at once under parallel downloads. |
| `host/*_test.go` | 63 unit tests (framing, config incl. `ResolveDownloadDir` precedence/validation, cookies, proxy, runner incl. `RunSpec`/direct-mode arg-building and a real-subprocess kill test, handler with fakes incl. the interrupted-run, bad-dir, and direct-mode paths, `serve()` incl. EOF-mid-run and busy-rejection, logging incl. a concurrent-writers race test) — `go test -race`. |
| `install/install-host.sh` | `install-host.sh <EXTENSION_ID>` — builds host → `~/.local/bin/reach-dl-host`, writes native-messaging manifests. Run once per machine with the fixed ID `gaeiigfgfbdmhgcpphodngdgdnmkbnjg` (see §2's "Fixed extension ID" note) — no longer needs a new ID on every reload. |
| `install/keys/reach-dl-ext-key.pem` | Gitignored. The private key matching `ext/manifest.json`'s `key` field; only needed if the fixed extension ID ever needs to be regenerated. |
| `reach-dl` | Pre-existing bash CLI wrapper (`yt-dlp` through the Reach proxy). The Go host mirrors its port-resolution logic. |
| `version.json` | Source of truth for the extension version (`{"ext": {version, builttime}}`) — house versioning convention; never edit versions by hand. |
| `update-version.sh` | `./update-version.sh {major\|minor\|patch}` — bumps `version.json` and syncs `ext/manifest.json` + `ext/package.json`. |
| `build.sh` | Packages `dist/reach-dl-ext-<version>.zip` (runtime files only; refuses on version.json↔manifest drift). `dist/` is gitignored. |
| `README.md` | User-facing install/usage + troubleshooting + release flow. |

## 4. Wire contract (extension ↔ host)

Native messaging: **4-byte little-endian length prefix + UTF-8 JSON**, both directions. Host name: `com.e_tang.reach_dl`.

**Extension → host** (one request per `connectNative` connection — the extension always opens a fresh connection per download attempt):
```json
{ "url": "https://…",
  "cookies": [ { "domain","name","value","path","secure","hostOnly","httpOnly","expirationDate","session" } ],
  "userAgent": "Mozilla/5.0 …",
  "continue": true,
  "dir": "~/Videos",
  "direct": true }
```
`userAgent` is optional; absent → host omits `--user-agent` (unchanged behavior). `continue` is optional and additive: absent/false → unchanged behavior; `true` → the host appends `--continue` so yt-dlp resumes the `.part` file left by a paused/canceled/interrupted run. Sent by the extension only when resuming an item (`resume:true` in the queue). `dir` is optional — the panel's Save-to setting; empty/absent → the host falls back to `REACH_DL_DIR` → `~/Downloads`; an invalid value from either explicit source fails the request with `bad-dir` (never falls back silently). `direct` is optional; absent/false → unchanged behavior, proxied through Reach; `true` → the host skips proxy-port resolution and the proxy-listening check and omits `--proxy`, so the download runs over the machine's own connection. Sent by the extension only when the panel's Reach toggle is off.

**Connection lifecycle:** one request per connection. Disconnecting the port (extension-initiated, for pause/cancel, or the browser closing) is observed by the host's `serve()` loop as stdin EOF; EOF while a request is running kills the `yt-dlp` process group (SIGINT, then SIGKILL after a 3s grace) and the host exits — nothing is sent back, since nobody is listening. `serve()` still supports multiple sequential requests on one connection (kept for compatibility/tests), but the real extension only ever sends one.

**Host → extension** (zero+ `progress`, then one terminal `done`/`error` — or nothing, if the connection was killed via EOF):
```json
{ "type": "progress", "percent": 42.3, "line": "[download] 42.3% …" }
{ "type": "done", "path": "/home/u/Downloads/Title.mp4" }
{ "type": "error", "code": "download-failed", "detail": "ERROR: … 403 Forbidden", "logPath": "~/.local/share/reach-dl/reach-dl.log" }
```
Error `code` ∈ `reach-off | yt-dlp-missing | bad-request | download-failed | internal | bad-dir`. Framing and message types are otherwise unchanged from the one-click-downloader pass.

## 5. Build / install / test

```sh
# Host tests (from repo root)
cd host && gofmt -l . && go vet ./... && go test -race ./...   # all green, race-clean

# Extension tests + syntax
cd ext && node --test                               # queue.js + errors.js, 23 tests
node --check background.js && node --check panel.js

# Install (one-time, per machine):
#  1. install yt-dlp on PATH:  https://github.com/yt-dlp/yt-dlp#installation  (keep current: yt-dlp -U)
#  2. load ext/ unpacked in chrome://extensions (Brave/Chrome) — the fixed key in
#     ext/manifest.json means the extension ID is always gaeiigfgfbdmhgcpphodngdgdnmkbnjg
#  3. ./install/install-host.sh gaeiigfgfbdmhgcpphodngdgdnmkbnjg   # builds host + writes manifests; restart browser
```

**Still pending (needs a real browser + GUI — cannot be done by a headless agent):** the end-to-end browser smoke test. With the extension reloaded (manifest changed) and `install-host.sh` re-run:

- Enqueue two videos (the panel's Download button on one tab, context menu on another) and confirm they queue correctly.
- Click the toolbar button and confirm it only opens the panel — it does **not** enqueue the current tab. In the panel, click **"Download this page"** and confirm it queues whatever tab is currently active; switch tabs and click it again and confirm the newly-active tab is queued (not the original one).
- With the default settings (parallel ON, full-parallel OFF): queue two videos from different sites and confirm both run **concurrently**; queue two videos from the *same* site and confirm the second waits for the first.
- Turn on **"Full parallel"** with a low max (e.g. 2) and queue 3+ same-site videos; confirm only 2 run at once and the third starts as soon as a slot frees, not after all others finish.
- Turn off **"Download in parallel across sites"** entirely and confirm downloads run strictly **sequentially** again, regardless of site — the pre-this-feature behavior.
- With 2+ downloads running, confirm the toolbar badge shows a running **count** (not a percent); with exactly 1 running, confirm it shows that item's percent.
- With two different-site downloads running, **Pause** one specific row and confirm only that one stops (the other keeps progressing); **Resume** it and confirm it picks up correctly; **Cancel** the other and confirm it stops cleanly.
- Set Full parallel on with a max value, close the panel, reopen it, and confirm the toggles and number field still reflect the saved settings.
- **Pause** a running download, confirm the `.part` file stays in `~/Downloads` and the row shows "Paused — resumable"; hit **Resume** and confirm it picks up (not restarts) and completes.
- **Cancel** a running download; confirm the `.part` stays and the row moves to a removable terminal state.
- **Cancel-while-starting** — cancel an item in the moment between dispatch and the host connecting (before the first progress line); confirm no orphaned `yt-dlp` process and the row settles cleanly.
- Force an **error** (e.g. a bad URL) and confirm the row shows the real `yt-dlp` error plus the log path, matching the notification text.
- Confirm the **context menu** entry ("Save with reach-dl") appears on page/link/video right-clicks and enqueues correctly.
- Close the side panel while a download is running and confirm it **keeps downloading** — reopen the panel and see it progressed or completed.
- Set a **Save-to** folder in the footer and confirm a file lands there and the done row shows the absolute saved path (not a relative yt-dlp path).
- Point Save-to at a **nonexistent folder** and confirm the row shows "Download folder problem: …" naming the folder, not a silent fallback.
- **Clear** the Save-to field and confirm downloads go back to `~/Downloads`.
- With Save-to empty, set `REACH_DL_DIR` in the browser/native host's environment and confirm it's respected as the fallback.
- Turn the **"Download through TYO Reach"** toggle **off** with Reach stopped and confirm the download still succeeds, running direct (no `--proxy`).
- Leave the toggle **on** with Reach stopped and confirm the row still shows the `reach-off` error ("Turn TYO Reach ON") — no silent fallback to direct.
- On a fresh profile (no `useReach` key set yet), confirm the toggle defaults to **checked** (proxied through Reach).

## 6. What's shipped (seven passes)

1. **One-click downloader** (merged + pushed). Extension + Go host + installer + README.
   - Spec: `docs/superpowers/specs/2026-07-10-reach-dl-one-click-downloader-design.md`
   - Plan: `docs/superpowers/plans/2026-07-10-reach-dl-one-click-downloader.md`
2. **Error visibility & reliability** (merged, not yet pushed). Surfaces `yt-dlp`'s real `ERROR:` line (not a misleading tail); a capped run log at `~/.local/share/reach-dl/reach-dl.log` (macOS `~/Library/Logs/reach-dl/`); **User-Agent teleport** → `--user-agent` (keeps Cloudflare `cf_clearance` valid); `yt-dlp -U` staleness hint on HTTP/403 failures.
   - Spec: `docs/superpowers/specs/2026-07-10-reach-dl-error-visibility-design.md`
   - Plan: `docs/superpowers/plans/2026-07-10-reach-dl-error-visibility.md`
3. **Side panel + queue + pause/resume** (merged, not yet pushed). Turns the one-shot toolbar button into a download manager: side panel with per-item progress/status/controls, a sequential browser-session queue owned by the service worker, pause/resume/cancel (kill the process group / `--continue`), and a "Save with reach-dl" context-menu entry. See §2 for the architecture and §4 for the wire-contract addition.
   - Spec: `docs/superpowers/specs/2026-07-12-reach-dl-side-panel-queue-design.md`
   - Plan: `docs/superpowers/plans/2026-07-12-reach-dl-side-panel-queue.md`
4. **Configurable download destination** (`feat/download-dir`, complete and about to be merged locally, not yet pushed). Adds a **Save-to** field in the panel footer (empty = `~/Downloads`); the host resolves the destination per download (request `dir` → `REACH_DL_DIR` env var → `~/Downloads`), validates it (absolute, exists, is a directory, writable), and fails loudly with `bad-dir` on an invalid explicit value rather than falling back silently — folders are never created. Also fixes done paths to always be absolute (yt-dlp's reported destination is often relative; the host joins it onto the resolved folder). See §3 for `host/config.go`/`ext/panel.*`/`ext/background.js` and §4 for the wire-contract addition.
   - Spec: `docs/superpowers/specs/2026-07-12-reach-dl-download-destination-design.md`
   - Plan: `docs/superpowers/plans/2026-07-12-reach-dl-download-destination.md`
5. **Direct mode** (`feat/direct-mode`, complete, about to be merged locally, not yet pushed). Adds a **"Download through TYO Reach"** toggle in the panel footer, default **ON** (`chrome.storage.local` key `useReach`, absent = true). Turning it off sends `direct: true`; the host skips proxy-port resolution and the proxy-listening check and omits `--proxy` — the download runs over the machine's own connection/IP, no Reach quota consumed, no geo-unblocking. Toggle on with Reach not running is unchanged: the `reach-off` error. `BuildArgs` was refactored to take a `RunSpec` struct (see §3). No new error codes. See §2 for the architecture note, §3 for `ext/background.js`/`ext/panel.*`/`host/runner.go`, and §4 for the wire-contract addition.
   - Spec: `docs/superpowers/specs/2026-07-12-reach-dl-direct-mode-design.md`
   - Plan: `docs/superpowers/plans/2026-07-12-reach-dl-direct-mode.md`

6. **Parallel downloads** (`feat/parallel-downloads`, complete, not yet merged). Adds two panel toggles: **"Download in parallel across sites"** (default ON) allows more than one download to run at once, one per hostname, with different sites running concurrently and no total cap; a nested **"Full parallel"** toggle (default OFF) ignores site grouping entirely and caps total concurrency at a user-set `maxConcurrent` (default 6, clamped 1–20). Turning the parallel toggle off restores the original strictly-sequential behavior. `ext/background.js`'s single `active` var became an `activeDownloads` map keyed by item id; `ext/queue.js` gained `hostnameOf`/`clampMaxConcurrent` and an extended `nextRunnable(queue, runningHostnames)`. Also fixes a latent host-side race: `host/logging.go`'s `AppendLog()` now holds an `flock` across its stat/truncate/append sequence, since parallel host processes can now genuinely write to the shared log concurrently. See §2 for the architecture note, §3 for the touched files, and no wire-contract change — entirely extension-side plus the one host logging fix.
   - Spec: `docs/superpowers/specs/2026-08-17-reach-dl-parallel-downloads-design.md`
   - Plan: `docs/superpowers/plans/2026-08-17-reach-dl-parallel-downloads.md`

7. **Toolbar button opens panel only; new in-panel Download button** (`feat/parallel-downloads`, complete, not yet merged; done directly after the parallel-downloads pass, no separate spec/plan doc — small enough to skip that ceremony). `chrome.action.onClicked` no longer enqueues the current tab, it only opens the side panel (`chrome.sidePanel.open`). A new **"Download this page"** button in the panel header queries the currently active tab (`chrome.tabs.query({active:true, currentWindow:true})`, no new permission needed — `host_permissions: ["<all_urls>"]` already exposes `url`/`title`) and sends the existing `{cmd:"enqueue", url, title}` runtime message, so it goes through the same `enqueue()` → `pump()` path (and the same concurrency rules from pass 6) as the context menu already did. The context menu itself is unchanged — still enqueues immediately on right-click. See §2 for the architecture note and §3 for `ext/background.js`/`ext/panel.*`.

## 7. Deferred / next

The panel/queue/pause-resume round (§6.3) is built. Next, in likely order:

1. **Quality/format selection.** A new wire request type (host runs `yt-dlp -J`/`-F` to list formats) and a picker in the panel row before an item is confirmed into the queue. This is a wire-contract addition and a new UI surface — wants its own spec before implementation.
2. **Detection badge + count.** A content script that sniffs `<video>` tags / HLS manifests on the page to light up the toolbar icon proactively (the way Video DownloadHelper does), rather than requiring the user to already know there's something to save. Big new surface (`content_scripts` on `<all_urls>`) and only ever heuristic — yt-dlp remains the real arbiter of what's actually downloadable. Needs its own design pass.

## 8. Known limitations & posture

- **MV3 service-worker lifetime.** An open native-messaging port keeps the service worker alive for the duration of a download in Chrome ≥ 110's extended lifetimes, so the common case is fine. If the SW is nonetheless killed/restarted mid-download (rarer, but possible during a long idle phase), the port dies with it, the host observes EOF and kills its `yt-dlp` child (`.part` kept), and on the next SW wakeup `reconcile()` marks that queue item `paused`+`resume:true` — the user sees "Paused — resumable" and can hit Resume. Documented in README.
- **Session queue dies with the browser, by design.** `chrome.storage.session` is browser-lifetime, not persisted to disk — closing the browser drops the whole queue. This is intentional (matches the local-only, no-daemon posture in §1): any `.part` file already on disk survives, so re-adding the same URL after restart resumes it via `--continue` rather than starting over.
- **Log is a single capped file** (256 KB; reset to empty when over cap — not rolling history). Contains video/CDN URLs (short-lived tokens), **never cookie values**. Local-only.
- **`<all_urls>` host permission** is required to read cookies for arbitrary video sites; documented as the security surface. Cookies go only to the local host + `yt-dlp`, and are read fresh at dispatch — never stored in the queue or on disk.
- **Liability posture (design constraint, not legal advice):** framing stays neutral ("save the video you're watching", legitimate uses first — never "download YouTube"); the whole stack lives under `e-tang/reach-dl`, off the TYO brand; `yt-dlp` is user-installed, never bundled/fetched. A real IP lawyer should review before any wide launch.
- **Common failure = stale `yt-dlp`.** A `403`/HTTP error is most often fixed by `yt-dlp -U`. For Cloudflare-fronted sites, the UA teleport keeps `cf_clearance` valid where the bare CLI often can't.

## 9. Working conventions (for agents)

- Commit/push only when the user asks. Branch for feature work off `main`; merge back with `--no-ff`.
- `yt-dlp` is never bundled or fetched — keep it that way.
- Keep the host↔extension wire strings in sync via the `host/types.go` `Msg*`/`Code*` constants and the matching literals in `background.js`.
- The built host binary `host/reach-dl-host` is gitignored — never commit it.
