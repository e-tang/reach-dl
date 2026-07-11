// Pure queue state machine — no chrome.* APIs, unit-tested with node --test.
// The service worker owns the queue (chrome.storage.session); the panel and
// badge render it. Statuses: queued -> running -> done|error, running ->
// paused (resume:true) -> queued, running -> canceled.

export const STATUS = {
  QUEUED: "queued",
  RUNNING: "running",
  PAUSED: "paused",
  DONE: "done",
  ERROR: "error",
  CANCELED: "canceled",
};

export function makeItem(url, title, now) {
  return {
    id: "q_" + now + "_" + Math.random().toString(36).slice(2, 8),
    url,
    title: title || "",
    addedAt: now,
    status: STATUS.QUEUED,
    percent: 0,
    path: null,
    error: null,
    resume: false,
  };
}

export function nextRunnable(queue) {
  return queue.find((it) => it.status === STATUS.QUEUED) || null;
}

export function updateItem(queue, id, patch) {
  return queue.map((it) => (it.id === id ? { ...it, ...patch } : it));
}

export function removeItem(queue, id) {
  return queue.filter((it) => it.id !== id);
}

const FINISHED = new Set([STATUS.DONE, STATUS.ERROR, STATUS.CANCELED]);

export function clearFinished(queue) {
  return queue.filter((it) => !FINISHED.has(it.status));
}

// An item left "running" means the service worker died mid-download: the
// native port died with it, the host killed yt-dlp, and the .part file on
// disk is resumable.
export function reconcile(queue) {
  return queue.map((it) =>
    it.status === STATUS.RUNNING ? { ...it, status: STATUS.PAUSED, resume: true } : it
  );
}

export function summarize(queue) {
  const s = { queued: 0, running: 0, paused: 0, done: 0, error: 0, canceled: 0 };
  for (const it of queue) s[it.status] = (s[it.status] || 0) + 1;
  return s;
}

export function badgeFor(queue) {
  const running = queue.find((it) => it.status === STATUS.RUNNING);
  if (running) return { text: Math.round(running.percent) + "%", color: "#888888" };
  const s = summarize(queue);
  if (s.queued > 0) return { text: String(s.queued), color: "#888888" };
  return { text: "", color: "#888888" };
}
