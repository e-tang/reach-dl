# reach-dl

A tiny [`yt-dlp`](https://github.com/yt-dlp/yt-dlp) wrapper that routes downloads
through the [TYO Reach](https://reach.tyo.com.au) proxy — so you can grab
region-locked videos through your Reach gateway without typing the proxy flags
every time.

Reach runs a local HTTP proxy on `127.0.0.1:8082` while it's switched on.
`reach-dl` finds that port, hands it to `yt-dlp` as `--proxy`, and passes
everything else straight through.

## Install

```sh
curl -fsSL https://raw.githubusercontent.com/e-tang/reach-dl/main/reach-dl \
  -o /usr/local/bin/reach-dl && chmod +x /usr/local/bin/reach-dl
```

Requires `bash` and [`yt-dlp`](https://github.com/yt-dlp/yt-dlp) on your `PATH`.
Linux and macOS. (Windows: just use `yt-dlp --proxy http://127.0.0.1:8082 …`.)

## Usage

Switch TYO Reach **on**, then:

```sh
reach-dl "https://www.youtube.com/watch?v=..."

# any yt-dlp flags work — they're passed through:
reach-dl -f "bv*+ba" -o "%(title)s.%(ext)s" "https://..."
```

## Options (environment variables)

| Variable | Effect |
| --- | --- |
| `REACH_PROXY_PORT` | Override the proxy port. Default: read from the Reach config, else `8082`. |
| `REACH_DL_COOKIES_BROWSER` | Adds `--cookies-from-browser <name>` (e.g. `brave`, `chrome`, `firefox`). |

```sh
REACH_DL_COOKIES_BROWSER=brave reach-dl "https://www.youtube.com/watch?v=..."
```

## Good to know

- **YouTube bot-check.** Traffic exits Reach's datacenter IP, so YouTube may show
  *"Sign in to confirm you're not a bot."* Passing your logged-in cookies with
  `REACH_DL_COOKIES_BROWSER` usually clears it. Keep yt-dlp current: `yt-dlp -U`.
- **Data quota.** Downloads through Reach count against your plan's data
  allowance, and videos are big. Only proxy the ones that are actually
  geo-blocked — download everything else **directly** with plain `yt-dlp`.
- **Speed.** The gateway is tuned for browsing, not bulk transfer. If a large
  download struggles, add `--concurrent-fragments 1`.

## Browser download manager (optional)

A sideloaded Chromium extension adds a side-panel download manager. Click the
toolbar button to open the panel, then click **"Download this page"** — or
skip the panel and right-click a page, a link, or a video and choose **"Save
with reach-dl"** to queue it immediately — to download the video, locally,
through your Reach proxy, using your own login. Nothing leaves your machine:
the page URL and your site cookies go straight to a local helper that runs
`yt-dlp` on your own computer. There is no server or message broker — the
browser launches the helper directly over a local pipe, one connection per
download attempt.

**Legitimate uses only** — your own uploads, Creative Commons, public-domain, or
fair-use clips. Respect each site's terms and copyright.

### Setup

1. **Install `yt-dlp`** on your `PATH`: <https://github.com/yt-dlp/yt-dlp#installation>
   (Keep it current — `yt-dlp -U` — sites change often.)
2. **Load the extension:** open `chrome://extensions` (Brave/Chrome), enable
   *Developer mode*, click *Load unpacked*, and choose the `ext/` folder. Copy
   the **extension ID** shown on the card — it's the fixed ID
   `gaeiigfgfbdmhgcpphodngdgdnmkbnjg` (`ext/manifest.json` pins a `key`, so
   loading unpacked always gets this same ID, no matter which directory/path
   you load it from — no more re-running the installer every time you reload
   from a different checkout or worktree).
3. **Install the native host:** with Go installed, run
   `./install/install-host.sh gaeiigfgfbdmhgcpphodngdgdnmkbnjg`. Restart the
   browser. Because the ID is fixed, you only need to do this **once per
   machine** — after that, reloading the unpacked extension (even from a
   different path) keeps working without touching the native host manifest.

**Upgrading from an older reach-dl?** Reload the unpacked extension from
`chrome://extensions` (*Developer mode* → the reload icon on the reach-dl
card). Re-run `./install/install-host.sh gaeiigfgfbdmhgcpphodngdgdnmkbnjg`
only if the **host binary itself** needs rebuilding (e.g. after pulling `host/`
changes) — the ID no longer changes, so this is now about rebuilding the Go
binary, not re-registering a new extension ID.

### Use

Turn TYO Reach **on**, open a video page, and click the toolbar button — it
just opens the side panel. Click **"Download this page"** in the panel header
to queue whatever tab is currently active (switch tabs and click it again to
queue a different page without closing the panel). You can also right-click
a page, a link, or a video and choose **"Save with reach-dl"** to queue it
immediately without opening the panel first.

By default, downloads from **different sites run in parallel** — at most one
active download per site at a time, but as many distinct sites as are queued
run concurrently, uncapped. Two footer toggles control this:

- **"Download in parallel across sites"** — default **ON**. Turn it **OFF**
  to go back to strictly one download at a time, regardless of site.
- **"Full parallel (ignore site)"** — default **OFF**, only available while
  the toggle above is on. Turns off the one-per-site rule entirely and runs
  up to a max-concurrent number you set (default 6, 1–20) at once, even
  multiple downloads from the same site.

Each row in the panel shows a title, status, and progress bar, with controls
that change with status: **Pause**/**Cancel** while running,
**Resume**/**Remove** once paused, **Retry**/**Remove** on error, **Remove**
otherwise. The toolbar badge shows a running count when more than one
download is active, or that download's percent when only one is. A "Clear
finished" button in the footer sweeps done/error/canceled rows; the footer
also shows the run-log path.

- **"Download through TYO Reach" toggle.** In the footer, default **ON** —
  downloads run through your Reach proxy. Turn it **OFF** for videos that
  aren't geo-blocked: direct downloads don't consume Reach's data allowance
  and are usually faster, but they fetch over your own connection/IP and
  don't geo-unblock anything. With the toggle **ON**, Reach must be switched
  on — otherwise the row shows "Turn TYO Reach ON".

- **Where files land.** The footer has a **"Save to"** field — type a folder
  path and press Enter (or click away) to save it; leave it empty for the
  default, `~/Downloads`. `~/` is expanded. The folder **must already
  exist** — reach-dl never creates folders. If the field is empty, the host
  falls back to the `REACH_DL_DIR` environment variable (useful if you launch
  the browser from a shell with it set — it has to be visible to the
  browser/native host's environment, not just your terminal), then to
  `~/Downloads`. An invalid folder (missing, not a directory, not writable)
  fails the download loudly with a "Download folder problem" row naming
  what's wrong, rather than silently saving somewhere else. Changing the
  folder between pausing and resuming starts the download over in the new
  folder (the old `.part` stays where it was).

- **Pause** disconnects the download; the host stops `yt-dlp` but leaves the
  partial `.part` file in the download folder. **Resume** picks that `.part`
  file up where it left off (`yt-dlp --continue`).
- **Cancel** also keeps the `.part` file — reach-dl never deletes files on
  disk, so a canceled (or paused) download is always resumable by re-adding
  the same URL.
- **Downloads keep going with the panel closed** — the panel is just a view;
  the service worker drives the queue.
- **The queue itself lives only for the current browser session** (it's kept
  in memory/session storage, never written to disk, and never contains your
  cookies). Closing the browser drops the queue, but any `.part` file already
  on disk stays put — re-add the same URL after restarting and the download
  resumes from the `.part` file instead of starting over.

### Notes

- **Same machine only, by design.** Your cookies (login tokens) never travel over
  a network — they go browser → local pipe → `yt-dlp`. There's no server or
  broker involved, and cookies are never written to the queue or to disk —
  they're read fresh from the browser at the moment each download starts.
- **Cookie access.** To authenticate a download the extension reads cookies for
  the site you're on, so it requests broad host access (`<all_urls>`). Those
  cookies are sent only to the local helper and `yt-dlp` on your own machine —
  never over the network, never to any TYO service.
- **Progress caveat.** The download runs in the local helper, independent of
  the browser. If the service worker restarts mid-download (Chrome can do this
  during a long idle/silent phase), the panel may briefly show that item as
  "Paused — resumable" even though the file already finished or is still being
  written by the helper; reopening the panel or re-checking the download
  folder clears it up.
- **Data quota.** Downloads through Reach count against your plan and videos
  are big — use the **"Download through TYO Reach"** toggle above to switch
  proxying off for anything that isn't geo-blocked.
- **"yt-dlp isn't installed"** on a queue row (or in a notification) means step 1 above is missing.
- **When a download fails.** The error row and the notification show `yt-dlp`'s
  actual error and a link to the full log at `~/.local/share/reach-dl/reach-dl.log`
  (macOS: `~/Library/Logs/reach-dl/reach-dl.log`). Most `403`/HTTP failures are just a
  stale `yt-dlp` — run `yt-dlp -U` first, then hit **Retry**. For Cloudflare-fronted
  sites the extension sends your browser's User-Agent alongside your cookies, so
  `cf_clearance` stays valid automatically.

## Releasing (maintainers)

`version.json` at the repo root is the single source of truth for the
extension version; `ext/manifest.json` is kept in sync by the bump script —
never edit the version by hand.

```sh
./update-version.sh patch   # or minor / major — updates version.json + ext/manifest.json
./build.sh                  # packages dist/reach-dl-ext-<version>.zip (tests excluded)
```

Bumping is always a separate, deliberate step — `build.sh` refuses to package
if `version.json` and the manifest disagree.

## License

[MIT](LICENSE) © Eric Tang ([@e-tang](https://github.com/e-tang)).

Built for TYO Reach as a community tool — not an official TYO Lab release.
