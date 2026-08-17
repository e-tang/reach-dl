package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestAppendLogWritesAndAppends(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "reach-dl.log")
	AppendLog(path, "first\n")
	AppendLog(path, "second\n")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(data) != "first\nsecond\n" {
		t.Fatalf("got %q", data)
	}
}

func TestAppendLogTruncatesWhenOverCap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reach-dl.log")
	// Pre-fill past the cap.
	if err := os.WriteFile(path, []byte(strings.Repeat("x", logSizeCap+10)), 0600); err != nil {
		t.Fatal(err)
	}
	AppendLog(path, "fresh\n")
	data, _ := os.ReadFile(path)
	if string(data) != "fresh\n" {
		t.Fatalf("expected truncation to just the new entry, got %d bytes", len(data))
	}
}

func TestAppendLogBestEffortDoesNotPanicOnBadPath(t *testing.T) {
	// A regular file used as a parent dir makes MkdirAll fail; must be ignored.
	base := t.TempDir()
	blocker := filepath.Join(base, "afile")
	if err := os.WriteFile(blocker, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	AppendLog(filepath.Join(blocker, "reach-dl.log"), "nope\n") // must not panic or error out
}

func TestLogPathNonEmpty(t *testing.T) {
	if LogPath() == "" {
		t.Fatal("LogPath returned empty")
	}
}

func TestAppendLogConcurrentWritesDoNotCorrupt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reach-dl.log")
	const n = 20
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			AppendLog(path, fmt.Sprintf("line-%d\n", i))
		}(i)
	}
	wg.Wait()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) != n {
		t.Fatalf("expected %d complete, non-interleaved lines, got %d: %q", n, len(lines), data)
	}
	seen := map[string]bool{}
	for _, line := range lines {
		if seen[line] {
			t.Fatalf("duplicate/corrupted line %q in %q", line, data)
		}
		seen[line] = true
	}
}
