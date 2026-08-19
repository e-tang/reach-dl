// Side panel: renders the queue from chrome.storage.session and sends
// {cmd,id} commands to the service worker. No state of its own.

import { STATUS, summarize, clampMaxConcurrent } from "./queue.js";
import { errorText } from "./errors.js";

const list = document.getElementById("list");
const summary = document.getElementById("summary");
const logpath = document.getElementById("logpath");
const dirInput = document.getElementById("dir");
const reachInput = document.getElementById("reach");
const parallelInput = document.getElementById("parallelToggle");
const fullParallelInput = document.getElementById("fullParallelToggle");
const fullParallelRow = document.getElementById("fullparallel");
const maxConcurrentInput = document.getElementById("maxConcurrent");

async function send(cmd, id) {
  try {
    const res = await chrome.runtime.sendMessage({ cmd, id });
    if (res && res.ok === false) showCommandError(res.error);
  } catch (e) {
    showCommandError(e.message);
  }
}

// A failed command leaves the summary line red until the next queue render.
function showCommandError(detail) {
  summary.textContent = "Command failed: " + (detail || "unknown error");
  summary.classList.add("error");
}

document.getElementById("clear").addEventListener("click", () => send("clearFinished"));

// Downloads whatever tab is currently active/focused at click-time — not a
// snapshot from when the panel opened, so the user can switch tabs while the
// panel stays open and download each one in turn.
document.getElementById("download").addEventListener("click", async () => {
  try {
    const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
    const res = await chrome.runtime.sendMessage({ cmd: "enqueue", url: tab && tab.url, title: tab && tab.title });
    if (res && res.ok === false) showCommandError(res.error);
  } catch (e) {
    showCommandError(e.message);
  }
});

// Save on change (fires on blur after an edit); Enter commits via blur. The
// host validates per download — an invalid folder shows as a bad-dir row.
dirInput.addEventListener("change", () => {
  const value = dirInput.value.trim();
  dirInput.value = value;
  chrome.storage.local.set({ downloadDir: value })
    .catch((e) => showCommandError(e.message));
});
dirInput.addEventListener("keydown", (e) => {
  if (e.key === "Enter") dirInput.blur();
});

reachInput.addEventListener("change", () => {
  chrome.storage.local.set({ useReach: reachInput.checked })
    .catch((e) => showCommandError(e.message));
});

function updateFullParallelEnabled() {
  const enabled = parallelInput.checked;
  fullParallelInput.disabled = !enabled;
  maxConcurrentInput.disabled = !enabled || !fullParallelInput.checked;
  fullParallelRow.classList.toggle("disabled", !enabled);
}

parallelInput.addEventListener("change", () => {
  updateFullParallelEnabled();
  chrome.storage.local.set({ parallel: parallelInput.checked })
    .catch((e) => showCommandError(e.message));
});

fullParallelInput.addEventListener("change", () => {
  updateFullParallelEnabled();
  chrome.storage.local.set({ fullParallel: fullParallelInput.checked })
    .catch((e) => showCommandError(e.message));
});

maxConcurrentInput.addEventListener("change", () => {
  const value = clampMaxConcurrent(Number(maxConcurrentInput.value));
  maxConcurrentInput.value = value;
  chrome.storage.local.set({ maxConcurrent: value })
    .catch((e) => showCommandError(e.message));
});

chrome.storage.onChanged.addListener((changes, area) => {
  if (area !== "session") return;
  if (changes.queue) render(changes.queue.newValue || []);
  if (changes.logPath) logpath.textContent = "Log: " + changes.logPath.newValue;
});

async function load() {
  const { queue = [], logPath = "" } = await chrome.storage.session.get(["queue", "logPath"]);
  render(queue);
  if (logPath) logpath.textContent = "Log: " + logPath;
  const {
    downloadDir = "", useReach = true,
    parallel = true, fullParallel = false, maxConcurrent = 6,
  } = await chrome.storage.local.get(
    ["downloadDir", "useReach", "parallel", "fullParallel", "maxConcurrent"]
  );
  dirInput.value = downloadDir;
  reachInput.checked = useReach !== false;
  parallelInput.checked = parallel !== false;
  fullParallelInput.checked = fullParallel === true;
  maxConcurrentInput.value = clampMaxConcurrent(maxConcurrent);
  updateFullParallelEnabled();
}

function render(queue) {
  summary.classList.remove("error");
  const s = summarize(queue);
  const parts = [];
  if (s.running) parts.push(s.running + " downloading");
  if (s.queued) parts.push(s.queued + " queued");
  if (s.paused) parts.push(s.paused + " paused");
  summary.textContent = queue.length
    ? parts.join(" · ") || "idle"
    : "Queue is empty — click Download above, or right-click a page/link/video.";
  list.replaceChildren(...queue.map(row));
}

function row(item) {
  const li = document.createElement("li");
  li.className = "item " + item.status;

  const title = document.createElement("div");
  title.className = "title";
  title.textContent = item.title || hostOf(item.url);
  title.title = item.url;
  li.appendChild(title);

  const status = document.createElement("div");
  status.className = "status";
  status.textContent = statusText(item);
  li.appendChild(status);

  if (item.status === STATUS.RUNNING) {
    const bar = document.createElement("div");
    bar.className = "bar";
    const fill = document.createElement("div");
    fill.className = "fill";
    fill.style.width = Math.max(0, Math.min(100, item.percent)) + "%";
    bar.appendChild(fill);
    li.appendChild(bar);
  }

  li.appendChild(controls(item));
  return li;
}

function statusText(item) {
  switch (item.status) {
    case STATUS.QUEUED: return "Queued";
    case STATUS.RUNNING: return Math.round(item.percent) + "%";
    case STATUS.PAUSED: return "Paused — resumable";
    case STATUS.DONE: return "Saved: " + (item.path || "");
    case STATUS.CANCELED: return "Canceled";
    case STATUS.ERROR: {
      const e = item.error || {};
      return errorText(e.code, e.detail, e.logPath);
    }
    default: return item.status;
  }
}

function controls(item) {
  const div = document.createElement("div");
  div.className = "controls";
  const btn = (label, cmd) => {
    const b = document.createElement("button");
    b.textContent = label;
    b.addEventListener("click", () => send(cmd, item.id));
    div.appendChild(b);
  };
  switch (item.status) {
    case STATUS.RUNNING: btn("Pause", "pause"); btn("Cancel", "cancel"); break;
    case STATUS.PAUSED: btn("Resume", "resume"); btn("Remove", "remove"); break;
    case STATUS.ERROR: btn("Retry", "retry"); btn("Remove", "remove"); break;
    case STATUS.QUEUED: btn("Remove", "remove"); break;
    default: btn("Remove", "remove");
  }
  return div;
}

function hostOf(url) {
  try { return new URL(url).hostname; } catch (e) { return url; }
}

load().catch(console.error);
