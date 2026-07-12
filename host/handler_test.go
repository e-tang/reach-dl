package main

import (
	"errors"
	"strings"
	"testing"
)

var errStub = errors.New("stub failure")

// newFakeHandler returns a handler with all deps stubbed to succeed, plus a
// pointer to the slice that collects emitted messages.
func newFakeHandler() (*Handler, *[]OutMsg) {
	var sent []OutMsg
	h := &Handler{
		ResolvePort:    func() int { return 8082 },
		ProxyListening: func(int) bool { return true },
		LookYtDlp:      func() (string, error) { return "/usr/bin/yt-dlp", nil },
		TempJar:        func() (string, error) { return "/tmp/reach-cookies-test.txt", nil },
		WriteJar:       func(string, []Cookie) error { return nil },
		RemoveJar:      func(string) error { return nil },
		RunDownload: func(_ string, _ []string, _ string, _ <-chan struct{}, _ func(string)) (string, string, error) {
			return "/home/u/Downloads/v.mp4", "[download] 100%\n", nil
		},
		ResolveDir: func(string) (string, error) { return "/home/u/Downloads", nil },
		Log:        func(string) {},
		LogPath:    func() string { return "/tmp/reach-dl.log" },
		Send:       func(m OutMsg) { sent = append(sent, m) },
	}
	return h, &sent
}

func lastMsg(sent []OutMsg) OutMsg {
	if len(sent) == 0 {
		return OutMsg{}
	}
	return sent[len(sent)-1]
}

func TestHandleSuccessEmitsDone(t *testing.T) {
	h, sent := newFakeHandler()
	h.Handle(Request{URL: "https://v/1"}, nil)
	if lastMsg(*sent).Type != MsgDone {
		t.Fatalf("got %q want done; msgs=%+v", lastMsg(*sent).Type, *sent)
	}
	if lastMsg(*sent).Path != "/home/u/Downloads/v.mp4" {
		t.Fatalf("done path wrong: %+v", lastMsg(*sent))
	}
}

func TestHandleEmptyURLIsBadRequest(t *testing.T) {
	h, sent := newFakeHandler()
	h.Handle(Request{URL: ""}, nil)
	if lastMsg(*sent).Code != CodeBadRequest {
		t.Fatalf("want bad-request error, got %+v", *sent)
	}
}

func TestHandleProxyOff(t *testing.T) {
	h, sent := newFakeHandler()
	h.ProxyListening = func(int) bool { return false }
	h.Handle(Request{URL: "https://v/1"}, nil)
	if (*sent)[0].Code != CodeReachOff {
		t.Fatalf("want reach-off, got %+v", *sent)
	}
}

func TestHandleYtDlpMissing(t *testing.T) {
	h, sent := newFakeHandler()
	h.LookYtDlp = func() (string, error) { return "", errStub }
	h.Handle(Request{URL: "https://v/1"}, nil)
	if (*sent)[0].Code != CodeYtDlpMissing {
		t.Fatalf("want yt-dlp-missing, got %+v", *sent)
	}
}

func TestHandleTempJarErrorIsInternal(t *testing.T) {
	h, sent := newFakeHandler()
	h.TempJar = func() (string, error) { return "", errStub }
	h.Handle(Request{URL: "https://v/1"}, nil)
	if (*sent)[0].Code != CodeInternal {
		t.Fatalf("want internal, got %+v", *sent)
	}
}

func TestHandleWriteJarErrorIsInternal(t *testing.T) {
	h, sent := newFakeHandler()
	h.WriteJar = func(string, []Cookie) error { return errStub }
	h.Handle(Request{URL: "https://v/1"}, nil)
	if (*sent)[0].Code != CodeInternal {
		t.Fatalf("want internal, got %+v", *sent)
	}
}

func TestHandleDownloadFailureUsesErrorLineAndLogPath(t *testing.T) {
	h, sent := newFakeHandler()
	h.RunDownload = func(_ string, _ []string, _ string, _ <-chan struct{}, _ func(string)) (string, string, error) {
		return "", "[info] x\nERROR: unable to download: HTTP Error 403: Forbidden\ntail", errStub
	}
	h.Handle(Request{URL: "https://v/1"}, nil)
	got := lastMsg(*sent)
	if got.Code != CodeDownloadFail {
		t.Fatalf("want download-failed, got %+v", got)
	}
	if got.Detail != "ERROR: unable to download: HTTP Error 403: Forbidden" {
		t.Fatalf("detail not the ERROR line: %q", got.Detail)
	}
	if got.LogPath != "/tmp/reach-dl.log" {
		t.Fatalf("logPath not set: %q", got.LogPath)
	}
}

func TestHandleLogsEveryRun(t *testing.T) {
	h, _ := newFakeHandler()
	logged := ""
	h.Log = func(entry string) { logged = entry }
	h.Handle(Request{URL: "https://v/1"}, nil)
	if logged == "" {
		t.Fatal("expected a log entry to be written")
	}
	if !strings.Contains(logged, "https://v/1") || !strings.Contains(logged, "exit: ok") {
		t.Fatalf("log entry missing url or status: %q", logged)
	}
}

