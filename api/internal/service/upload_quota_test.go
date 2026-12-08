package service

import (
	"testing"
	"time"
)

// The quota forgets people whose last upload URL is more than 24 hours old
// (A-16b: an emptied list leaves the map).
func TestUploadQuota_ForgetsIdlePeople(t *testing.T) {
	q := newUploadQuota()
	t0 := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	if !q.take("a", t0) || !q.take("b", t0.Add(2*time.Hour)) {
		t.Fatal("first URLs refused")
	}
	if q.size() != 2 {
		t.Fatalf("size = %d, want 2", q.size())
	}
	q.take("c", t0.Add(25*time.Hour))
	if got := q.size(); got != 2 {
		t.Fatalf("after a's 24 hours: size = %d, want 2 (b and c)", got)
	}
	q.take("c", t0.Add(27*time.Hour))
	if got := q.size(); got != 1 {
		t.Fatalf("after b's 24 hours: size = %d, want 1 (c)", got)
	}
}
