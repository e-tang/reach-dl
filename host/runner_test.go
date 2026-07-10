package main

import (
	"reflect"
	"testing"
)

func TestBuildArgs(t *testing.T) {
	got := BuildArgs(8082, "/tmp/j.txt", "https://v/watch?v=1")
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

func TestTailReturnsLastNonEmptyLine(t *testing.T) {
	s := "ERROR: something\nERROR: final message\n\n"
	if got := tail(s); got != "ERROR: final message" {
		t.Fatalf("got %q want %q", got, "ERROR: final message")
	}
}

func TestTailEmptyReturnsFallback(t *testing.T) {
	if got := tail("   \n\n  \n"); got != "yt-dlp failed" {
		t.Fatalf("got %q want %q", got, "yt-dlp failed")
	}
}
