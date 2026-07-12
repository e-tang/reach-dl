# reach-dl — configurable download destination (design)

**Date:** 2026-07-12
**Status:** approved in discussion — spec for implementation
**Builds on:** `2026-07-12-reach-dl-side-panel-queue-design.md` (panel, queue, wire contract)

## 1. Motivation

Downloads land in a hardcoded `~/Downloads`. Users want to choose where files go. Decision (user): configure it in the panel, with a host-side environment fallback for CLI-ish setups.

## 2. Behavior

**Resolution order, first non-empty source wins:**

1. `dir` field on the download request — from the panel's "Save to" setting;
2. `REACH_DL_DIR` environment variable (as seen by the native host);
3. `~/Downloads` (existing default).

An invalid value from source 1 or 2 is a **loud error** (`bad-dir`), never a silent fallback to the next source — a typo must not scatter files somewhere unexpected. The default (3) is not validated beyond today's behavior.

**Validation (host, per download):** expand a leading `~/` via the user's home dir; require an absolute path after expansion; the path must exist and be a directory; probe writability by creating and deleting a temp file in it. Missing directories are **not** created.

## 3. Extension changes

- **Panel** (`ext/panel.html/css/js`): a "Save to" text input in the footer, placeholder `~/Downloads (default)`. Loaded from and saved to `chrome.storage.local` key `downloadDir` on Enter/blur (trimmed; empty string = unset/default). `storage.local`, not `sync` (paths are machine-specific) and not `session` (preferences survive restarts). No client-side path validation — the host is the authority.
- **Service worker** (`ext/background.js`): `pump()` reads `downloadDir` from `chrome.storage.local` at dispatch (same moment cookies are read) and, when non-empty, sends it as `dir` on the request.
- **Errors** (`ext/errors.js`): new `bad-dir` case — "Download folder problem: <detail>\n· fix the Save-to folder in the panel." (detail comes from the host and names the offending path, the problem, and the source).

## 4. Wire contract (additive)

`Request` gains one optional field:

```json
{ "url": "…", "cookies": […], "userAgent": "…", "continue": true, "dir": "~/Videos/reach" }
```

Absent/empty `dir` → host env/default resolution (old behavior). New error code `bad-dir` joins `reach-off | yt-dlp-missing | bad-request | download-failed | internal`. `OutMsg` shape unchanged.

## 5. Host changes

- **`config.go`** — new `ResolveDownloadDir(reqDir string, getenv func(string) string, home string) (string, error)`: implements §2 (precedence, `~` expansion, absolute-only, exists + is-dir + writable probe). Error messages name the path, the failure, and the source (`Save-to setting` vs `REACH_DL_DIR`). Pure enough for table tests (filesystem checks against `t.TempDir()`).
- **`types.go`** — `Dir string \`json:"dir"\`` on `Request`; `CodeBadDir = "bad-dir"` constant.
- **`handler.go`** — the `DownloadsDir func() string` dependency becomes `ResolveDir func(reqDir string) (string, error)`; resolution happens after the yt-dlp lookup, before the jar is written; failure sends `{type:"error", code:"bad-dir", detail:…}`.
- **Done-path fix (related):** yt-dlp's `Destination:` line is usually relative to the working dir, so today's `done.path` is often a bare filename. The handler now joins a non-absolute dest onto the resolved dir, so done rows and notifications show the real absolute path — which matters once files can land outside `~/Downloads`.

## 6. Error handling

- `bad-dir` renders in the panel row and notification via the shared `errorText`, with a pointer to the Save-to field.
- yt-dlp write failures inside a valid-at-probe-time dir still surface as `download-failed` with the real `ERROR:` line (unchanged).

## 7. Testing

- `config`: table tests for `ResolveDownloadDir` — request-dir wins over env; env wins over default; `~` expansion; relative path rejected; nonexistent / file-not-dir / unwritable (chmod 0500 tempdir) all `bad-dir`-shaped errors naming the source; empty everything → `~/Downloads`.
- `handler`: `bad-dir` emits the right code and skips the download; resolved dir reaches `RunDownload`; relative dest joined to dir in `done.path`, absolute dest passed through.
- `ext`: `errors.test.js` case for `bad-dir`. Panel input behavior is manual (smoke test: set dir → file lands there; nonexistent dir → clear error row; clear field → back to `~/Downloads`; `REACH_DL_DIR` respected when the field is empty).

## 8. Out of scope (YAGNI)

Per-download destination override; native folder-picker UI; auto-creating directories; `storage.sync`; migrating old queue items (none carry a dir).
