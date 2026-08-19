import test from "node:test";
import assert from "node:assert/strict";
import {
  STATUS, makeItem, nextRunnable, updateItem, removeItem,
  clearFinished, reconcile, summarize, badgeFor, hostnameOf, clampMaxConcurrent,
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

test("hostnameOf extracts the hostname", () => {
  assert.equal(hostnameOf("https://example.com/watch?v=1"), "example.com");
  assert.equal(hostnameOf("https://sub.example.com/x"), "sub.example.com");
});

test("hostnameOf falls back to the raw value on a malformed URL", () => {
  assert.equal(hostnameOf("not-a-url"), "not-a-url");
});

test("nextRunnable skips a queued item whose hostname is already running", () => {
  const q = [
    { id: "a", status: STATUS.QUEUED, url: "https://site-a.com/1" },
    { id: "b", status: STATUS.QUEUED, url: "https://site-b.com/1" },
  ];
  const running = new Set(["site-a.com"]);
  assert.equal(nextRunnable(q, running).id, "b");
});

test("nextRunnable with an empty running set behaves like the default", () => {
  const q = [
    { id: "a", status: STATUS.QUEUED, url: "https://site-a.com/1" },
  ];
  assert.equal(nextRunnable(q, new Set()).id, "a");
  assert.equal(nextRunnable(q).id, "a");
});

test("nextRunnable returns null when every queued item's hostname is running", () => {
  const q = [{ id: "a", status: STATUS.QUEUED, url: "https://site-a.com/1" }];
  assert.equal(nextRunnable(q, new Set(["site-a.com"])), null);
});

test("clampMaxConcurrent bounds to 1-20 and rounds", () => {
  assert.equal(clampMaxConcurrent(6), 6);
  assert.equal(clampMaxConcurrent(0), 1);
  assert.equal(clampMaxConcurrent(-5), 1);
  assert.equal(clampMaxConcurrent(50), 20);
  assert.equal(clampMaxConcurrent(3.7), 4);
  assert.equal(clampMaxConcurrent(NaN), 6);
  assert.equal(clampMaxConcurrent(undefined), 6);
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

test("badgeFor shows the running count (not a percent) when more than one is running", () => {
  const q = [
    { status: STATUS.RUNNING, percent: 10 },
    { status: STATUS.RUNNING, percent: 90 },
    { status: STATUS.QUEUED },
  ];
  assert.equal(badgeFor(q).text, "2");
});

test("badgeFor still shows percent when exactly one is running", () => {
  assert.equal(badgeFor([{ status: STATUS.RUNNING, percent: 55 }]).text, "55%");
});
