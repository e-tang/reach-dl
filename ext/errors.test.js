import test from "node:test";
import assert from "node:assert/strict";
import { errorText } from "./errors.js";

test("reach-off tells the user to turn Reach on", () => {
  assert.match(errorText("reach-off", "", ""), /Turn TYO Reach ON/);
});

test("yt-dlp-missing points at install docs", () => {
  assert.match(errorText("yt-dlp-missing", "", ""), /yt-dlp isn't installed/);
});

test("bad-request says nothing to download", () => {
  assert.match(errorText("bad-request", "", ""), /Nothing to download/);
});

test("download-failed with HTTP error adds the yt-dlp -U hint and log path", () => {
  const msg = errorText("download-failed", "ERROR: HTTP Error 403: Forbidden", "/tmp/x.log");
  assert.match(msg, /403/);
  assert.match(msg, /yt-dlp -U/);
  assert.match(msg, /\/tmp\/x\.log/);
});

test("download-failed without HTTP marker omits the -U hint", () => {
  const msg = errorText("download-failed", "ERROR: no video found", "");
  assert.doesNotMatch(msg, /yt-dlp -U/);
});

test("bad-dir shows the host detail and points at the Save-to field", () => {
  const msg = errorText("bad-dir", 'Save-to setting: "/nope" does not exist', "");
  assert.match(msg, /\/nope/);
  assert.match(msg, /Download folder problem/);
  assert.match(msg, /Save-to folder in the panel/);
});
