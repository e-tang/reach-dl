package main

import (
	"reflect"
	"testing"
)

func TestBuildArgsNoUserAgent(t *testing.T) {
	got := BuildArgs(8082, "/tmp/j.txt", "https://v/watch?v=1", "")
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
	got := BuildArgs(8082, "/tmp/j.txt", "https://v/1", "Mozilla/5.0 (X11)")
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
