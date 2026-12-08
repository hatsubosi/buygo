package s3test

import (
	"testing"
)

// With Docker unreachable the package fails with exit code 1 and its tests
// never run: no silent skip.
func TestWrap_FailsWithoutDocker(t *testing.T) {
	t.Setenv("DOCKER_HOST", "unix:///nonexistent/docker.sock")
	ran := false
	code := Wrap(func() int { ran = true; return 0 })
	if code != 1 {
		t.Fatalf("Wrap returned %d, want 1", code)
	}
	if ran {
		t.Fatal("the tests ran without storage")
	}
}

// New without Wrap or Main says what is missing.
func TestNew_NeedsWrap(t *testing.T) {
	ft := &fatalRecorder{TB: t}
	func() {
		defer func() { _ = recover() }()
		New(ft)
	}()
	if ft.msg == "" {
		t.Fatal("New did not fail without a container")
	}
}

type fatalRecorder struct {
	testing.TB
	msg string
}

func (f *fatalRecorder) Helper() {}
func (f *fatalRecorder) Fatal(args ...any) {
	f.msg = "fatal"
	panic("stop")
}
