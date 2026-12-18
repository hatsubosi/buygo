package main

import (
	"net/http"
	"time"
)

// The server's time limits. An upload that is admitted gets longer ones
// (uploadRead, uploadWrite); everything else, and every refusal, keeps these.
const (
	serverReadHeaderTimeout = 5 * time.Second
	serverReadTimeout       = 30 * time.Second
	serverWriteTimeout      = 30 * time.Second
	serverIdleTimeout       = 60 * time.Second
)

// An upload waiting for a slot is answered before the connection's read and
// write limits end, or the answer is never sent (the client sees an empty
// reply or a 502 from the proxy). Stated for the compiler: this fails to
// build if uploadWait plus the margin passes either limit.
const (
	_ = uint64(serverReadTimeout - uploadWait - uploadWaitMargin)
	_ = uint64(serverWriteTimeout - uploadWait - uploadWaitMargin)
)

// newHTTPServer is the server with its production time limits.
func newHTTPServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: serverReadHeaderTimeout,
		ReadTimeout:       serverReadTimeout,
		WriteTimeout:      serverWriteTimeout,
		IdleTimeout:       serverIdleTimeout,
	}
}
