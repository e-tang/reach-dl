package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var percentRe = regexp.MustCompile(`\[download\]\s+([0-9]+(?:\.[0-9]+)?)%`)
var destRe = regexp.MustCompile(`^\[download\] Destination: (.+)$`)
var mergeRe = regexp.MustCompile(`^\[Merger\] Merging formats into "(.+)"$`)

// RunSpec describes one yt-dlp invocation.
type RunSpec struct {
	Port      int    // Reach proxy port; ignored when Direct
	Direct    bool   // true -> no --proxy (the user turned the Reach toggle off)
	Jar       string // Netscape cookies.txt path
	URL       string
	UserAgent string
	Continue  bool
}

// BuildArgs builds the yt-dlp argument list for a cookie-authenticated
// download, proxied through Reach unless s.Direct. --newline makes progress
// emit one line per update (parseable). A non-empty UserAgent is passed as
// --user-agent so cookies bound to the browser's UA (e.g. Cloudflare
// cf_clearance) stay valid. Continue adds --continue to resume a .part file
// (yt-dlp's default, made explicit so user config can't override it).
func BuildArgs(s RunSpec) []string {
	var args []string
	if !s.Direct {
		args = append(args, "--proxy", fmt.Sprintf("http://127.0.0.1:%d", s.Port))
	}
	args = append(args, "--cookies", s.Jar, "--newline")
	if s.Continue {
		args = append(args, "--continue")
	}
	if s.UserAgent != "" {
		args = append(args, "--user-agent", s.UserAgent)
	}
	return append(args, s.URL)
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

// RunDownload executes yt-dlp in dir, calling onLine for each stdout line. It
// returns the best-guess output file path, the full combined stdout+stderr
// (for logging), and yt-dlp's exit error (nil on success).
//
// Closing stop kills the child's whole process group — yt-dlp plus any
// ffmpeg it spawned — with SIGINT (yt-dlp's interrupt handling keeps the
// .part file for resume), escalating to SIGKILL after a 3s grace. A nil stop
// channel disables cancellation.
func RunDownload(ytdlp string, args []string, dir string, stop <-chan struct{}, onLine func(string)) (string, string, error) {
	cmd := exec.Command(ytdlp, args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return "", "", err
	}
	finished := make(chan struct{})
	go func() {
		select {
		case <-stop:
			pgid := cmd.Process.Pid // == pgid because Setpgid
			_ = syscall.Kill(-pgid, syscall.SIGINT)
			select {
			case <-finished:
			case <-time.After(3 * time.Second):
				_ = syscall.Kill(-pgid, syscall.SIGKILL)
			}
		case <-finished:
		}
	}()
	var dest string
	var stdoutBuf strings.Builder
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		stdoutBuf.WriteString(line)
		stdoutBuf.WriteByte('\n')
		if m := destRe.FindStringSubmatch(line); m != nil {
			dest = m[1]
		}
		if m := mergeRe.FindStringSubmatch(line); m != nil {
			dest = m[1]
		}
		onLine(line)
	}
	waitErr := cmd.Wait()
	close(finished)
	output := stdoutBuf.String() + stderr.String()
	return dest, output, waitErr
}

// ErrorLine returns the most relevant single-line error from yt-dlp output:
// the last line beginning with "ERROR:" (yt-dlp's canonical error, e.g. a 403),
// else the last non-empty line, else a generic fallback. The full output is
// kept in the run log; this is only what we surface to the user.
func ErrorLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "ERROR:") {
			return strings.TrimSpace(lines[i])
		}
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			return strings.TrimSpace(lines[i])
		}
	}
	return "yt-dlp failed"
}
