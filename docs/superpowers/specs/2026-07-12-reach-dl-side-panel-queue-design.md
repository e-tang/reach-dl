# reach-dl — side panel, queue & pause/resume (design)

**Date:** 2026-07-12
**Status:** draft — awaiting user review
**Builds on:** `2026-07-10-reach-dl-one-click-downloader-design.md`, `2026-07-10-reach-dl-error-visibility-design.md`, and the approved decisions in `docs/STATE.md` §7.

## 1. Motivation & research

Today reach-dl is a single toolbar button: click → download the current tab, one at a time. The most popular downloader extensions (Video DownloadHelper ~5M+ users, Video Downloader Professional/Plus, and the IDM/FDM browser integrations) converge on a download-manager UX:

1. a **panel listing downloads** with per-item progress, status, and controls;
2. a **queue** with pause/resume and cancel per item;
3. quality/format selection before download;
4. a badge count of detected media on the page;
5. a context-menu entry as a secondary trigger.

This round adopts (1), (2), and (5). (3) and (4) are deferred (see §10) — they fit our yt-dlp-delegation architecture differently and shouldn't block the core manager UX.

## 2. Scope

**In scope**

- Side panel (`chrome.sidePanel`) as the primary UI: queue rows with title, status, progress bar, and per-item pause / resume / cancel / remove.
- Browser-lifetime queue owned by the extension service worker, persisted in `chrome.storage.session`.
- Sequential worker: one download at a time (the Reach gateway is single-instance).
- Pause/resume: pause disconnects the item's native port → host kills its `yt-dlp` child (keeping the `.part` file); resume re-runs the item with `continue: true`.
- Context-menu entry ("Save with reach-dl") on pages and links, enqueueing into the same queue.
- Host changes: kill the `yt-dlp` child on stdin EOF; accept a `continue` flag.

**Out of scope (deferred, §10):** quality/format selection, on-page media detection + badge count, concurrent downloads, host heartbeat, persistent (disk) queue.

**Unchanged invariants:** local-only (no server/daemon/broker), `yt-dlp` user-installed and never bundled, cookies never written to disk except the 0600 temp jar the host already manages, wire framing unchanged.

## 3. Approaches considered

- **Queue in the service worker (chosen).** The SW owns the queue and worker loop; the panel is a pure view. Downloads continue with the panel closed; matches STATE.md §7 decision 1. An open native-messaging port keeps the MV3 service worker alive for the duration of a download (Chrome ≥ M110 extended lifetimes); between downloads the queue lives in `chrome.storage.session`.
- **Queue in the panel page.** Simpler, but downloads stop when the panel closes — rejected.
- **Queue in a persistent host process.** A daemon — violates the core local-only/no-daemon principle. Rejected.

One deliberate refinement over the §7 capture: §7 said "queue in `chrome.storage.session` so cookies never hit disk". We go further — **cookies are not stored in the queue at all**. `chrome.cookies.getAll({url})` needs no open tab, so the worker reads cookies fresh at dispatch time (the moment an item starts). Fresher cookies, nothing sensitive at rest anywhere.

## 4. Data model (`chrome.storage.session`, key `queue`)

```json
[
  {
    "id": "q_1720755600000_1",
    "url": "https://…",
    "title": "Page title at enqueue time",
    "addedAt": 1720755600000,
    "status": "queued",
    "percent": 0,
    "path": null,
    "error": null,
    "resume": false
  }
]
```

- `status` ∈ `queued | running | paused | done | error | canceled`.
- `error` (when status=error): `{ code, detail, logPath }` — exactly the host's error message fields.
- `resume: true` marks an item that was paused/interrupted and should be re-run with `continue: true`.
- No cookies, no userAgent in the item (both read/derived at dispatch).

**State machine** (pure functions in `ext/queue.js`, unit-testable):

```
queued ──dispatch──▶ running ──done──▶ done
                      │ ├──error──▶ error
                      │ └──pause──▶ paused (resume:true) ──resume──▶ queued
queued/paused/error ──remove──▶ (deleted)
running ──cancel──▶ canceled (.part kept on disk)
error ──retry──▶ queued (resume:true)
```

On SW startup, reconcile: any item found `running` (SW died mid-download; the port closed and the host killed the child) → `paused` with `resume: true`.

## 5. UX

- **Toolbar click** → opens the side panel *and* enqueues the current tab (approved §7 decision 4). Implemented via `chrome.action.onClicked` calling `chrome.sidePanel.open()` inside the gesture, then enqueueing. (If `onClicked` proves incompatible with panel opening in some Chromium versions, fall back to `setPanelBehavior({openPanelOnActionClick:true})` + a panel-side enqueue button — verify at build time.)
- **Context menu**: "Save with reach-dl" on `page` (enqueues tab URL) and `link` (enqueues link URL) contexts; also opens the panel.
- **Side panel** (plain HTML/CSS/JS, no framework):
  - Header: reach-dl title + queue summary ("2 queued · 1 downloading").
  - One row per item: title (fallback: hostname/URL), status text, progress bar while running, and controls — pause (running), resume (paused), retry (error), cancel (running), remove (any terminal state or queued).
  - Done rows show the saved filename; clicking shows the full path. Error rows show the same message `background.js#errorText` produces today, including the `yt-dlp -U` hint and log path.
  - Footer: "Clear finished" + the log-file path as selectable text.
- **Badge**: while a download runs, percent (as today); else if items are queued, the queued count; else the transient ✓/✗ flash. Notifications for done/error stay as-is (they matter when the panel is closed).
- The panel renders purely from `storage.session` via `chrome.storage.session.onChanged`; user actions go to the SW via `chrome.runtime.sendMessage({cmd, id, …})`. Single source of truth, no state in the panel.

