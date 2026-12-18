package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"connectrpc.com/connect"
)

const (
	// maxUploadsAtOnce is how many upload requests are held in memory at a
	// time; others wait, with their body unread.
	maxUploadsAtOnce = 8
	// uploadWait is how long one waits for its turn. It must end well inside
	// the server's read and write limits (server.go checks at build time),
	// or the refusal cannot be sent.
	uploadWait = 20 * time.Second
	// uploadWaitMargin is the least time between the end of the wait and
	// the shorter of those limits.
	uploadWaitMargin = 5 * time.Second
	// uploadRetryAfter is what a refused upload is told to wait, in seconds.
	uploadRetryAfter = "5"
	// uploadRead and uploadWrite replace the server's 30 seconds: 10 MiB over
	// a phone takes longer, and so may the answer.
	uploadRead  = 2 * time.Minute
	uploadWrite = 4 * time.Minute
)

// uploadGate stands before the upload service, because Connect reads the
// whole request before any interceptor runs. admit decides from the headers
// and answers those it refuses.
func uploadGate(admit func(http.ResponseWriter, *http.Request) bool, atOnce int, wait time.Duration, next http.Handler) http.Handler {
	slots := make(chan struct{}, atOnce)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !admit(w, r) {
			// A refusal sent while the browser still uploads can get lost; what
			// it sends is thrown away, not kept.
			_, _ = io.CopyN(io.Discard, r.Body, maxUploadRequestBytes)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), wait)
		defer cancel()
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-ctx.Done():
			// ResourceExhausted, not Unavailable: the web screens show the
			// server's sentence for it, and show "can't reach the server" for
			// Unavailable.
			w.Header().Set("Retry-After", uploadRetryAfter)
			err := connect.NewError(connect.CodeResourceExhausted, errors.New("上傳圖片的人太多，請稍後再試"))
			if werr := connect.NewErrorWriter().Write(w, r, err); werr != nil {
				slog.Warn("writing a refusal failed", "error", werr)
			}
			return
		}
		now := time.Now()
		rc := http.NewResponseController(w)
		if err := errors.Join(rc.SetReadDeadline(now.Add(uploadRead)), rc.SetWriteDeadline(now.Add(uploadWrite))); err != nil {
			slog.Warn("an upload keeps the usual time limits", "error", err)
		}
		next.ServeHTTP(w, r)
	})
}
