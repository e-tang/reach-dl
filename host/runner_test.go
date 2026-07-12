package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBuildArgsNoUserAgent(t *testing.T) {
	got := BuildArgs(RunSpec{Port: 8082, Jar: "/tmp/j.txt", URL: "https://v/watch?v=1"})
	want := []string{
		"--proxy", "http://127.0.0.1:8082",
		"--cookies", "/tmp/j.txt",
		"--newline",
		"https://v/watch?v=1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestBuildArgsWithUserAgent(t *testing.T) {
	got := BuildArgs(RunSpec{Port: 8082, Jar: "/tmp/j.txt", URL: "https://v/1", UserAgent: "Mozilla/5.0 (X11)"})
	want := []string{
		"--proxy", "http://127.0.0.1:8082",
		"--cookies", "/tmp/j.txt",
		"--newline",
		"--user-agent", "Mozilla/5.0 (X11)",
		"https://v/1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestBuildArgsWithContinue(t *testing.T) {
	got := BuildArgs(RunSpec{Port: 8082, Jar: "/tmp/j.txt", URL: "https://v/1", Continue: true})
	want := []string{
		"--proxy", "http://127.0.0.1:8082",
		"--cookies", "/tmp/j.txt",
		"--newline",
		"--continue",
		"https://v/1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestBuildArgsDirectOmitsProxy(t *testing.T) {
	got := BuildArgs(RunSpec{Direct: true, Jar: "/tmp/j.txt", URL: "https://v/1"})
	want := []string{
		"--cookies", "/tmp/j.txt",
		"--newline",
		"https://v/1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestBuildArgsDirectWithEverything(t *testing.T) {
	got := BuildArgs(RunSpec{Direct: true, Jar: "/tmp/j.txt", URL: "https://v/1",
		UserAgent: "UA", Continue: true})
	want := []string{
		"--cookies", "/tmp/j.txt",
		"--newline",
		"--continue",
		"--user-agent", "UA",
		"https://v/1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestParsePercentExtractsDownloadPercent(t *testing.T) {
	pct, ok := ParsePercent("[download]  42.3% of 20.10MiB at 1.00MiB/s ETA 00:12")
	if !ok || pct != 42.3 {
		t.Fatalf("got %v,%v want 42.3,true", pct, ok)
	}
}

func TestParsePercentNoPercentLine(t *testing.T) {
	if _, ok := ParsePercent("[info] Downloading webpage"); ok {
		t.Fatal("expected ok=false on non-progress line")
	}
}

func TestParsePercentHundred(t *testing.T) {
	pct, ok := ParsePercent("[download] 100% of 20.10MiB in 00:03")
	if !ok || pct != 100 {
		t.Fatalf("got %v,%v want 100,true", pct, ok)
	}
}

func TestErrorLinePrefersLastErrorPrefixedLine(t *testing.T) {
	s := "[info] start\nERROR: unable to download webpage: HTTP Error 403: Forbidden\n[download] closing file"
	if got := ErrorLine(s); got != "ERROR: unable to download webpage: HTTP Error 403: Forbidden" {
		t.Fatalf("got %q", got)
	}
}

func TestErrorLineReturnsLastOfMultipleErrors(t *testing.T) {
	s := "ERROR: first\nnoise\nERROR: second"
	if got := ErrorLine(s); got != "ERROR: second" {
		t.Fatalf("got %q", got)
	}
}

func TestErrorLineFallsBackToLastNonEmpty(t *testing.T) {
	s := "line one\nlast line\n\n"
	if got := ErrorLine(s); got != "last line" {
		t.Fatalf("got %q", got)
	}
}

func TestErrorLineEmptyFallback(t *testing.T) {
	if got := ErrorLine("   \n\n"); got != "yt-dlp failed" {
		t.Fatalf("got %q", got)
	}
}

func TestRunDownloadCapturesOutputAndExit(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "fake-ytdlp.sh")
	body := "#!/bin/sh\n" +
		"echo '[download] Destination: /tmp/out.mp4'\n" +
		"echo '[download] 100%'\n" +
		"echo 'ERROR: unable to download: HTTP Error 403: Forbidden' 1>&2\n" +
		"exit 1\n"
	if err := os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	dest, output, err := RunDownload(script, nil, dir, nil, func(string) {})
	if err == nil {
		t.Fatal("expected non-zero exit error")
	}
	if dest != "/tmp/out.mp4" {
		t.Fatalf("dest = %q", dest)
	}
	if !strings.Contains(output, "[download] 100%") ||
		!strings.Contains(output, "ERROR: unable to download") {
		t.Fatalf("output missing stdout or stderr: %q", output)
	}
	if got := ErrorLine(output); got != "ERROR: unable to download: HTTP Error 403: Forbidden" {
		t.Fatalf("ErrorLine wrong: %q", got)
	}
}

// A stopped RunDownload must kill the whole process group (the shell AND its
// sleeping child — yt-dlp similarly spawns ffmpeg) and return promptly. If
// only the shell died, the child would hold the stdout pipe open for 30s and
// this test would time out.
func TestRunDownloadKillsProcessGroupOnStop(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "sleeper.sh")
	body := "#!/bin/sh\necho started\nsleep 30\n"
	if err := os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	started := make(chan struct{})
	var once sync.Once
	done := make(chan struct{})
	var runErr error
	go func() {
		_, _, runErr = RunDownload(script, nil, dir, stop, func(string) {
			once.Do(func() { close(started) })
		})
		close(done)
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("child never produced output")
	}
	close(stop)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("RunDownload did not return after stop — process group not killed")
	}
	if runErr == nil {
		t.Fatal("expected non-nil error from killed process")
	}
}
