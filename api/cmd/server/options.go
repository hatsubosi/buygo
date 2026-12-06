package main

import "connectrpc.com/connect"

// maxRequestBytes caps one request message (OR-18); the reverse proxy uses
// the same limit for the whole request body.
const maxRequestBytes = 1 << 20

// isDevelopment reports whether APP_ENV selects the development setup. Any
// other value, including unset, gets the production checks (A-13).
func isDevelopment(appEnv string) bool {
	return appEnv == "development"
}

// connectHandlerOptions are the options every Connect service handler gets.
func connectHandlerOptions(interceptors ...connect.Interceptor) []connect.HandlerOption {
	return []connect.HandlerOption{
		connect.WithInterceptors(interceptors...),
		connect.WithReadMaxBytes(maxRequestBytes),
	}
}
