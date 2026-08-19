// Service worker: owns the download queue. Single source of truth is
// chrome.storage.session (survives worker restarts, dies with the browser —
// by design, see docs/STATE.md §7 decision 1). The side panel is a pure view;
// it sends {cmd,...} runtime messages handled here.
//
// One native connection per download attempt. Pause/cancel = disconnect the
// port; the host sees stdin EOF and SIGINTs the yt-dlp process group, keeping
// the .part file. Resume re-enqueues with continue:true. Cookies are read
// fresh at dispatch (never stored). Wire strings mirror host/types.go.

import {
  STATUS, makeItem, nextRunnable, updateItem, removeItem,
  clearFinished, reconcile, badgeFor, hostnameOf, clampMaxConcurrent,
} from "./queue.js";
import { errorText, INSTALL_URL } from "./errors.js";

const HOST = "com.e_tang.reach_dl";
const MENU_ID = "reach-dl-save";

// --- queue storage -----------------------------------------------------
// Mutations run through a promise chain so concurrent events (port messages,
// panel commands) can't interleave their read-modify-write on storage.

let chain = Promise.resolve();

function mutateQueue(fn) {
  const next = chain.then(async () => {
    const { queue = [] } = await chrome.storage.session.get("queue");
    const updated = fn(queue);
    if (updated) {
      await chrome.storage.session.set({ queue: updated });
      applyBadge(updated);
    }
  });
  chain = next.catch(() => {});
  return next;
}

function applyBadge(queue) {
  const b = badgeFor(queue);
  chrome.action.setBadgeText({ text: b.text });
  chrome.action.setBadgeBackgroundColor({ color: b.color });
}

// --- active downloads ----------------------------------------------------
// In-memory only: if the worker dies, every open port dies with it, the host
// kills each yt-dlp child, and boot() reconciles the stale "running" items to
// paused. Keyed by item id so any number of downloads can be active at once.

const activeDownloads = new Map(); // id -> { id, port, hostname } — port null until connectNative succeeds

// capacity: how many downloads may run at once. blockSameSite: whether a
// queued item must wait for a same-hostname item to finish before starting.
async function concurrencySettings() {
  const { parallel = true, fullParallel = false, maxConcurrent = 6 } =
    await chrome.storage.local.get(["parallel", "fullParallel", "maxConcurrent"]);
  const capacity = !parallel ? 1 : fullParallel ? clampMaxConcurrent(maxConcurrent) : Infinity;
  const blockSameSite = parallel && !fullParallel;
  return { capacity, blockSameSite };
}

