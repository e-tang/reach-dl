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

## One-click browser download (optional)

A sideloaded Chromium extension adds a toolbar button that saves the video on
the current page — locally, through your Reach proxy, using your own login.
Nothing leaves your machine: the page URL and your site cookies go straight to a
local helper that runs `yt-dlp` on your own computer. There is no server or
message broker — the browser launches the helper directly over a local pipe.

**Legitimate uses only** — your own uploads, Creative Commons, public-domain, or
fair-use clips. Respect each site's terms and copyright.

### Setup

1. **Install `yt-dlp`** on your `PATH`: <https://github.com/yt-dlp/yt-dlp#installation>
   (Keep it current — `yt-dlp -U` — sites change often.)
2. **Load the extension:** open `chrome://extensions` (Brave/Chrome), enable
   *Developer mode*, click *Load unpacked*, and choose the `ext/` folder. Copy
   the **extension ID** shown on the card.
3. **Install the native host:** with Go installed, run
   `./install/install-host.sh <EXTENSION_ID>`. Restart the browser.

### Use

Turn TYO Reach **on**, open a video page, and click the toolbar button. The badge
shows progress; the file lands in your `Downloads` folder.

### Notes

- **Same machine only, by design.** Your cookies (login tokens) never travel over
  a network — they go browser → local pipe → `yt-dlp`. There's no server or
  broker involved.
- **Cookie access.** To authenticate a download the extension reads cookies for
  the site you're on, so it requests broad host access (`<all_urls>`). Those
  cookies are sent only to the local helper and `yt-dlp` on your own machine —
  never over the network, never to any TYO service.
- **Progress badge caveat.** The download runs in the local helper, independent
  of the browser. If a download has a long *silent* phase (e.g. a slow
  post-processing/merge step), the toolbar badge may stay on `…` even though the
  file still finishes correctly in your `Downloads` folder.
- **Data quota.** Downloads through Reach count against your plan and videos are
  big — only proxy the ones that are actually geo-blocked.
- **"yt-dlp isn't installed"** in a notification means step 1 above is missing.
- **When a download fails.** The notification shows `yt-dlp`'s actual error and a
  link to the full log at `~/.local/share/reach-dl/reach-dl.log` (macOS:
  `~/Library/Logs/reach-dl/reach-dl.log`). Most `403`/HTTP failures are just a
  stale `yt-dlp` — run `yt-dlp -U` first. For Cloudflare-fronted sites the
  extension sends your browser's User-Agent alongside your cookies, so
  `cf_clearance` stays valid automatically.

## License

[MIT](LICENSE) © Eric Tang ([@e-tang](https://github.com/e-tang)).

Built for TYO Reach as a community tool — not an official TYO Lab release.
