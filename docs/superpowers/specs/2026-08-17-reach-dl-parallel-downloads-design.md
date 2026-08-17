# reach-dl — parallel downloads (design)

**Date:** 2026-08-17
**Status:** approved, ready for planning

## 1. Problem

Today the download queue is strictly sequential — one native connection, one running `yt-dlp`, at a time (`ext/background.js`'s single `active` variable, `ext/queue.js`'s `nextRunnable`). This was a deliberate decision (see `docs/STATE.md` §7.3, "deliberately deferred") based on the Reach proxy gateway being single-instance and tuned for browsing, not bulk transfer.

The user wants this made configurable: an option to run downloads in parallel, with the specific case of **videos from different sites downloading simultaneously** while same-site videos still queue behind each other (to avoid hammering a single site/gateway with concurrent requests), plus an override for **fully parallel with a cap** when the user wants maximum throughput regardless of site.

## 2. Settings & UI — three modes

New `chrome.storage.local` keys, alongside the existing `useReach`/`downloadDir`:

| Key | Type | Default | Meaning |
|---|---|---|---|
| `parallel` | bool | `true` | Master switch. Off = today's strictly sequential behavior. |
| `fullParallel` | bool | `false` | Only meaningful when `parallel` is true. Off = per-site serial/cross-site parallel. On = ignore site grouping entirely. |
| `maxConcurrent` | number | `6` | Only used when `fullParallel` is true. Clamped to **1–20**. |

Panel footer (`ext/panel.html`/`panel.js`/`panel.css`), nested checkboxes below the existing "Download through TYO Reach" toggle:

```
[x] Download in parallel across sites
    [ ] Full parallel (ignore site) — max [ 6 ] concurrent     ← disabled/greyed unless the box above is checked
```

Behavior matrix:

| `parallel` | `fullParallel` | Behavior |
|---|---|---|
| off | – | Sequential — one download at a time (unchanged) |
| on | off | Per-site serial, cross-site parallel — uncapped, at most one running item per hostname |
| on | on | Fully parallel, ignoring site — up to `maxConcurrent` running at once, same-site videos included |

`maxConcurrent` is a plain number input. Out-of-range or non-numeric input is **silently clamped** to 1–20 (not a loud `bad-*` failure like `downloadDir`) — this is a performance knob, not a correctness path; clamping is expected UX, like a volume slider.

Site grouping uses the **exact hostname** (`new URL(item.url).hostname`) — `www.youtube.com` and `m.youtube.com` count as different sites. No registrable-domain (eTLD+1) normalization.

## 3. Queue semantics (`ext/queue.js`)

Two new pure helpers, unit-tested via `node --test`, no `chrome.*` dependency:

- `hostnameOf(url)` — `new URL(url).hostname`; falls back to the raw string if the URL fails to parse (defensive only — enqueue already validates `https?:` URLs).
- `nextRunnable(queue, runningHostnames = new Set())` — extends the existing signature. Returns the first `queued` item whose hostname is not in `runningHostnames`. Default empty set preserves today's behavior for any caller that doesn't pass one.

`badgeFor(queue)` changes: today it shows the single running item's percent. With multiple running items, show the **count** of running items (e.g. `"3"`, same grey badge color) when more than one is running; fall back to percent when exactly one is running. Matches the panel's existing "`N downloading`" summary text — no new color/meaning introduced.

## 4. Background worker (`ext/background.js`)

**`active` (single var) → `activeDownloads` (Map)**, keyed by item id: `{ id, port, hostname }`.

**`pump()` becomes reentrant.** Each call:

1. Reads `parallel` / `fullParallel` / `maxConcurrent` from `chrome.storage.local`.
2. Computes `capacity` — `1` if `!parallel`, `Infinity` if `parallel && !fullParallel`, else `clamp(maxConcurrent, 1, 20)`.
3. Computes `blockSameSite` — `true` only when `parallel && !fullParallel`.
4. If `activeDownloads.size >= capacity`, returns.
5. Inside the existing `mutateQueue` serialized chain, atomically claims the next runnable item via `nextRunnable(queue, blockSameSite ? runningHostnamesFromActiveDownloads() : new Set())`. If nothing claimable, returns.
6. Starts that download (read cookies → `connectNative` → `postMessage`, same wire contract as today) **without awaiting completion**, then calls `pump()` again immediately so a second eligible item (different slot and/or different site) can start right away rather than waiting for the first to finish.

**Per-item handlers** — `onHostMessage`, `finish`, `onHostDisconnect`, `pauseOrCancel` — change their single `active.id === id` check to an `activeDownloads.get(id)` lookup. Purely mechanical: each event is already keyed by item id. `finish()` still calls `pump()` after removing its entry from the map, so a freed slot/site gets refilled.

No change to the native-messaging wire contract (§4 of `docs/STATE.md`) — this is entirely extension-side except §5 below.

## 5. Host-side fix: concurrent log writes (`host/logging.go`)

Each `connectNative` call spawns an independent host process running its own `yt-dlp`; there is no shared server state, so parallel downloads need no host concurrency changes **except** `AppendLog()`. It currently does `Stat → (maybe) Truncate → Open(O_APPEND) → Write` as unlocked, separate syscalls. With at most one host process running at a time this race could never fire; genuine parallel host processes can now interleave — two processes both see over-cap and both truncate, or one truncates mid-write of another, losing part of a log entry.

This was a latent bug the current design made unreachable; parallel downloads make it real and easily reproducible, so it's an in-scope targeted fix:

- Wrap the stat/truncate/append sequence in an advisory `flock` (`syscall.Flock`, `LOCK_EX`, released via `defer`) on the log file for the duration of `AppendLog()`.
- Unix-only (`syscall.Flock`) is acceptable — no file in `host/` has a Windows branch today (`runtime.GOOS` only distinguishes `darwin` vs. everything-else).
- Still best-effort: a lock or write error is ignored, same posture as today ("logging must never break a download").

## 6. Testing

- `ext/queue.test.js`: `hostnameOf()` (valid + malformed URL), `nextRunnable(queue, runningHostnames)` (blocks a same-hostname queued item, passes through a different-hostname one, default-empty-set backward compatibility), `badgeFor()`'s new multi-running branch.
- `host/logging_test.go` (new or extended): concurrent-writers test — N goroutines calling `AppendLog()` on the same path simultaneously; assert no panic/corruption and `go test -race` stays clean.
- Manual browser smoke test (add to the pending list in `docs/STATE.md` §5):
  - Parallel on, full-parallel off: queue 2 items from different sites, confirm both run at once; queue 2 items from the *same* site, confirm the second waits for the first.
  - Full-parallel on with `maxConcurrent` = 2: queue 3+ same-site items, confirm only 2 run concurrently, the 3rd waits for a slot.
  - Parallel off: confirm today's strictly-sequential behavior is unchanged.
  - Toolbar badge shows a running count (not a percent) when more than one item is running.

## 7. Out of scope

- Windows support for the `flock` fix (project doesn't support Windows today).
- Registrable-domain (eTLD+1) grouping — exact hostname only.
- Any change to the Reach proxy/host wire contract.
- A UI affordance for tuning `maxConcurrent`'s clamp range (1–20 is a fixed constant, not user-configurable).
