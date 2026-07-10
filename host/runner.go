package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

var percentRe = regexp.MustCompile(`\[download\]\s+([0-9]+(?:\.[0-9]+)?)%`)
var destRe = regexp.MustCompile(`^\[download\] Destination: (.+)$`)
var mergeRe = regexp.MustCompile(`^\[Merger\] Merging formats into "(.+)"$`)

// BuildArgs builds the yt-dlp argument list for a proxied, cookie-authenticated
// download. --newline makes progress emit one line per update (parseable).
func BuildArgs(port int, jar, url string) []string {
	return []string{
		"--proxy", fmt.Sprintf("http://127.0.0.1:%d", port),
		"--cookies", jar,
		"--newline",
		url,
	}
}

// ParsePercent pulls the download percentage out of a yt-dlp progress line.
func ParsePercent(line string) (float64, bool) {
	m := percentRe.FindStringSubmatch(line)
	if m == nil {
		return 0, false
	}
	f, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	return f, true
}

// RunDownload executes yt-dlp in dir, calling onLine for each stdout line, and
// returns the best-guess output file path. On non-zero exit it returns an error
// whose message includes the tail of stderr.
func RunDownload(ytdlp string, args []string, dir string, onLine func(string)) (string, error) {
	cmd := exec.Command(ytdlp, args...)
	cmd.Dir = dir
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return "", err
	}
	var dest string
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if m := destRe.FindStringSubmatch(line); m != nil {
			dest = m[1]
		}
		if m := mergeRe.FindStringSubmatch(line); m != nil {
			dest = m[1]
		}
		onLine(line)
	}
	if err := cmd.Wait(); err != nil {
		return "", fmt.Errorf("%s: %w", tail(stderr.String()), err)
	}
	return dest, nil
}

// tail returns the last non-empty line of s (yt-dlp's error summary).
func tail(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			return lines[i]
		}
	}
	return "yt-dlp failed"
}
