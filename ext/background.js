const HOST = "com.e_tang.reach_dl";
const INSTALL_URL = "https://github.com/e-tang/reach-dl#install";

let busy = false;

chrome.action.onClicked.addListener(async (tab) => {
  if (busy) {
    notify("reach-dl", "A download is already in progress.");
    return;
  }
  if (!tab || !tab.url || !/^https?:/i.test(tab.url)) {
    notify("reach-dl", "No downloadable page in this tab.");
    return;
  }

  let cookies = [];
  try {
    const all = await chrome.cookies.getAll({ url: tab.url });
    cookies = all.map((c) => ({
      domain: c.domain, name: c.name, value: c.value, path: c.path,
      secure: c.secure, hostOnly: c.hostOnly, httpOnly: c.httpOnly,
      expirationDate: c.expirationDate, session: c.session,
    }));
  } catch (e) {
    notify("reach-dl", "Couldn't read cookies: " + e.message);
    return;
  }

  busy = true;
  setBadge("…", "#888888");

  let port;
  try {
    port = chrome.runtime.connectNative(HOST);
  } catch (e) {
    busy = false;
    setBadge("✗", "#cc2222");
    notify("reach-dl", "Native host not installed. Setup: " + INSTALL_URL);
    return;
  }

  let terminated = false;
  port.onMessage.addListener((msg) => {
    if (msg.type === "progress") {
      const pct = Number.isFinite(msg.percent) ? Math.round(msg.percent) : 0;
      setBadge(pct + "%", "#888888");
    } else if (msg.type === "done") {
      terminated = true;
      busy = false;
      setBadge("✓", "#22aa22");
      notify("Saved to Downloads", msg.path || "");
      clearBadgeLater();
    } else if (msg.type === "error") {
      terminated = true;
      busy = false;
      setBadge("✗", "#cc2222");
      notify("reach-dl", errorText(msg.code, msg.detail, msg.logPath));
      clearBadgeLater();
    }
  });

  port.onDisconnect.addListener(() => {
    busy = false;
    if (terminated) return;
    setBadge("✗", "#cc2222");
    const err = chrome.runtime.lastError && chrome.runtime.lastError.message;
    notify("reach-dl", "Host disconnected. " + (err || "Is it installed? " + INSTALL_URL));
    clearBadgeLater();
  });

  port.postMessage({ url: tab.url, cookies, userAgent: navigator.userAgent });
});

function errorText(code, detail, logPath) {
  switch (code) {
    case "reach-off":
      return "Turn TYO Reach ON, then click again.";
    case "yt-dlp-missing":
      return "yt-dlp isn't installed. Setup: " + INSTALL_URL;
    case "bad-request":
      return "Nothing to download on this page.";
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

function setBadge(text, color) {
  chrome.action.setBadgeText({ text });
  chrome.action.setBadgeBackgroundColor({ color });
}

function clearBadgeLater() {
  setTimeout(() => chrome.action.setBadgeText({ text: "" }), 8000);
}

function notify(title, message) {
  chrome.notifications.create({
    type: "basic",
    iconUrl: "icons/icon128.png",
    title,
    message: message || "",
  });
}
