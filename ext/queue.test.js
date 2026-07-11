import test from "node:test";
import assert from "node:assert/strict";
import {
  STATUS, makeItem, nextRunnable, updateItem, removeItem,
  clearFinished, reconcile, summarize, badgeFor,
} from "./queue.js";

test("makeItem creates a queued item with defaults", () => {
  const it = makeItem("https://v/1", "My video", 1720755600000);
  assert.equal(it.url, "https://v/1");
  assert.equal(it.title, "My video");
  assert.equal(it.status, STATUS.QUEUED);
  assert.equal(it.percent, 0);
  assert.equal(it.resume, false);
  assert.match(it.id, /^q_1720755600000_/);
});

test("makeItem ids are unique", () => {
  const a = makeItem("https://v/1", "", 1);
  const b = makeItem("https://v/1", "", 1);
  assert.notEqual(a.id, b.id);
});

test("nextRunnable returns first queued item, skipping others", () => {
  const q = [
    { id: "a", status: STATUS.DONE },
    { id: "b", status: STATUS.PAUSED },
    { id: "c", status: STATUS.QUEUED },
    { id: "d", status: STATUS.QUEUED },
  ];
  assert.equal(nextRunnable(q).id, "c");
  assert.equal(nextRunnable([{ id: "x", status: STATUS.PAUSED }]), null);
});

test("updateItem patches only the matching item, immutably", () => {
  const q = [{ id: "a", percent: 0 }, { id: "b", percent: 0 }];
  const q2 = updateItem(q, "b", { percent: 50 });
  assert.equal(q2[1].percent, 50);
  assert.equal(q[1].percent, 0);
  assert.equal(q2[0], q[0]);
});

test("removeItem drops the matching item", () => {
  const q = [{ id: "a" }, { id: "b" }];
  assert.deepEqual(removeItem(q, "a").map((i) => i.id), ["b"]);
});

test("clearFinished drops done/error/canceled, keeps the rest", () => {
  const q = [
    { id: "a", status: STATUS.DONE },
    { id: "b", status: STATUS.ERROR },
    { id: "c", status: STATUS.CANCELED },
    { id: "d", status: STATUS.QUEUED },
    { id: "e", status: STATUS.PAUSED },
    { id: "f", status: STATUS.RUNNING },
  ];
  assert.deepEqual(clearFinished(q).map((i) => i.id), ["d", "e", "f"]);
});

test("reconcile turns running (dead worker) into paused+resume", () => {
  const q = reconcile([
    { id: "a", status: STATUS.RUNNING, resume: false },
    { id: "b", status: STATUS.QUEUED, resume: false },
  ]);
  assert.equal(q[0].status, STATUS.PAUSED);
  assert.equal(q[0].resume, true);
  assert.equal(q[1].status, STATUS.QUEUED);
});

test("summarize counts by status", () => {
  const s = summarize([
    { status: STATUS.QUEUED }, { status: STATUS.QUEUED }, { status: STATUS.RUNNING },
  ]);
  assert.equal(s.queued, 2);
  assert.equal(s.running, 1);
  assert.equal(s.done, 0);
});

test("badgeFor: running percent > queued count > empty", () => {
  assert.equal(badgeFor([{ status: STATUS.RUNNING, percent: 42.3 }]).text, "42%");
  assert.equal(badgeFor([{ status: STATUS.QUEUED }, { status: STATUS.QUEUED }]).text, "2");
  assert.equal(badgeFor([{ status: STATUS.DONE }]).text, "");
});
