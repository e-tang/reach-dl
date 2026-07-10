package main

import (
	"errors"
	"testing"
)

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
		RunDownload: func(_ string, _ []string, _ string, _ func(string)) (string, error) {
			return "/home/u/Downloads/v.mp4", nil
		},
		DownloadsDir: func() string { return "/home/u/Downloads" },
		Send:         func(m OutMsg) { sent = append(sent, m) },
	}
	return h, &sent
}

func lastType(sent []OutMsg) string {
	if len(sent) == 0 {
		return ""
	}
	return sent[len(sent)-1].Type
}

func TestHandleSuccessEmitsDone(t *testing.T) {
	h, sent := newFakeHandler()
	h.Handle(Request{URL: "https://v/1"})
	if lastType(*sent) != "done" {
		t.Fatalf("got %q want done; msgs=%+v", lastType(*sent), *sent)
	}
	if (*sent)[len(*sent)-1].Path != "/home/u/Downloads/v.mp4" {
		t.Fatalf("done path wrong: %+v", (*sent)[len(*sent)-1])
	}
}

func TestHandleEmptyURLIsBadRequest(t *testing.T) {
	h, sent := newFakeHandler()
	h.Handle(Request{URL: ""})
	if lastType(*sent) != "error" || (*sent)[0].Code != "bad-request" {
		t.Fatalf("want bad-request error, got %+v", *sent)
	}
}

func TestHandleProxyOff(t *testing.T) {
	h, sent := newFakeHandler()
	h.ProxyListening = func(int) bool { return false }
	h.Handle(Request{URL: "https://v/1"})
	if (*sent)[0].Code != "reach-off" {
		t.Fatalf("want reach-off, got %+v", *sent)
	}
}

func TestHandleYtDlpMissing(t *testing.T) {
	h, sent := newFakeHandler()
	h.LookYtDlp = func() (string, error) { return "", errStub }
	h.Handle(Request{URL: "https://v/1"})
	if (*sent)[0].Code != "yt-dlp-missing" {
		t.Fatalf("want yt-dlp-missing, got %+v", *sent)
	}
}

func TestHandleDownloadFailure(t *testing.T) {
	h, sent := newFakeHandler()
	h.RunDownload = func(_ string, _ []string, _ string, _ func(string)) (string, error) {
		return "", errStub
	}
	h.Handle(Request{URL: "https://v/1"})
	if (*sent)[0].Code != "download-failed" {
		t.Fatalf("want download-failed, got %+v", *sent)
	}
}

func TestHandleRemovesJarAfterDownload(t *testing.T) {
	h, sent := newFakeHandler()
	removed := ""
	h.RemoveJar = func(p string) error { removed = p; return nil }
	h.Handle(Request{URL: "https://v/1"})
	if removed != "/tmp/reach-cookies-test.txt" {
		t.Fatalf("jar not removed; sent=%+v", *sent)
	}
}

func TestHandleTempJarErrorIsInternal(t *testing.T) {
	h, sent := newFakeHandler()
	h.TempJar = func() (string, error) { return "", errStub }
	h.Handle(Request{URL: "https://v/1"})
	if (*sent)[0].Code != CodeInternal {
		t.Fatalf("want %s, got %+v", CodeInternal, *sent)
	}
}

func TestHandleWriteJarErrorIsInternal(t *testing.T) {
	h, sent := newFakeHandler()
	h.WriteJar = func(string, []Cookie) error { return errStub }
	h.Handle(Request{URL: "https://v/1"})
	if (*sent)[0].Code != CodeInternal {
		t.Fatalf("want %s, got %+v", CodeInternal, *sent)
	}
}

var errStub = errors.New("stub failure")
