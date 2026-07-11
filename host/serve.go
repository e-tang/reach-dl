package main

import (
	"encoding/json"
	"io"
	"time"
)

// busyGrace is how long the watcher waits, after a frame arrives while a
// request is running, before deciding the request is genuinely still busy.
// It only matters for back-to-back requests on one connection: a
// fast/instant handle finishing right as the next frame arrives must not be
// misreported as "busy" (which would both reject a valid request *and* still
// process it once handle returns). Real handle calls that are actually still
// running take far longer than this to finish, so the delay never shows up
// there.
const busyGrace = 30 * time.Millisecond

// serve reads framed requests from in and runs them one at a time through
// handle. While a request runs, a watcher goroutine keeps reading: EOF (the
// browser disconnected the port — pause/cancel or shutdown) closes the
// running request's stop channel and, once handle returns, serve exits; any
// other message read while a request is genuinely still running is
// rejected, since the extension opens one connection per download.
//
// handle is called synchronously in serve's own goroutine (not spawned) so a
// fast/instant handle reliably beats a freshly-spawned watcher to the punch:
// spawning goroutines costs real scheduling latency, and putting that cost
// on the watcher's side — rather than on handle's, as a naive
// "go handle(); select{done,frames}" would — is what makes back-to-back
// requests on one connection resolve correctly instead of racing.
func serve(in io.Reader, handle func(Request, <-chan struct{}), send func(OutMsg)) {
	type frame struct {
		data []byte
		err  error
	}
	frames := make(chan frame)
	go func() {
		for {
			b, err := ReadMessage(in)
			frames <- frame{b, err}
			if err != nil {
				return
			}
		}
	}()

	// pending holds a frame the watcher read ahead but that turned out to be
	// the start of the next request, not a busy conflict (handle returned
	// before the busyGrace window elapsed).
	var pending *frame

	nextFrame := func() frame {
		if pending != nil {
			f := *pending
			pending = nil
			return f
		}
		return <-frames
	}

	for {
		f := nextFrame()
		if f.err != nil {
			return
		}
		var req Request
		if err := json.Unmarshal(f.data, &req); err != nil {
			send(OutMsg{Type: MsgError, Code: CodeBadRequest, Detail: err.Error()})
			continue
		}

		stop := make(chan struct{})
		stopWatching := make(chan struct{})
		watchDone := make(chan struct{})
		eof := false

		go func() {
			defer close(watchDone)
			for {
				select {
				case <-stopWatching:
					return
				case next := <-frames:
					if next.err != nil {
						eof = true
						close(stop)
						return
					}
					select {
					case <-stopWatching:
						// handle finished right as this frame arrived: it's
						// the next request, not a busy conflict.
						pending = &next
						return
					case <-time.After(busyGrace):
						send(OutMsg{Type: MsgError, Code: CodeBadRequest,
							Detail: "busy: one download per connection"})
					}
				}
			}
		}()

		handle(req, stop)

		close(stopWatching)
		<-watchDone // wait for the watcher to finish before touching pending/eof

		if eof {
			return
		}
	}
}
