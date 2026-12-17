package main

import "connectrpc.com/connect"

// maxRequestBytes caps one request message (OR-18); the reverse proxy uses
// the same limit for the whole request body.
const maxRequestBytes = 1 << 20

// maxUploadRequestBytes is the same for the upload service, whose messages
// carry an image: 10 MiB as base64, for callers that send JSON.
const maxUploadRequestBytes = 14 << 20

// isDevelopment reports whether APP_ENV selects the development setup. Any
// other value, including unset, gets the production checks (A-13).
func isDevelopment(appEnv string) bool {
	return appEnv == "development"
}

// connectHandlerOptions are the options every Connect service handler gets.
func connectHandlerOptions(interceptors ...connect.Interceptor) []connect.HandlerOption {
	return handlerOptions(maxRequestBytes, interceptors...)
}

func handlerOptions(maxBytes int, interceptors ...connect.Interceptor) []connect.HandlerOption {
	return []connect.HandlerOption{
		connect.WithInterceptors(interceptors...),
		connect.WithReadMaxBytes(maxBytes),
	}
}
