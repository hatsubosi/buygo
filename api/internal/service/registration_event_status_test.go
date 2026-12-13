package service_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// RG-15: a registration carries the event's status at the service's clock,
// archived included, so the list needs no second lookup.
func TestRule_RG15_RegistrationCarriesEventStatus(t *testing.T) {
	e := newRegEnv(t, nil)
	_, ctx := e.member(t)
	now := e.clk.Now()
	ahead, past := now.Add(2*time.Hour), now.Add(-time.Minute)

	cases := []struct {
		name     string
		status   lifecycle.Status
		deadline *time.Time
		want     lifecycle.Status
		canMod   bool
	}{
		{"open, no deadline", lifecycle.Open, nil, lifecycle.Open, true},
		{"open, deadline ahead", lifecycle.Open, &ahead, lifecycle.Open, true},
		{"open, deadline passed counts as closed", lifecycle.Open, &past, lifecycle.Closed, false},
		{"closed by hand", lifecycle.Closed, nil, lifecycle.Closed, false},
		{"archived", lifecycle.Archived, nil, lifecycle.Archived, false},
	}
	ids := map[string]string{}
	for i, c := range cases {
		env := e
		if i > 0 {
			env = newRegEnvIn(t, e.evEnv)
		}
		env.register(t, ctx, seat(env.items[0], 1))
		env.putEvent(t, env.evID, c.status, c.deadline)
		ids[c.name] = env.evID
		e.clk.Advance(time.Minute) // keep the deadline "passed" case passed
	}
	// The clock moved; recompute what the table means at the end.
	views, total, err := e.events.GetMyRegistrations(ctx, 100, 0)
	require.NoError(t, err)
	require.Equal(t, len(cases), total)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got *service.RegistrationView
			for _, v := range views {
				if v.Registration.EventID == ids[c.name] {
					got = v
				}
			}
			require.NotNil(t, got)
			assert.Equal(t, c.want, got.EventStatus)
			assert.Equal(t, c.canMod, got.CanModify, "modifiable uses the same status")
			if c.deadline == nil {
				assert.Nil(t, got.Event.RegistrationDeadline)
			} else if assert.NotNil(t, got.Event.RegistrationDeadline) {
				assert.True(t, c.deadline.Equal(*got.Event.RegistrationDeadline))
			}
		})
	}
}

// Reading a member's registrations costs the same number of statements for 2
// events as for 12.
func TestRule_RG15_ListStatementsDoNotGrowWithEvents(t *testing.T) {
	e := newRegEnv(t, nil)
	_, ctx := e.member(t)
	n := countStatements(t, e.db)
	made := 0
	place := func(count int) {
		for range count {
			env := e
			if made > 0 {
				env = newRegEnvIn(t, e.evEnv)
			}
			made++
			env.register(t, ctx, seat(env.items[0], 1))
			e.clk.Advance(time.Minute)
		}
	}
	measure := func(want int) int64 {
		before := n.Load()
		views, total, err := e.events.GetMyRegistrations(ctx, 100, 0)
		require.NoError(t, err)
		require.Equal(t, want, total)
		require.Len(t, views, want)
		return n.Load() - before
	}
	place(2)
	small := measure(2)
	place(10)
	large := measure(12)
	t.Log(fmt.Sprintf("statements for 2 events %d, for 12 events %d", small, large))
	assert.Equal(t, small, large)
	assert.Positive(t, small)
}
