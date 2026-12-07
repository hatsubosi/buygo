package main

import (
	"os"
	"testing"
)

func TestEnvOrDefault(t *testing.T) {
	const key = "BUYGO_TEST_ENV_OR_DEFAULT"
	t.Setenv(key, "")
	if got := envOrDefault(key, "fallback"); got != "fallback" {
		t.Fatalf("envOrDefault fallback = %q, want %q", got, "fallback")
	}

	t.Setenv(key, "configured")
	if got := envOrDefault(key, "fallback"); got != "configured" {
		t.Fatalf("envOrDefault configured = %q, want %q", got, "configured")
	}

	// Ensure the environment remains visible to subprocesses if needed.
	if got := os.Getenv(key); got != "configured" {
		t.Fatalf("os.Getenv(%q) = %q, want %q", key, got, "configured")
	}
}
