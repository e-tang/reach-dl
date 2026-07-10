# reach-dl error visibility & reliability pass — design

**Date:** 2026-07-10
**Status:** Approved (brainstorming) — ready for implementation planning
**Repo:** `e-tang/reach-dl`, branch `feat/error-visibility` (off `main`)

## 1. Purpose

A small, standalone pass that fixes the failure mode that just bit a user: a
download failed and the extension showed a **misleading, uncopyable** message
("IO error / closed file") when the real cause was an HTTP `403` from an
out-of-date `yt-dlp`. This slice makes failures **legible** (you can see and copy
the real error) and removes two common causes of failure. It ships *before* the
larger side-panel/queue work and shares none of that work's architecture risk.

Concretely, this pass would have shown "403 Forbidden" immediately and hinted
"run `yt-dlp -U`" — turning a 20-minute mystery into a 20-second fix.

## 2. Scope

### In scope
1. **Host run log.** The host appends each run's full detail (the exact command,
   `yt-dlp`'s complete stdout+stderr, exit status, timestamp) to a rolling log
   file, so the precise error is always readable/copyable without a panel.
2. **Better surfaced error line.** The `detail` the host returns on failure is
   the last `ERROR:`-prefixed line from `yt-dlp` (its canonical error, e.g. the
   `403`), not merely the last non-empty stderr line (which was the misleading
   "closed file").
3. **User-Agent teleport.** The extension sends its browser User-Agent alongside
   the URL and cookies; the host passes it to `yt-dlp` as `--user-agent`. This
   makes Cloudflare `cf_clearance` cookies valid (they are bound to IP **and**
   User-Agent), fixing a common `403` on Cloudflare-fronted sites.
4. **Staleness hint.** On an HTTP/`403`-class failure, the extension's
   notification appends a hint to update `yt-dlp` (`yt-dlp -U`), since a stale
   `yt-dlp` is the single most common cause.

### Explicitly out of scope (YAGNI / deferred to the panel round)
- No side panel, no download queue, no pause/resume.
- No in-extension log viewer UI (the log is a file the user opens; the panel
  round can render it later).
- No log rotation beyond a simple size cap (§5).
- No change to the proxy/port/cookie-jar logic already shipped.

## 3. Architecture

Two components change; the wire contract gains one optional field. No new
processes, no daemon — the model is unchanged from what shipped.

- **Extension (`ext/background.js`):** collect `navigator.userAgent` in the
  service worker and include it in the message: `{ url, cookies, userAgent }`.
  On a failed download, enrich the notification with the staleness hint (for
  HTTP/403-class errors) and the log-file path.
- **Host (`host/`):** accept the optional `userAgent`; pass `--user-agent` to
  `yt-dlp` when present. Write a run log. Improve the failure `detail` to prefer
  the `ERROR:` line.

### Wire contract change (additive, backward-compatible)

Extension → host request gains one optional field:
```json
{ "url": "…", "cookies": [ … ], "userAgent": "Mozilla/5.0 …" }
```
`userAgent` absent → host omits `--user-agent` (today's behavior). The host→
extension messages are unchanged (`progress`/`done`/`error`), except `error`
`detail` is now the `ERROR:` line when one exists.

## 4. Data flow (failure path, the one that matters here)

```
click → extension sends { url, cookies, userAgent }
   host: append "== <ts> <url>" + full yt-dlp stdout/stderr + exit to reach-dl.log
   host: on non-zero exit → detail = last "ERROR: …" line (else last non-empty line)
   host → { type:"error", code:"download-failed", detail:"ERROR: … HTTP Error 403: Forbidden" }
   extension notification:
     "Download failed: ERROR: … 403 Forbidden
      · your yt-dlp may be outdated — run: yt-dlp -U
      · full log: ~/.local/share/reach-dl/reach-dl.log"
```

## 5. Design details

- **Log location.** Linux: `${XDG_DATA_HOME:-~/.local/share}/reach-dl/reach-dl.log`.
  macOS: `~/Library/Logs/reach-dl/reach-dl.log`. Created (dir + file) on first
  write; failure to open the log must **never** break a download (best-effort;
  log-open errors are ignored).
- **Log size cap.** Before appending, if the file exceeds ~256 KB, truncate it
  (start fresh). Keeps history bounded and avoids unbounded growth; a single run
  is far under the cap, so the most recent run is always fully present. (Rolling
  N-file rotation is deferred — YAGNI.)
- **Log content & privacy.** The log contains the video URL, `yt-dlp`'s output,
  and possibly signed CDN URLs (which embed short-lived tokens). It does **not**
  contain the cookie jar contents (the jar is a separate temp file; only its path
  may appear in the command line — and the command logged should show
  `--cookies <path>` and `--user-agent <ua>`, not cookie values). This matches
  the local-only principle: the log stays on the user's machine.
- **Error-line extraction.** New/updated helper: from `yt-dlp` stderr, return the
  last line beginning with `ERROR:` (trimmed); if none, fall back to the last
  non-empty line; if stderr is empty, `"yt-dlp failed"`. Replaces the current
  `tail()` behavior for the returned `detail` (the full text still goes to the
  log).
- **Staleness-hint heuristic (extension).** Append the `yt-dlp -U` hint when the
  error `detail` matches an HTTP-status pattern — contains `HTTP Error` or a
  ` 4NN`/` 5NN` status, or the substrings `403`/`Forbidden`. Kept simple; a false
  positive only adds a harmless suggestion.
- **User-Agent source.** The service worker's `navigator.userAgent` (the
  browser's UA). Sent as-is; host passes it verbatim to `--user-agent`.

## 6. Error handling

- Log open/write failure → ignored; the download proceeds and status is still
  reported over the pipe. Observability is best-effort, never load-bearing.
- `userAgent` empty/absent → `--user-agent` omitted (unchanged behavior).
- All existing error codes and the cookie-jar 0600/cleanup behavior are
  unchanged.

## 7. Testing

- **Host — error-line extraction:** unit tests — stderr with an `ERROR:` line
  among other lines returns that line; multiple `ERROR:` lines returns the last;
  no `ERROR:` returns last non-empty; empty returns `"yt-dlp failed"`.
- **Host — arg building:** `--user-agent <ua>` present when UA supplied, absent
  when empty.
- **Host — logging:** writing a run appends the expected header/exit lines;
  exceeding the size cap truncates; an unwritable log path does not error the
  run (best-effort).
- **Extension:** `node --check` passes; manual smoke — a forced failure shows the
  `ERROR:` line + staleness hint + log path in the notification; a Cloudflare
  site that 403'd via CLI now succeeds through the extension (manual, user side).

## 8. Relationship to the panel round

Everything here is forward-compatible with the deferred side-panel + queue +
pause/resume design (browser-lifetime, sequential queue, pause via kill +
`--continue`). The panel will *render* the log/errors this pass produces and reuse
the `userAgent` field; nothing here needs to be redone.
