package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolvePortPrefersEnv(t *testing.T) {
	env := func(k string) string {
		if k == "REACH_PROXY_PORT" {
			return "9099"
		}
		return ""
	}
	if got := ResolvePort(env, "/does/not/exist"); got != 9099 {
		t.Fatalf("got %d want 9099", got)
	}
}

func TestResolvePortReadsConfigHTTPPort(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfg, []byte(`{"http_port": 8123, "other": 1}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got := ResolvePort(func(string) string { return "" }, cfg); got != 8123 {
		t.Fatalf("got %d want 8123", got)
	}
}

func TestResolvePortFallsBackToDefault(t *testing.T) {
	if got := ResolvePort(func(string) string { return "" }, "/does/not/exist"); got != 8082 {
		t.Fatalf("got %d want 8082", got)
	}
}

func TestResolvePortIgnoresBogusEnv(t *testing.T) {
	env := func(k string) string {
		if k == "REACH_PROXY_PORT" {
			return "not-a-number"
		}
		return ""
	}
	if got := ResolvePort(env, "/does/not/exist"); got != 8082 {
		t.Fatalf("got %d want 8082", got)
	}
}

func noEnv(string) string { return "" }

func TestResolveDownloadDirDefault(t *testing.T) {
	got, err := ResolveDownloadDir("", noEnv, "/home/u")
	if err != nil || got != filepath.Join("/home/u", "Downloads") {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestResolveDownloadDirRequestWinsOverEnv(t *testing.T) {
	req, env := t.TempDir(), t.TempDir()
	got, err := ResolveDownloadDir(req, func(k string) string {
		if k == "REACH_DL_DIR" {
			return env
		}
		return ""
	}, "/home/u")
	if err != nil || got != req {
		t.Fatalf("got %q, %v; want request dir %q", got, err, req)
	}
}

func TestResolveDownloadDirEnvFallback(t *testing.T) {
	env := t.TempDir()
	got, err := ResolveDownloadDir("", func(k string) string {
		if k == "REACH_DL_DIR" {
			return env
		}
		return ""
	}, "/home/u")
	if err != nil || got != env {
		t.Fatalf("got %q, %v; want env dir %q", got, err, env)
	}
}

func TestResolveDownloadDirTildeExpansion(t *testing.T) {
	home := t.TempDir()
	want := filepath.Join(home, "vids")
	if err := os.Mkdir(want, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := ResolveDownloadDir("~/vids", noEnv, home)
	if err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
}

func TestResolveDownloadDirRejectsRelative(t *testing.T) {
	_, err := ResolveDownloadDir("vids", noEnv, "/home/u")
	if err == nil || !strings.Contains(err.Error(), "absolute") ||
		!strings.Contains(err.Error(), "Save-to setting") {
		t.Fatalf("want absolute-path error naming the source, got %v", err)
	}
}

func TestResolveDownloadDirMissing(t *testing.T) {
	_, err := ResolveDownloadDir(filepath.Join(t.TempDir(), "nope"), noEnv, "/home/u")
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("want does-not-exist error, got %v", err)
	}
}

func TestResolveDownloadDirNotADir(t *testing.T) {
	f := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := ResolveDownloadDir(f, noEnv, "/home/u")
	if err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("want not-a-directory error, got %v", err)
	}
}

func TestResolveDownloadDirUnwritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	_, err := ResolveDownloadDir(dir, noEnv, "/home/u")
	if err == nil || !strings.Contains(err.Error(), "not writable") {
		t.Fatalf("want not-writable error, got %v", err)
	}
}

func TestResolveDownloadDirEnvErrorNamesSource(t *testing.T) {
	_, err := ResolveDownloadDir("", func(k string) string {
		if k == "REACH_DL_DIR" {
			return filepath.Join(t.TempDir(), "nope")
		}
		return ""
	}, "/home/u")
	if err == nil || !strings.Contains(err.Error(), "REACH_DL_DIR") {
		t.Fatalf("want error naming REACH_DL_DIR, got %v", err)
	}
}

// A bad request dir must error even when a valid REACH_DL_DIR sits behind it:
// source selection happens before validation, never fallback past a typo.
func TestResolveDownloadDirBadRequestDirDoesNotFallBackToEnv(t *testing.T) {
	env := t.TempDir()
	_, err := ResolveDownloadDir(filepath.Join(t.TempDir(), "nope"), func(k string) string {
		if k == "REACH_DL_DIR" {
			return env
		}
		return ""
	}, "/home/u")
	if err == nil || !strings.Contains(err.Error(), "Save-to setting") {
		t.Fatalf("want Save-to error despite valid env dir, got %v", err)
	}
}
