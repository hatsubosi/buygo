package clock_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
)

func TestFake_StandsStillUntilMoved(t *testing.T) {
	start := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	c := clock.New(start)

	var now func() time.Time = c.Now
	assert.Equal(t, start, now())
	assert.Equal(t, start, now())

	c.Advance(90 * time.Minute)
	assert.Equal(t, start.Add(90*time.Minute), now())

	later := start.AddDate(0, 0, 30)
	c.Set(later)
	assert.Equal(t, later, now())
}
