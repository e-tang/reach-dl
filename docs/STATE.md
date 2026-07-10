# reach-dl — current state (handoff)

**Last updated:** 2026-07-10
**Repo:** `github.com/e-tang/reach-dl` (public, personal/community — deliberately *not* under the TYO Reach brand)
**Local checkout:** `/data/tyolab/node/reach-dl`, branch `main`
**Push state:** the **one-click downloader** is pushed (`origin/main` @ `306faa5`). The **error-visibility pass** is merged to local `main` but **not yet pushed** (local `main` is ~9 commits ahead of `origin`). Push with `git push origin main` when ready — it publishes publicly.

This document is the single-page orientation for anyone (human or agent) resuming work. Authoritative design/plan docs are under `docs/superpowers/` (linked below).

---

## 1. What it is

A **one-click, local, private** video downloader for [TYO Reach](https://reach.tyo.com.au) users. A sideloaded Chromium extension adds a toolbar button; clicking it downloads the video on the current page — through the user's Reach proxy, using their own site cookies, entirely on their own machine.

**Core principle — local-only:** the page URL and cookies go *browser → local OS pipe → `yt-dlp`*, never over a network. There is **no server, no broker, no daemon**. The browser launches a short-lived Go host over native messaging; the host runs the user-installed `yt-dlp` and exits. This is the product's privacy story, not an implementation accident.

`yt-dlp` is **user-installed** on `PATH` — the project never bundles or fetches it (deliberate, for liability distance; see §8).

## 2. Architecture

Three components, one additive wire contract, no persistent processes.

```
[toolbar click]
   ext/background.js (MV3 service worker)
     reads: active-tab URL + that URL's cookies + navigator.userAgent
        │  chrome.runtime.connectNative("com.e_tang.reach_dl")   (stdio pipe, no port)
        ▼
   host/  (Go, ~/.local/bin/reach-dl-host)
     resolve Reach proxy port (env REACH_PROXY_PORT → TYOReach config http_port → 8082)
     verify proxy listening; write teleported cookies to a temp Netscape jar (0600, deleted after)
     run: yt-dlp --proxy http://127.0.0.1:<port> --cookies <jar> [--user-agent <ua>] --newline <url>
     append full run output to the log; stream progress/done/error back up the pipe
        ▼
   file → ~/Downloads;  cookies never leave the machine
```

- **No side panel / no queue / no pause-resume yet.** Today it is a single toolbar button that downloads the current tab immediately, with a one-at-a-time busy guard, a status badge, and notifications. (The panel/queue/pause-resume design is banked — see §7.)
- **install/install-host.sh** builds the host and registers the native-messaging manifest per Chromium-family browser.

## 3. File map

| Path | Responsibility |
| --- | --- |
| `ext/manifest.json` | MV3 manifest. Permissions `cookies`, `nativeMessaging`, `notifications`; `host_permissions: ["<all_urls>"]` (needed to read cookies for any video site). |
| `ext/background.js` | Service worker: on click → collect `{url, cookies, userAgent}` → `connectNative` → badge/notification status. Busy guard prevents overlapping downloads. |
| `ext/icons/` | Toolbar icons (48/128 PNG). |
| `host/main.go` | Native-messaging stdin/stdout loop; wires real dependencies into `Handler`. |
| `host/handler.go` | Orchestrates one request (injectable deps for testing); logs every run; on failure surfaces the `ERROR:` line + log path. |
| `host/types.go` | Wire types: `Request{url,cookies,userAgent}`, `OutMsg{type,percent,line,path,code,detail,logPath}`, `Cookie`, and the `Msg*`/`Code*` constants (single-sourced wire strings). |
| `host/nativemsg.go` | 4-byte little-endian length-prefixed framing (read/write). |
| `host/config.go` | Proxy-port resolution + TYOReach config path + `~/Downloads`. |
| `host/cookies.go` | Chrome cookie → Netscape `cookies.txt` jar (0600). |
| `host/proxy.go` | "Is the Reach proxy listening?" TCP check. |
| `host/runner.go` | `BuildArgs` (incl. `--user-agent`), `RunDownload` (returns dest + full output + exit err), `ParsePercent`, `ErrorLine`. |
| `host/logging.go` | `LogPath()` (OS-specific) + best-effort size-capped `AppendLog()`. |
| `host/*_test.go` | 37 unit tests (framing, config, cookies, proxy, runner incl. a real-subprocess test, handler with fakes, logging). |
| `install/install-host.sh` | `install-host.sh <EXTENSION_ID>` — builds host → `~/.local/bin/reach-dl-host`, writes native-messaging manifests. |
| `reach-dl` | Pre-existing bash CLI wrapper (`yt-dlp` through the Reach proxy). The Go host mirrors its port-resolution logic. |
| `README.md` | User-facing install/usage + troubleshooting. |

## 4. Wire contract (extension ↔ host)

Native messaging: **4-byte little-endian length prefix + UTF-8 JSON**, both directions. Host name: `com.e_tang.reach_dl`.

**Extension → host** (one per click):
```json
{ "url": "https://…",
  "cookies": [ { "domain","name","value","path","secure","hostOnly","httpOnly","expirationDate","session" } ],
  "userAgent": "Mozilla/5.0 …" }
```
`userAgent` is optional; absent → host omits `--user-agent` (unchanged behavior).

**Host → extension** (zero+ `progress`, then one terminal `done`/`error`):
```json
{ "type": "progress", "percent": 42.3, "line": "[download] 42.3% …" }
{ "type": "done", "path": "/home/u/Downloads/Title.mp4" }
{ "type": "error", "code": "download-failed", "detail": "ERROR: … 403 Forbidden", "logPath": "~/.local/share/reach-dl/reach-dl.log" }
```
Error `code` ∈ `reach-off | yt-dlp-missing | bad-request | download-failed | internal`.

## 5. Build / install / test

```sh
# Host tests (from repo root)
cd host && gofmt -l . && go vet ./... && go test -race ./...   # all green, race-clean

# Extension syntax
node --check ext/background.js

# Install (one-time, per machine):
#  1. install yt-dlp on PATH:  https://github.com/yt-dlp/yt-dlp#installation  (keep current: yt-dlp -U)
#  2. load ext/ unpacked in chrome://extensions (Brave/Chrome), copy the extension ID
#  3. ./install/install-host.sh <EXTENSION_ID>    # builds host + writes manifests; restart browser
```

**Still pending (needs a real browser + GUI — cannot be done by a headless agent):** the end-to-end browser smoke test — load unpacked, run the installer with the real extension ID, turn Reach on, click the button, confirm a file lands in `~/Downloads`, and confirm failure notifications show the real error + log path.

## 6. What's shipped (two passes)

1. **One-click downloader** (merged + pushed). Extension + Go host + installer + README.
   - Spec: `docs/superpowers/specs/2026-07-10-reach-dl-one-click-downloader-design.md`
   - Plan: `docs/superpowers/plans/2026-07-10-reach-dl-one-click-downloader.md`
2. **Error visibility & reliability** (merged, not yet pushed). Surfaces `yt-dlp`'s real `ERROR:` line (not a misleading tail); a capped run log at `~/.local/share/reach-dl/reach-dl.log` (macOS `~/Library/Logs/reach-dl/`); **User-Agent teleport** → `--user-agent` (keeps Cloudflare `cf_clearance` valid); `yt-dlp -U` staleness hint on HTTP/403 failures.
   - Spec: `docs/superpowers/specs/2026-07-10-reach-dl-error-visibility-design.md`
   - Plan: `docs/superpowers/plans/2026-07-10-reach-dl-error-visibility.md`

## 7. Deferred / next: side panel + queue + pause-resume

Design was brainstormed and its key decisions approved, but **no spec file exists yet** — capture is here. When resuming, write it up as a proper spec (`docs/superpowers/specs/…-side-panel-queue-design.md`) → plan → build (subagent-driven).

**Approved decisions:**
1. **Browser-lifetime** — the extension owns the queue (in `chrome.storage.session`, so cookies never hit disk); downloads run while the extension is open. **No background daemon** (preserves §1). Closing the browser pauses the queue; `.part` files on disk let it resume.
2. **Sequential** — one download at a time (the Reach gateway is single-instance, tuned for browsing not bulk).
3. **Pause = kill + `--continue`** — pause disconnects the active download's port (host kills its `yt-dlp` child; `.part` kept), worker advances; resume re-enqueues with `--continue`.
4. **Side panel primary** (`chrome.sidePanel`); the toolbar button opens it and enqueues the current tab.

**Host changes it will need:** kill the `yt-dlp` child on port disconnect / stdin EOF (today it runs to completion); accept a `continue` bool → append `--continue`.

**Already landed toward it (from the error-visibility pass):** the run log and the `userAgent` field — the panel should *render* the log/errors this pass already produces and reuse `userAgent`. Nothing there needs redoing.

## 8. Known limitations & posture

- **MV3 service-worker lifetime.** The download runs in the host process (independent of the browser), so if the service worker is killed during a long *silent* phase the file still completes — only the toolbar badge may stick on `…`. Cosmetic; documented in README. (The panel round can add a host heartbeat if desired.)
- **Log is a single capped file** (256 KB; reset to empty when over cap — not rolling history). Contains video/CDN URLs (short-lived tokens), **never cookie values**. Local-only.
- **`<all_urls>` host permission** is required to read cookies for arbitrary video sites; documented as the security surface. Cookies go only to the local host + `yt-dlp`.
- **Liability posture (design constraint, not legal advice):** framing stays neutral ("save the video you're watching", legitimate uses first — never "download YouTube"); the whole stack lives under `e-tang/reach-dl`, off the TYO brand; `yt-dlp` is user-installed, never bundled/fetched. A real IP lawyer should review before any wide launch.
- **Common failure = stale `yt-dlp`.** A `403`/HTTP error is most often fixed by `yt-dlp -U`. For Cloudflare-fronted sites, the UA teleport keeps `cf_clearance` valid where the bare CLI often can't.

## 9. Working conventions (for agents)

- Commit/push only when the user asks. Branch for feature work off `main`; merge back with `--no-ff`.
- `yt-dlp` is never bundled or fetched — keep it that way.
- Keep the host↔extension wire strings in sync via the `host/types.go` `Msg*`/`Code*` constants and the matching literals in `background.js`.
- The built host binary `host/reach-dl-host` is gitignored — never commit it.
