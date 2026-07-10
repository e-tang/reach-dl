# reach-dl one-click downloader — design

**Date:** 2026-07-10
**Status:** Approved (brainstorming) — ready for implementation planning
**Repo:** `e-tang/reach-dl` (personal / community project — deliberately *not* under the TYO Reach brand)

## 1. Purpose

Give a Reach user a **one-click** way to download the video on the page they're
currently viewing, using their own logged-in session, entirely on their own
machine. Reach unblocks the video (geo/region); this feature is the convenience
layer that pulls it down without retyping `yt-dlp` flags or copying cookies by
hand.

The guiding principle — and the product story — is **local-only**: the video
URL and the site cookies travel *browser → local OS pipe → yt-dlp* and **never
cross a wire**. Cookies (live auth session tokens) never leave the user's
device. That local-only guarantee is the selling point, not a limitation:
unlike cloud/server downloaders (which only work if you hand a stranger's
server your accounts), nothing sensitive ever leaves your machine.

## 2. Scope

### In scope (v1)
- A sideloaded Chromium MV3 **browser extension** with a single toolbar button.
- A small **native-messaging host** binary that runs `yt-dlp` locally.
- **Cookie teleport**: the extension reads the current site's cookies and hands
  them to the host every time.
- Downloads routed through the Reach local proxy so region-locked videos work.

### Explicitly out of scope (YAGNI)
- No popup picker / playlist selection / per-item choosing (v1 = current tab).
- No format chooser (v1 = yt-dlp defaults).
- No "send to my server" / off-machine downloads / `tyo-mq` transport.
- No Firefox (Chromium only to start).
- **No bundling or downloading of `yt-dlp`** — the user installs it themselves
  (see §7). The project never ships or fetches the tool.

## 3. Target platforms

- **Browsers:** Brave + Chrome (one Chromium/MV3 codebase). Edge / Opera /
  Vivaldi come free since they load Chromium extensions. Firefox deferred.
- **OS:** Linux and macOS first (matches the existing `reach-dl` script and the
  native host's ability to shell out to `yt-dlp`). Windows is a later addition
  (native-host manifest lives in the registry rather than a file path).

## 4. Architecture (Option B — download stack fully separate from the TYO product)

All download-specific code lives under `e-tang/reach-dl`. The official TYO Reach
tray stays a **pure proxy** — it ships zero download code. The native-messaging
host is a separate small binary in this repo; it reads only the Reach **config
file** to discover the proxy port. This keeps the entire download capability
(extension + host + wrapper) under the personal/community brand, consistent with
how the downloader is kept off the TYO brand everywhere else (sideloaded mobile,
community `reach-dl`, user-installed `yt-dlp`).

### Components

| Component | Path (this repo) | Responsibility |
| --- | --- | --- |
| Extension | `ext/` | Toolbar button; on click, read active tab URL + that site's cookies; connect to the native host and stream status back to a badge/toast. |
| Native host | `host/` | Registered native-messaging host `com.e_tang.reach_dl`. Receives `{url, cookies[]}`, resolves the Reach proxy port from config, writes a temp `cookies.txt` (0600), runs `yt-dlp --proxy … --cookies … <url>` into Downloads, streams progress/done/error, deletes the jar in a `defer`. |
| Wrapper (existing) | `reach-dl` | Unchanged CLI path; shares the port-resolution logic conceptually. |

### Data flow

```
[toolbar click]
   extension: read active tab URL + cookies for that domain
        │  chrome.runtime.connectNative("com.e_tang.reach_dl")
        │  send { url, cookies: [...] }
        ▼
[native host]
   resolve proxy port (REACH_PROXY_PORT → Reach config http_port → 8082)
   verify proxy is listening; if not → { error: "reach-off" }
   verify yt-dlp on PATH;   if not → { error: "yt-dlp-missing" }
   write temp cookies.txt (Netscape format, mode 0600)
   run: yt-dlp --proxy http://127.0.0.1:<port> --cookies <jar> <url>  (cwd ~/Downloads)
        │  stream { progress } messages up the pipe
        ▼
   { done, path }  or  { error, detail: <stderr tail> }
   defer: shred/remove cookies.txt
        ▼
[extension] badge/toast: "downloading…" → "✓ saved" / "✗ <reason>"
```

## 5. Transport: native messaging (not a local HTTP endpoint)

Native messaging is chosen over a local HTTP endpoint on purpose:

- **No listening port.** A local HTTP server on `localhost:PORT` can be probed
  by any web page (CSRF-style). Native messaging has no port — the browser
  brokers a stdio pipe to the host process.
- **Per-extension binding.** The host manifest whitelists the specific extension
  ID; only that extension can talk to it.
- **Inherently local-only** — which *is* the security story we're selling.

Cost: a small **host manifest** must be installed per browser (a JSON file in
the browser's NativeMessagingHosts directory, pointing at the host binary and
whitelisting the extension ID). This is part of the one-time install (§7).

### Lifecycle: no broker, browser-launched, short-lived host

There is **no message broker and no long-running daemon** — `tyo-mq` is not used
on this path (see §2). Nothing needs to be "started" ahead of time:

1. The user clicks the toolbar button.
2. The **browser** launches the native host process (`connectNative`) using the
   manifest to locate the binary, and wires up a stdio pipe.
3. The host resolves the port, runs `yt-dlp`, streams status back, and **exits**
   when the download completes.

So there is no server to health-check, no broker to keep alive, and no port to
bind. The only liveness check in the flow is the host confirming the **Reach
proxy** is listening (`{ error: "reach-off" }` otherwise) — that is Reach, not a
message bus. A broker would be pure overhead for a same-machine, on-click action:
extra software to install, start, keep running, and secure, merely to pass a
message between two processes the OS can already pipe together. `tyo-mq` would
only earn its place on the deferred off-machine "send to my server" path.

## 6. Cookie handling

- **Always send cookies** (every click), not only on retry. Simplest and most
  foolproof: one click clears YouTube's "confirm you're not a bot" on the first
  attempt. Safe here precisely because it's same-machine — cookies only ever
  touch the local stdio pipe.
- The extension requests cookies **scoped to the active tab's domain** (via the
  `cookies` permission + host permissions), not all cookies for all sites.
