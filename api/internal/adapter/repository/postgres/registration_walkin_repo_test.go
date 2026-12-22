package postgres

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// The member path with no user is refused before any query: it must not reach
// PostgreSQL as user_id = an empty string and must never write a walk-in (RG-23).
func TestEventRepository_SaveRegistrationWithoutAUser(t *testing.T) {
	db := pgtest.New(t)
	repo := NewEventRepository(db)
	creator := testid.ID("nu-creator")
	seedUser(t, db, creator, "Creator", "c@example.com")
	ev := seedEvent(t, repo, "nu1", creator, lifecycle.Open, evT0)
	keep := func(event.RegistrationTx, *event.Event, map[string]*event.LockedItem, *event.Registration, bool) (bool, error) {
		return false, nil
	}
	for name, row := range map[string]*event.Registration{
		"a new row": {ID: testid.ID("nu-reg"), EventID: ev.ID, CheckinCode: "nu-code-nu-code-nu-code", CreatedAt: evT0, UpdatedAt: evT0},
		"no row":    nil,
	} {
		reg, got, err := repo.SaveRegistration(context.Background(), ev.ID, "", []string{ev.Items[0].ID},
			func(*event.Event) (*event.Registration, error) { return row, nil }, keep)
		assert.Equal(t, domainerr.ErrNotFound, err, name)
		assert.Nil(t, reg, name)
		assert.Nil(t, got, name)
	}
	var n int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM registrations`).Scan(&n).Error)
	assert.Zero(t, n)
}
