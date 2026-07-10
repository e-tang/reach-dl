package main

import (
	"os"
	"path/filepath"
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
