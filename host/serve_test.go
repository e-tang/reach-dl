package main

import (
	"bytes"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func frame(t *testing.T, json string) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := WriteMessage(&buf, []byte(json)); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestServeHandlesSequentialRequests(t *testing.T) {
	var in bytes.Buffer
	in.Write(frame(t, `{"url":"https://v/1"}`))
	in.Write(frame(t, `{"url":"https://v/2"}`))
	var urls []string
	serve(&in, func(req Request, _ <-chan struct{}) { urls = append(urls, req.URL) }, func(OutMsg) {})
	if len(urls) != 2 || urls[0] != "https://v/1" || urls[1] != "https://v/2" {
		t.Fatalf("got %v", urls)
	}
}

func TestServeBadJSONSendsBadRequest(t *testing.T) {
	var in bytes.Buffer
	in.Write(frame(t, `{not json`))
	var sent []OutMsg
	serve(&in, func(Request, <-chan struct{}) {}, func(m OutMsg) { sent = append(sent, m) })
	if len(sent) != 1 || sent[0].Code != CodeBadRequest {
		t.Fatalf("want one bad-request, got %+v", sent)
	}
}

// EOF while a request is running (the browser disconnected the port —
// pause/cancel or shutdown) must close the request's stop channel, then wait
// for the handler to finish cleanup before returning.
func TestServeEOFMidRunClosesStopAndWaits(t *testing.T) {
	pr, pw := io.Pipe()
	stopped := make(chan struct{})
	cleanupDone := false
	served := make(chan struct{})
	go func() {
		serve(pr, func(_ Request, stop <-chan struct{}) {
			<-stop
			close(stopped)
			cleanupDone = true // serve must not return before this
		}, func(OutMsg) {})
		close(served)
	}()
	if _, err := pw.Write(frame(t, `{"url":"https://v/1"}`)); err != nil {
		t.Fatal(err)
	}
	pw.Close() // EOF mid-run
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("stop channel not closed on EOF")
	}
	select {
	case <-served:
	case <-time.After(2 * time.Second):
		t.Fatal("serve did not return after handler finished")
	}
	if !cleanupDone {
		t.Fatal("serve returned before handler cleanup completed")
	}
}

func TestServeRejectsSecondRequestWhileBusy(t *testing.T) {
	pr, pw := io.Pipe()
	release := make(chan struct{})
	var sent []OutMsg
	sentCh := make(chan OutMsg, 4)
	served := make(chan struct{})
	var calls atomic.Int32
	go func() {
		serve(pr, func(_ Request, _ <-chan struct{}) { calls.Add(1); <-release }, func(m OutMsg) { sentCh <- m })
		close(served)
	}()
	pw.Write(frame(t, `{"url":"https://v/1"}`))
	pw.Write(frame(t, `{"url":"https://v/2"}`)) // arrives while first still runs
	select {
	case m := <-sentCh:
		sent = append(sent, m)
	case <-time.After(2 * time.Second):
		t.Fatal("no busy rejection sent")
	}
	if sent[0].Code != CodeBadRequest {
		t.Fatalf("want bad-request busy rejection, got %+v", sent[0])
	}
	close(release)
	pw.Close()
	select {
	case <-served:
	case <-time.After(2 * time.Second):
		t.Fatal("serve did not return")
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("handle called %d times; the busy-rejected frame must not also be processed", got)
	}
}

// A frame that arrives while a fast handler is still running must become the
// next request (pending hand-off), not a busy rejection: handle finishes
// within busyGrace, so the watcher's stopWatching case wins.
func TestServeHandsPendingFrameToNextRequest(t *testing.T) {
	pr, pw := io.Pipe()
	entered := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	var urls []string
	var sent []OutMsg
	served := make(chan struct{})
	go func() {
		serve(pr, func(req Request, _ <-chan struct{}) {
			mu.Lock()
			urls = append(urls, req.URL)
			n := len(urls)
			mu.Unlock()
			if n == 1 {
				close(entered)
				<-release
			}
		}, func(m OutMsg) {
			mu.Lock()
			sent = append(sent, m)
			mu.Unlock()
		})
		close(served)
	}()
	pw.Write(frame(t, `{"url":"https://v/1"}`))
	<-entered
	pw.Write(frame(t, `{"url":"https://v/2"}`)) // lands in the watcher mid-run
	time.Sleep(5 * time.Millisecond)            // give the watcher time to receive it
	close(release)                              // handle finishes well inside busyGrace
	pw.Close()
	select {
	case <-served:
	case <-time.After(2 * time.Second):
		t.Fatal("serve did not return")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(urls) != 2 || urls[0] != "https://v/1" || urls[1] != "https://v/2" {
		t.Fatalf("urls = %v; want both requests served in order", urls)
	}
	if len(sent) != 0 {
		t.Fatalf("nothing should be sent, got %+v", sent)
	}
}