async function pump() {
  const { capacity, blockSameSite } = await concurrencySettings();
  if (activeDownloads.size >= capacity) return;
  let item = null;
  // Claim the item inside the serialized mutation: mutateQueue runs its fns
  // one at a time, so checking capacity/site and claiming in the same sync fn
  // makes the claim atomic — concurrent pump() calls can't double-claim.
  try {
    await mutateQueue((queue) => {
      if (activeDownloads.size >= capacity) return null;
      const runningHostnames = blockSameSite
        ? new Set([...activeDownloads.values()].map((a) => a.hostname))
        : new Set();
      item = nextRunnable(queue, runningHostnames);
      if (!item) return null;
      activeDownloads.set(item.id, { id: item.id, port: null, hostname: hostnameOf(item.url) });
      return updateItem(queue, item.id, { status: STATUS.RUNNING, percent: 0 });
    });
  } catch (e) {
    // Claim write failed: release the claim so the pump isn't silently wedged.
    const claimed = item && activeDownloads.get(item.id);
    if (claimed && claimed.port === null) activeDownloads.delete(item.id);
    throw e;
  }
  if (!item || !activeDownloads.has(item.id)) return;

  // A claimed slot may leave room for another (different-site, or under the
  // full-parallel cap) — try to fill it right away rather than waiting for
  // this download to finish.
  pump().catch(console.error);

  const fail = (detail) => {
    activeDownloads.delete(item.id);
    notify("reach-dl", detail);
    return mutateQueue((q) => updateItem(q, item.id, {
      status: STATUS.ERROR,
      error: { code: "internal", detail, logPath: "" },
    })).then(pump);
  };

  let cookies = [];
  try {
    const all = await chrome.cookies.getAll({ url: item.url });
    cookies = all.map((c) => ({
      domain: c.domain, name: c.name, value: c.value, path: c.path,
      secure: c.secure, hostOnly: c.hostOnly, httpOnly: c.httpOnly,
      expirationDate: c.expirationDate, session: c.session,
    }));
  } catch (e) {
    return fail("Couldn't read cookies: " + e.message);
  }

  let downloadDir = "";
  let useReach = true; // absent = true: existing users stay proxied
  try {
    ({ downloadDir = "", useReach = true } =
      await chrome.storage.local.get(["downloadDir", "useReach"]));
  } catch (e) {
    return fail("Couldn't read settings: " + e.message);
  }
  const dir = (downloadDir || "").trim();

  // The user may have paused/canceled during the cookie read; the claim is
  // gone then, and starting the host would orphan the download.
  if (!activeDownloads.has(item.id)) return;

  let port;
  try {
    port = chrome.runtime.connectNative(HOST);
  } catch (e) {
    return fail("Native host not installed. Setup: " + INSTALL_URL);
  }
  activeDownloads.get(item.id).port = port;

  port.onMessage.addListener((msg) => onHostMessage(item.id, msg));
  port.onDisconnect.addListener(() => onHostDisconnect(item.id));

  port.postMessage({
    url: item.url,
    cookies,
    userAgent: navigator.userAgent,
    // Always resume an existing .part (yt-dlp's default, but a user's
    // --no-continue config would otherwise silently break the re-add-after-
    // browser-restart resume story the README promises).
    continue: true,
    ...(dir ? { dir } : {}),
    ...(useReach === false ? { direct: true } : {}),
  });
}

function onHostMessage(id, msg) {
  if (msg.type === "progress") {
    mutateQueue((q) => updateItem(q, id, {
      percent: Number.isFinite(msg.percent) ? msg.percent : 0,
    })).catch(console.error);
  } else if (msg.type === "done") {
    finish(id, { status: STATUS.DONE, percent: 100, path: msg.path || "" });
    notify("Saved", msg.path || "");
  } else if (msg.type === "error") {
    finish(id, {
      status: STATUS.ERROR,
      error: { code: msg.code || "", detail: msg.detail || "", logPath: msg.logPath || "" },
    });
    if (msg.logPath) chrome.storage.session.set({ logPath: msg.logPath }).catch(console.error);
    notify("reach-dl", errorText(msg.code, msg.detail, msg.logPath));
  }
}

// finish handles a terminal host message for the given item.
function finish(id, patch) {
  const a = activeDownloads.get(id);
  if (a) {
    activeDownloads.delete(id);
    if (a.port) { try { a.port.disconnect(); } catch (e) { /* already gone */ } }
  }
  mutateQueue((q) => updateItem(q, id, patch)).then(pump).catch(console.error);
}

// onHostDisconnect fires only when the HOST side goes away unexpectedly
// (self-initiated disconnects don't fire it, and finish() clears the item
// from activeDownloads before disconnecting, so normal completion returns
// early here).
function onHostDisconnect(id) {
  const err = chrome.runtime.lastError && chrome.runtime.lastError.message;
  if (!activeDownloads.has(id)) return;
  activeDownloads.delete(id);
  const needsInstallHint = !err || /not found|not installed/i.test(err);
  const detail = "Host disconnected. " + (err || "") +
    (needsInstallHint ? " Is it installed? " + INSTALL_URL : "");
  notify("reach-dl", detail);
  mutateQueue((q) => updateItem(q, id, {
    status: STATUS.ERROR,
    error: { code: "internal", detail, logPath: "" },
  })).then(pump).catch(console.error);
}

