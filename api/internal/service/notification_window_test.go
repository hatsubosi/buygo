package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// Both limits look at the last 24 hours, when the letter is asked for and
// when it goes: one a minute inside still counts, one a minute outside not.
func TestRule_NT10_TheWindowIsADay(t *testing.T) {
	const day = 24 * time.Hour
	for _, c := range []struct {
		name   string
		limit  int
		record func(e *addrEnv, userID string, at time.Time) error
	}{
		{"per mailbox", notify.MaxPerAddress, func(e *addrEnv, _ string, at time.Time) error {
			_, err := e.repo.RecordSend(context.Background(), notify.ClassConfirm, notify.AddressHash("w@example.com"), nil, at)
			return err
		}},
		{"per requester", notify.MaxPerRequester, func(e *addrEnv, userID string, at time.Time) error {
			who, err := e.repo.Requester(context.Background(), userID)
			if err != nil {
				return err
			}
			_, err = e.repo.RecordSend(context.Background(), notify.ClassConfirm, notify.AddressHash("elsewhere@example.com"), who, at)
			return err
		}},
	} {
		for _, age := range []struct {
			old     time.Duration
			counted bool
		}{{day - time.Minute, true}, {day + time.Minute, false}} {
			t.Run(c.name+" asked "+age.old.String(), func(t *testing.T) {
				e := newAddrEnv(t)
				for range c.limit {
					require.NoError(t, c.record(e, e.u.ID, e.clk.Now().Add(-age.old)))
				}
				err := e.addr.RequestConfirmation(e.ctx, "w@example.com")
				if age.counted {
					assert.ErrorIs(t, err, service.ErrResourceExhausted)
				} else {
					assert.NoError(t, err)
				}
			})
			t.Run(c.name+" sent "+age.old.String(), func(t *testing.T) {
				e := newAddrEnv(t)
				require.NoError(t, e.addr.RequestConfirmation(e.ctx, "w@example.com"))
				for range c.limit {
					require.NoError(t, c.record(e, e.u.ID, e.clk.Now().Add(-age.old)))
				}
				want := 1
				if age.counted {
					want = 0
				}
				assert.Equal(t, want, e.send(t))
			})
		}
	}
}

// The profile tells an address nothing was asked for from one a letter is on
// its way to by the pending address, the current one included.
func TestRule_NT11_PendingSaysALetterWasAskedFor(t *testing.T) {
	e := newAddrEnv(t)
	before, err := e.addr.Of(e.ctx, e.u.ID)
	require.NoError(t, err)
	assert.Empty(t, before.Pending)
	require.NoError(t, e.addr.RequestConfirmation(e.ctx, ""))
	after, err := e.addr.Of(e.ctx, e.u.ID)
	require.NoError(t, err)
	assert.Equal(t, "line@example.com", after.Pending)
}
