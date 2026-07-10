package main

import (
	"fmt"
	"os"
	"strings"
)

// NetscapeLine renders one cookie as a Netscape cookies.txt line (the format
// yt-dlp reads via --cookies). httpOnly cookies get the #HttpOnly_ prefix that
// yt-dlp recognises.
func NetscapeLine(c Cookie) string {
	domain := c.Domain
	includeSub := "FALSE"
	if !c.HostOnly {
		includeSub = "TRUE"
		if !strings.HasPrefix(domain, ".") {
			domain = "." + domain
		}
	}
	secure := "FALSE"
	if c.Secure {
		secure = "TRUE"
	}
	var expiry int64
	if !c.Session {
		expiry = int64(c.ExpirationDate)
	}
	line := fmt.Sprintf("%s\t%s\t%s\t%s\t%d\t%s\t%s",
		domain, includeSub, c.Path, secure, expiry, c.Name, c.Value)
	if c.HTTPOnly {
		line = "#HttpOnly_" + line
	}
	return line
}

// WriteJar writes cookies to a Netscape cookie file at 0600.
func WriteJar(path string, cookies []Cookie) error {
	var b strings.Builder
	b.WriteString("# Netscape HTTP Cookie File\n")
	for _, c := range cookies {
		b.WriteString(NetscapeLine(c))
		b.WriteString("\n")
	}
	return os.WriteFile(path, []byte(b.String()), 0600)
}