// --- commands (from the panel, the toolbar, the context menu) -----------

async function enqueue(url, title) {
  if (!url || !/^https?:/i.test(url)) {
    notify("reach-dl", "No downloadable page in this tab.");
    return;
  }
  await mutateQueue((q) => {
    const dup = q.find((it) => it.url === url &&
      (it.status === STATUS.QUEUED || it.status === STATUS.RUNNING));
    return dup ? null : q.concat(makeItem(url, title, Date.now()));
  });
  return pump();
}

// pause keeps the .part for resume; cancel just stops. Both work on an active
// item (disconnect -> host kills yt-dlp) or a queued one (pure state). The
// activeDownloads check runs inside the serialized mutation — the same chain
// pump() claims in — so a command can't slip between claim and connect.
function pauseOrCancel(id, intent) {
  const patch = intent === "pause"
    ? { status: STATUS.PAUSED, resume: true }
    : { status: STATUS.CANCELED };
  return mutateQueue((q) => {
    const a = activeDownloads.get(id);
    if (a) {
      activeDownloads.delete(id);
      if (a.port) { try { a.port.disconnect(); } catch (e) { /* already gone */ } }
    }
    return updateItem(q, id, patch);
  }).then(pump);
}

chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
  handleCommand(msg).then(
    () => sendResponse({ ok: true }),
    (e) => sendResponse({ ok: false, error: String((e && e.message) || e) })
  );
  return true;
});

async function handleCommand(msg) {
  switch (msg.cmd) {
    case "enqueue":
      return enqueue(msg.url, msg.title);
    case "pause":
      return pauseOrCancel(msg.id, "pause");
    case "cancel":
      return pauseOrCancel(msg.id, "cancel");
    case "resume":
    case "retry":
      // Guard against a stale panel flipping a running/queued item.
      await mutateQueue((q) => {
        const it = q.find((x) => x.id === msg.id);
        if (!it || (it.status !== STATUS.PAUSED && it.status !== STATUS.ERROR)) return null;
        return updateItem(q, msg.id, { status: STATUS.QUEUED, resume: true, error: null });
      });
      return pump();
    case "remove":
      return mutateQueue((q) => {
        if (activeDownloads.has(msg.id)) return null; // panel never offers this
        return removeItem(q, msg.id);
      });
    case "clearFinished":
      return mutateQueue((q) => clearFinished(q));
  }
}

// --- entry points --------------------------------------------------------

chrome.action.onClicked.addListener((tab) => {
  // sidePanel.open must be called inside the user gesture — no await first.
  // Just opens the panel; the panel's own Download button enqueues.
  if (tab && tab.windowId !== undefined) {
    chrome.sidePanel.open({ windowId: tab.windowId }).catch(() => {});
  }
});

chrome.runtime.onInstalled.addListener(() => {
  chrome.contextMenus.create({
    id: MENU_ID,
    title: "Save with reach-dl",
    contexts: ["page", "link", "video"],
  });
});

chrome.contextMenus.onClicked.addListener((info, tab) => {
  if (info.menuItemId !== MENU_ID) return;
  if (tab && tab.windowId !== undefined) {
    chrome.sidePanel.open({ windowId: tab.windowId }).catch(() => {});
  }
  enqueue(info.linkUrl || info.srcUrl || info.pageUrl, tab && tab.title).catch(console.error);
});

function notify(title, message) {
  chrome.notifications.create({
    type: "basic",
    iconUrl: "icons/icon128.png",
    title,
    message: message || "",
  });
}

// Boot: reconcile items orphaned by a worker restart, then resume pumping.
// Note: reconcile() always returns a new array, so this mutation always
// writes storage and re-applies the badge after an SW restart — don't
// "optimize" it to skip no-op writes without preserving that.
async function boot() {
  await mutateQueue((q) => reconcile(q));
  return pump();
}
boot().catch(console.error);
