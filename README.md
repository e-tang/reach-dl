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

## License

[MIT](LICENSE) © Eric Tang ([@e-tang](https://github.com/e-tang)).

Built for TYO Reach as a community tool — not an official TYO Lab release.
