package main

import (
	"os"
	"strings"
	"testing"
)

func TestNetscapeLineHostOnlyCookie(t *testing.T) {
	c := Cookie{Domain: "youtube.com", Name: "SID", Value: "abc", Path: "/",
		Secure: true, HostOnly: true, ExpirationDate: 1789000000}
	// domain, includeSubdomains(FALSE for hostOnly), path, secure, expiry, name, value
	want := "youtube.com\tFALSE\t/\tTRUE\t1789000000\tSID\tabc"
	if got := NetscapeLine(c); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestNetscapeLineDomainCookieGetsLeadingDotAndTrueFlag(t *testing.T) {
	c := Cookie{Domain: "youtube.com", Name: "PREF", Value: "x", Path: "/",
		Secure: false, HostOnly: false, ExpirationDate: 1789000000}
	want := ".youtube.com\tTRUE\t/\tFALSE\t1789000000\tPREF\tx"
	if got := NetscapeLine(c); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestNetscapeLineSessionCookieHasZeroExpiry(t *testing.T) {
	c := Cookie{Domain: "youtube.com", Name: "s", Value: "1", Path: "/", Session: true}
	if got := NetscapeLine(c); !strings.Contains(got, "\t0\ts\t1") {
		t.Fatalf("session cookie expiry not zero: %q", got)
	}
}

func TestNetscapeLineHTTPOnlyGetsPrefix(t *testing.T) {
	c := Cookie{Domain: "youtube.com", Name: "SID", Value: "a", Path: "/", HTTPOnly: true, HostOnly: true}
	if got := NetscapeLine(c); !strings.HasPrefix(got, "#HttpOnly_") {
		t.Fatalf("missing #HttpOnly_ prefix: %q", got)
	}
}

func TestWriteJarWritesHeaderAndMode0600(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/cookies.txt"
	err := WriteJar(path, []Cookie{{Domain: "x.com", Name: "a", Value: "b", Path: "/", HostOnly: true}})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), "# Netscape HTTP Cookie File\n") {
		t.Fatalf("missing header: %q", data)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode = %v want 0600", info.Mode().Perm())
	}
}
