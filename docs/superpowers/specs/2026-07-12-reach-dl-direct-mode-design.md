# reach-dl — direct mode (download without the Reach proxy) (design)

**Date:** 2026-07-12
**Status:** proposed — toggle approach chosen by recommendation (user AFK), pending review
**Builds on:** `2026-07-12-reach-dl-download-destination-design.md` (panel settings pattern, wire conventions)

## 1. Motivation

Every download currently rides `--proxy http://127.0.0.1:<port>` and the host refuses outright when the Reach proxy isn't listening. But most videos aren't geo-blocked — the README already tells users to fetch those directly to save quota, and the extension can't. Direct mode closes that gap (and unblocks demo/screenshot sessions on machines where the browser can't reach the gateway).

## 2. Decision: explicit toggle, not auto-fallback

A **"Download through TYO Reach" checkbox** in the panel footer, **checked by default**. Auto-fallback was rejected: silently switching modes changes which network (and IP) a download exits through — that must never be a surprise. With the toggle ON and Reach off, the `reach-off` error still fires, unchanged; that is now a deliberate user choice, not a dead end.

## 3. Extension changes

- **Panel** (`ext/panel.html/css/js`): checkbox + label "Download through TYO Reach" in the footer above the Save-to field. Persisted to `chrome.storage.local` key `useReach` on change; **absent = true** (existing users keep proxied behavior with no migration). Loaded in `load()` alongside `downloadDir`.
- **Service worker** (`ext/background.js`): `pump()` reads `useReach` in the same `chrome.storage.local.get` as `downloadDir`; when `useReach === false`, the request includes `direct: true` (field omitted otherwise, matching the `dir` convention).
- No per-item mode marker in the queue (YAGNI) — the toggle is global and visible.

## 4. Wire contract (additive)

`Request` gains one optional field:

```json
{ "url": "…", "cookies": […], "userAgent": "…", "continue": true, "dir": "…", "direct": true }
```

Absent/false → proxied flow exactly as today. No new message types or error codes.

## 5. Host changes

- **`types.go`** — `Direct bool \`json:"direct"\`` on `Request`.
- **`runner.go`** — `BuildArgs` has hit the positional-parameter threshold flagged in an earlier review; it becomes struct-based:

```go
// RunSpec describes one yt-dlp invocation.
type RunSpec struct {
	Port      int    // Reach proxy port; ignored when Direct
	Direct    bool   // true -> no --proxy (download over the machine's own connection)
	Jar       string // cookies.txt path
	URL       string
	UserAgent string
	Continue  bool
}

func BuildArgs(s RunSpec) []string
```

Arg order preserved from today: `--proxy` (unless `Direct`), `--cookies`, `--newline`, `--continue`, `--user-agent`, URL.
- **`handler.go`** — the port-resolve + proxy-listening block runs only when `!req.Direct`; in direct mode neither `ResolvePort` nor `ProxyListening` is called. Everything downstream (dir resolution, jar, run, logging, done/error) is identical in both modes.

## 6. Error handling

- Toggle ON + Reach off → `reach-off` error, byte-identical to today.
- Direct-mode failures are ordinary `download-failed` errors (yt-dlp's real error line, log path, `yt-dlp -U` hint) — nothing new.

## 7. Testing

- `runner`: `BuildArgs` table tests migrated to `RunSpec`; new case `Direct: true` → no `--proxy` pair, everything else in order; combined case Direct+Continue+UserAgent.
- `handler`: direct request → `ProxyListening` and `ResolvePort` fakes not called (recorded flags), args reach `RunDownload` without `--proxy`; non-direct behavior unchanged (existing tests).
- `ext`: no new pure logic (a checkbox and a storage read) — covered by the manual smoke test: toggle off → download succeeds with Reach stopped; toggle on + Reach stopped → reach-off row; default (fresh profile) is ON.

## 8. Docs

- README: describe the toggle; invert the quota advice (direct downloads don't touch Reach data — keep the toggle off unless the video is actually geo-blocked); note the privacy nuance (direct downloads exit over your own connection/IP).
- STATE.md: §2 flow line, §3 rows, §4 wire example + note, §5 smoke-test items.

## 9. Out of scope (YAGNI)

Per-item mode override; auto-fallback; a third "custom proxy" mode; recording the mode used on finished rows.
