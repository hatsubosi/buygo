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
	// maxUploadsPerUser is how many of those one user may hold at a time
	// (UP-04); their next one waits like any other, and is refused the same way.
	maxUploadsPerUser = 2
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

// uploadTooLarge is what a request over the ceiling is told, whether its
// Content-Length says so or its body turns out so.
const uploadTooLarge = "圖片超過 10 MiB，請換一張"

// userSeats is what the gate needs to hold a user to maxUploadsPerUser:
// Acquire waits for a seat of key and returns what gives it back, or the error
// of ctx when the wait ended first.
type userSeats interface {
	Acquire(ctx context.Context, key string) (release func(), err error)
}

// uploadGate stands before the upload service, because Connect reads the
// whole request before any interceptor runs. admit decides from the headers
// (signed in, may upload, count not used up) and answers those it refuses.
//
// What the headers decide is answered without reading the body and without
// waiting for a slot, in this order: admit, then a Content-Length over the
// ceiling. A body with no Content-Length is read, up to the ceiling. The
// refused body is not drained: net/http closes the connection after the
// answer when megabytes are unread, and the answer reaches the client first.
//
// admit also names the caller. With perUser (UP-04) the caller's seat is taken
// first, so one who waits for it holds none of the shared slots; a caller with
// no name, or no perUser, is held to the shared slots alone.
func uploadGate(admit func(http.ResponseWriter, *http.Request) (userID string, ok bool), perUser userSeats, atOnce int, wait time.Duration, next http.Handler) http.Handler {
	slots := make(chan struct{}, atOnce)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID, ok := admit(w, r)
		if !ok {
			return
		}
		switch {
		case r.ContentLength > maxUploadRequestBytes:
			refuse(w, r, connect.NewError(connect.CodeResourceExhausted, errors.New(uploadTooLarge)))
			return
		case r.ContentLength < 0:
			r.Body = &ceilingBody{ReadCloser: r.Body, left: maxUploadRequestBytes}
		}
		ctx, cancel := context.WithTimeout(r.Context(), wait)
		defer cancel()
		// ResourceExhausted, not Unavailable: the web screens show the
		// server's sentence for it, and show "can't reach the server" for
		// Unavailable.
		busy := func(text string) {
			w.Header().Set("Retry-After", uploadRetryAfter)
			refuse(w, r, connect.NewError(connect.CodeResourceExhausted, errors.New(text)))
		}
		if perUser != nil && userID != "" {
			release, err := perUser.Acquire(ctx, userID)
			if err != nil {
				busy("你同時上傳的圖片太多，請等前面的傳完再試")
				return
			}
			defer release()
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-ctx.Done():
			busy("上傳圖片的人太多，請稍後再試")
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

// refuse answers err in the protocol of the request.
func refuse(w http.ResponseWriter, r *http.Request, err error) {
	if werr := connect.NewErrorWriter().Write(w, r, err); werr != nil {
		slog.Warn("writing a refusal failed", "error", werr)
	}
}

// ceilingBody reads at most left bytes of a body whose length is not known;
// asked for one more it fails with the error Connect passes on as it is.
type ceilingBody struct {
	io.ReadCloser
	left int64
}

func (b *ceilingBody) Read(p []byte) (int, error) {
	if b.left < 0 {
		return 0, connect.NewError(connect.CodeResourceExhausted, errors.New(uploadTooLarge))
	}
	if int64(len(p)) > b.left+1 {
		p = p[:b.left+1]
	}
	n, err := b.ReadCloser.Read(p)
	b.left -= int64(n)
	if b.left < 0 { // one byte past the ceiling
		return n - 1, connect.NewError(connect.CodeResourceExhausted, errors.New(uploadTooLarge))
	}
	return n, err
}