## 6. Wire contract changes (additive)

`Request` gains one optional field:

```json
{ "url": "…", "cookies": […], "userAgent": "…", "continue": true }
```

`continue: true` → host appends `--continue` to the yt-dlp args (explicit even though resuming `.part` files is yt-dlp's default — it documents intent and guards against user config overriding it). Absent → unchanged behavior. `OutMsg` is unchanged.

**Connection lifecycle changes:** one `connectNative` per download attempt (already true in practice). Pause/cancel = the extension calls `port.disconnect()`; the host sees stdin EOF and must kill its `yt-dlp` child. No new message types — the extension initiated the kill, so nobody is listening for a reply.

## 7. Host changes

- **`runner.go`** — `RunDownload` becomes cancelable: it takes a `stop <-chan struct{}` (or `context.Context`); the child is started with `Setpgid: true`, and on stop the whole process group gets `SIGINT` (yt-dlp's interrupt handling keeps the `.part` file), escalating to `SIGKILL` after a 3s grace. The process group matters: yt-dlp spawns ffmpeg for merges/HLS.
- **`main.go`** — after reading a request, run `h.Handle(req)` while a goroutine keeps reading stdin; if it hits EOF (port disconnected) mid-download, fire the stop channel, wait for the handler to finish cleanup (jar removal, log append), and exit. The existing multi-request loop is kept for compatibility, but the extension sends one request per connection.
- **`handler.go`** — thread the stop channel through to `RunDownload`; a killed run is logged like any run ("interrupted by user") but sends nothing (port already closed; writes to the dead pipe are ignored/best-effort).
- **`types.go`** — `Continue bool \`json:"continue"\`` on `Request`; `BuildArgs` gains the flag.

## 8. Error handling

- All existing error codes and the error-visibility behavior (real `ERROR:` line, log path, `yt-dlp -U` hint) are preserved; errors now land on the queue row *and* the notification.
- Host-not-installed / port-connect failure: the item goes to `error` with the existing install-hint message.
- A paused/canceled item is **not** an error: the `.part` file stays in `~/Downloads`; resume re-enqueues with `continue: true` and yt-dlp picks the `.part` up. Cancel keeps the `.part` too (documented; a removed canceled row does not delete files — we never delete user files).
- Tab closed after enqueue: irrelevant — the item carries its URL, and cookies are read by URL at dispatch.
- Browser closed mid-download: port closes → host kills the child → `.part` remains. The session queue is gone (by design, §7 decision 1); the user re-adds the URL and yt-dlp resumes from the `.part`. README documents this.

## 9. Testing

- **Host (go test -race, extending the existing 37 tests):** `BuildArgs` with/without `continue`; a real-subprocess kill test (start a sleeping child via `RunDownload`, fire stop, assert process-group death and prompt return — mirrors the existing subprocess test); handler-with-fakes test for the interrupted path (jar removed, log written, nothing sent).
- **Extension:** `ext/queue.js` is a dependency-free pure module (state transitions, reconcile, next-item selection) tested with `node:test` (`node --test ext/`). `node --check` on all ext JS stays in the checklist.
- **Manual browser smoke test** (needs GUI, per STATE.md §5): enqueue two videos, watch sequential processing, pause/resume mid-download and confirm the `.part` resumes, cancel, error row rendering, context menu, panel-closed downloads continue.

## 10. Deferred (next rounds, in likely order)

1. **Quality/format selection** — a `list-formats` request type (host runs `yt-dlp -J`/`-F`) and a picker in the panel row before enqueue confirm. Wire-contract addition; wants its own spec.
2. **Detection badge + count** — a content script sniffing `<video>`/HLS manifests to light the icon like Video DownloadHelper. Big new surface (`content_scripts` on all sites) and only heuristic — yt-dlp is the real arbiter of supportability.
3. **Host heartbeat** — moot for badge-stickiness once the panel exists, revisit only if needed.
4. **Concurrency > 1** — deliberately out while the Reach gateway is single-instance.

## 11. File map changes

| Path | Change |
| --- | --- |
| `ext/manifest.json` | + `"sidePanel"`, `"contextMenus"` permissions; `"side_panel": {"default_path": "panel.html"}` |
| `ext/background.js` | Becomes queue owner: worker loop, dispatch (cookies read here), port lifecycle, pause/cancel via disconnect, context menu, badge, notifications |
| `ext/queue.js` | New — pure queue state machine shared by SW and tests |
| `ext/panel.html` / `ext/panel.css` / `ext/panel.js` | New — side panel view (renders `storage.session`, sends commands) |
| `ext/queue.test.js` | New — `node --test` unit tests |
| `host/types.go` | `Request.Continue`; args constant |
| `host/runner.go` | Cancelable `RunDownload` (process group + SIGINT/SIGKILL) |
| `host/main.go` | stdin-EOF watcher during a run |
| `host/handler.go` | Stop-channel plumbing; interrupted-run logging |
| `host/*_test.go` | New tests per §9 |
| `README.md` | Panel usage, pause/resume semantics, browser-close behavior |
| `docs/STATE.md` | Update after merge |

---

## Execution notes (2026-07-12)

- §5 badge: the transient ✓/✗ result flash was dropped during implementation — notifications already cover done/error, and the badge now goes running-% → queued-count → empty.
- §6: the extension always sends `continue: true` (not only on resume) so a user's `--no-continue` yt-dlp config can't break the re-add-after-restart resume story.
- §9 test command: use `cd ext && node --test` (current Node rejects `node --test ext/`).
- `serve()`'s design deviates from the plan's original sketch — see the amendment note in the plan; its busy rejection uses code `internal`.
