// User-facing error rendering, shared by the service worker (notifications)
// and the side panel (error rows). Codes come from host/types.go.

export const INSTALL_URL = "https://github.com/e-tang/reach-dl#install";

export function errorText(code, detail, logPath) {
  switch (code) {
    case "reach-off":
      return "Turn TYO Reach ON, then click again.";
    case "yt-dlp-missing":
      return "yt-dlp isn't installed. Setup: " + INSTALL_URL;
    case "bad-request":
      return "Nothing to download on this page.";
    case "bad-dir":
      return "Download folder problem: " + (detail || "invalid folder") +
        "\n· fix the Save-to folder in the panel (leave empty for ~/Downloads)";
    default: {
      let msg = "Download failed: " + (detail || "unknown error");
      if (looksHttpError(detail)) {
        msg += "\n· your yt-dlp may be out of date — run: yt-dlp -U";
      }
      if (logPath) {
        msg += "\n· full log: " + logPath;
      }
      return msg;
    }
  }
}

function looksHttpError(detail) {
  return !!detail && /HTTP Error|Forbidden|\b4\d\d\b|\b5\d\d\b/.test(detail);
}