- The host writes them to a temp Netscape `cookies.txt`, `chmod 0600`, and
  **removes it in a `defer`** so the jar never lingers.
- Cookies are never written to logs, never sent anywhere but the local
  `yt-dlp` invocation.

## 7. Installation & yt-dlp acquisition

- **yt-dlp is user-installed** and must be on `PATH`. The project never bundles
  or downloads it. Rationale: keeps the distributed artifact a neutral
  convenience layer rather than a distributor of the downloader (see §9).
- **Not-installed UX:** when the host can't find `yt-dlp`, it returns
  `{ error: "yt-dlp-missing" }`; the extension shows a one-line notice plus a
  **"How to install"** link pointing at this repo's `README` (which already
  carries the yt-dlp install instructions). Docs live in one place.
- **One-time setup** (documented in README): install `yt-dlp`; install the
  native host binary + its per-browser manifest (a single `curl`-style line, in
  the spirit of the existing `reach-dl` install one-liner); load the unpacked /
  sideloaded extension.

## 8. Error handling

| Condition | Host response | Extension UX |
| --- | --- | --- |
| Reach off / proxy port not listening | `{ error: "reach-off" }` | Badge: "Turn Reach on" |
| `yt-dlp` not on PATH | `{ error: "yt-dlp-missing" }` | Notice + "How to install" link → README |
| Download fails (bot-check, geo, network) | `{ error: "download-failed", detail: <stderr tail> }` | Toast with the reason (tail of yt-dlp stderr) |
| Success | `{ done, path }` | Toast: "✓ saved to Downloads" |

Cookie jar is `chmod 0600` and removed in a `defer` on **every** path, including
errors.

## 9. Positioning / liability posture (design constraint, not legal advice)

These are deliberate design choices that keep the feature defensible; they are
constraints on the build, not legal advice (a real IP lawyer should review
before any wide launch):

- **Framing is neutral:** "save the video you're watching," legitimate uses
  first (your own uploads, Creative Commons, public domain, fair use) — never
  "download YouTube / rip any video." Marketing that induces infringement erodes
  the substantial-non-infringing-use protection, independent of the tech.
- **Distance from the TYO brand:** the whole stack lives under `e-tang/reach-dl`,
  not the TYO Reach product, its Cloud Run gateway, or its app-store / Apple
  Developer accounts.
- **User brings the tool:** `yt-dlp` is user-installed; the project never
  distributes or fetches it.
- **License note:** `yt-dlp` itself is public-domain (The Unlicense), so there is
  no software-license obstacle — the posture above is purely about facilitation
  liability, not licensing.

## 10. Testing

- **Host unit tests:** port resolution (env → config → default); proxy-listening
  check; `yt-dlp`-missing detection; cookie jar written 0600 and removed on both
  success and error paths; message framing (native-messaging length-prefix)
  encode/decode.
- **Extension:** manual smoke test on Brave + Chrome — click on a YouTube watch
  page with Reach on → file lands in Downloads; with Reach off → "turn Reach on";
  with yt-dlp absent → install link.
- **Cookie scoping:** verify only the active tab's domain cookies are collected.
- **Cross-platform:** host manifest install verified on Linux and macOS.

## 11. Open items for the implementation plan

- Host language: Go (matches the tray toolchain and static single-binary
  distribution) vs Node (matches the extension ecosystem). Lean Go for a
  dependency-free binary.
- Exact native-messaging manifest install paths per browser/OS.
- Whether the existing `reach-dl` bash script and the host should share a single
  documented port-resolution contract (they should describe the same precedence).