func TestHandleRemovesJarAfterDownload(t *testing.T) {
	h, _ := newFakeHandler()
	removed := ""
	h.RemoveJar = func(p string) error { removed = p; return nil }
	h.Handle(Request{URL: "https://v/1"}, nil)
	if removed != "/tmp/reach-cookies-test.txt" {
		t.Fatalf("jar not removed, got %q", removed)
	}
}

// A run interrupted by pause/cancel (stop closed) must be logged but send
// nothing: the port is already closed, and an "error" would be wrong anyway.
func TestHandleInterruptedRunLogsButSendsNothing(t *testing.T) {
	h, sent := newFakeHandler()
	logged := ""
	h.Log = func(e string) { logged = e }
	h.RunDownload = func(_ string, _ []string, _ string, _ <-chan struct{}, onLine func(string)) (string, string, error) {
		onLine("[download] 12.0% of 20MiB at 1MiB/s")
		return "", "[download] 12.0% of 20MiB\n", errors.New("signal: interrupt")
	}
	stop := make(chan struct{})
	close(stop)
	h.Handle(Request{URL: "https://v/1"}, stop)
	if len(*sent) != 0 {
		t.Fatalf("expected no messages on interrupted run, got %+v", *sent)
	}
	if !strings.Contains(logged, "interrupted") {
		t.Fatalf("log entry should mark the run interrupted: %q", logged)
	}
}

func TestHandleBadDirEmitsBadDirAndSkipsDownload(t *testing.T) {
	h, sent := newFakeHandler()
	h.ResolveDir = func(string) (string, error) { return "", errStub }
	ran := false
	h.RunDownload = func(_ string, _ []string, _ string, _ <-chan struct{}, _ func(string)) (string, string, error) {
		ran = true
		return "", "", nil
	}
	h.Handle(Request{URL: "https://v/1", Dir: "/nope"}, nil)
	if (*sent)[0].Code != CodeBadDir {
		t.Fatalf("want bad-dir, got %+v", *sent)
	}
	if ran {
		t.Fatal("download must not run when the destination is invalid")
	}
}

func TestHandleResolvedDirReachesRunDownload(t *testing.T) {
	h, _ := newFakeHandler()
	gotReq, gotDir := "", ""
	h.ResolveDir = func(reqDir string) (string, error) { gotReq = reqDir; return "/mnt/vids", nil }
	h.RunDownload = func(_ string, _ []string, dir string, _ <-chan struct{}, _ func(string)) (string, string, error) {
		gotDir = dir
		return "/mnt/vids/v.mp4", "", nil
	}
	h.Handle(Request{URL: "https://v/1", Dir: "~/vids"}, nil)
	if gotReq != "~/vids" || gotDir != "/mnt/vids" {
		t.Fatalf("ResolveDir got %q, RunDownload got %q", gotReq, gotDir)
	}
}

func TestHandleDoneJoinsRelativeDest(t *testing.T) {
	h, sent := newFakeHandler()
	h.RunDownload = func(_ string, _ []string, _ string, _ <-chan struct{}, _ func(string)) (string, string, error) {
		return "Title.mp4", "[download] 100%\n", nil
	}
	h.Handle(Request{URL: "https://v/1"}, nil)
	if got := lastMsg(*sent).Path; got != "/home/u/Downloads/Title.mp4" {
		t.Fatalf("done path = %q; want joined absolute path", got)
	}
}

func TestHandleDoneKeepsAbsoluteDest(t *testing.T) {
	h, sent := newFakeHandler()
	h.Handle(Request{URL: "https://v/1"}, nil)
	if got := lastMsg(*sent).Path; got != "/home/u/Downloads/v.mp4" {
		t.Fatalf("done path = %q; absolute dest must pass through", got)
	}
}

func TestHandleDirectSkipsProxyAndOmitsProxyFlag(t *testing.T) {
	h, sent := newFakeHandler()
	resolved, checked := false, false
	h.ResolvePort = func() int { resolved = true; return 8082 }
	h.ProxyListening = func(int) bool { checked = true; return false } // would fail the run if consulted
	var gotArgs []string
	h.RunDownload = func(_ string, args []string, _ string, _ <-chan struct{}, _ func(string)) (string, string, error) {
		gotArgs = args
		return "/home/u/Downloads/v.mp4", "", nil
	}
	h.Handle(Request{URL: "https://v/1", Direct: true}, nil)
	if resolved || checked {
		t.Fatalf("direct mode must not consult the proxy (resolved=%v checked=%v)", resolved, checked)
	}
	for _, a := range gotArgs {
		if a == "--proxy" {
			t.Fatalf("direct args contain --proxy: %v", gotArgs)
		}
	}
	if lastMsg(*sent).Type != MsgDone {
		t.Fatalf("want done, got %+v", *sent)
	}
}
