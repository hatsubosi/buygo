package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// GB-24, the role half: a system administrator may make invites for any
// group buy or event (GB-09), so when the role is taken away the unused
// invites they made are revoked in the same transaction, except those for a
// group buy or event they create or manage; used invites and other
// people's invites stay.
func TestRule_GB24_DemotedSysadminsUnusedInvitesAreRevoked(t *testing.T) {
	e := newEvEnv(t)
	sa := fixtures.User(t, e.db, "gb24-sa", user.RoleSysAdmin)
	saCtx := fixtures.AuthContext(sa)
	boss := fixtures.User(t, e.db, "gb24-boss", user.RoleSysAdmin)
	bossCtx := fixtures.AuthContext(boss)

	theirs := e.create(t, nil)          // someone else's group buy
	theirEvent := e.createEvent(t, nil) // someone else's event
	ownGB, err := e.svc.CreateGroupBuy(saCtx, withSettings(nil))
	require.NoError(t, err)
	ownEv, err := e.events.CreateEvent(saCtx, withEvent(nil))
	require.NoError(t, err)

	gbInv, gbTok, err := e.svc.CreateManagerInvite(saCtx, theirs, nil)
	require.NoError(t, err)
	evInv, evTok, err := e.events.CreateEventManagerInvite(saCtx, theirEvent.Event.ID, nil)
	require.NoError(t, err)
	ownGBInv, ownGBTok, err := e.svc.CreateManagerInvite(saCtx, ownGB.GroupBuy.ID, nil)
	require.NoError(t, err)
	ownEvInv, _, err := e.events.CreateEventManagerInvite(saCtx, ownEv.Event.ID, nil)
	require.NoError(t, err)
	usedInv, usedTok, err := e.svc.CreateManagerInvite(saCtx, theirs, nil)
	require.NoError(t, err)
	_, err = e.accept(fixtures.User(t, e.db, "gb24-sa-joiner", user.RoleUser), usedTok)
	require.NoError(t, err)
	bossInv, bossTok, err := e.svc.CreateManagerInvite(bossCtx, theirs, nil)
	require.NoError(t, err)

	// A group buy and an event of someone else's that sa manages.
	managedGB := e.create(t, nil)
	managedEv := e.createEvent(t, nil)
	_, joinTok, err := e.svc.CreateManagerInvite(bossCtx, managedGB, nil)
	require.NoError(t, err)
	_, err = e.accept(sa, joinTok)
	require.NoError(t, err)
	_, joinTok, err = e.events.CreateEventManagerInvite(bossCtx, managedEv.Event.ID, nil)
	require.NoError(t, err)
	_, err = e.accept(sa, joinTok)
	require.NoError(t, err)
	managedGBInv, _, err := e.svc.CreateManagerInvite(saCtx, managedGB, nil)
	require.NoError(t, err)
	managedEvInv, _, err := e.events.CreateEventManagerInvite(saCtx, managedEv.Event.ID, nil)
	require.NoError(t, err)

	t.Run("changes that are not a demotion revoke nothing", func(t *testing.T) {
		_, err := e.users.UpdateUserRole(bossCtx, sa.ID, user.RoleSysAdmin)
		require.NoError(t, err, "sysadmin to sysadmin")
		other := fixtures.User(t, e.db, "gb24-org", user.RoleOrganizer)
		_, err = e.users.UpdateUserRole(bossCtx, other.ID, user.RoleUser)
		require.NoError(t, err, "organizer to user")
		_, err = e.users.UpdateUserRole(bossCtx, other.ID, user.RoleSysAdmin)
		require.NoError(t, err, "a promotion")
		for _, id := range []string{gbInv.ID, evInv.ID, ownGBInv.ID, ownEvInv.ID, usedInv.ID, bossInv.ID} {
			assert.Nil(t, e.revokedAt(t, id))
		}
	})

	t.Run("a refused demotion changes nothing", func(t *testing.T) {
		_, err := e.users.UpdateUserRole(saCtx, sa.ID, user.RoleUser)
		require.Error(t, err, "nobody demotes themself (AU-09)")
		_, err = e.users.UpdateUserRole(fixtures.AuthContext(e.plain), sa.ID, user.RoleUser)
		require.ErrorIs(t, err, service.ErrPermissionDenied)
		assert.Equal(t, user.RoleSysAdmin, userRole(t, e, sa))
		assert.Nil(t, e.revokedAt(t, gbInv.ID))
		assert.Nil(t, e.revokedAt(t, evInv.ID))
	})

	_, err = e.users.UpdateUserRole(bossCtx, sa.ID, user.RoleUser)
	require.NoError(t, err)

	assert.NotNil(t, e.revokedAt(t, gbInv.ID), "an invite for someone else's group buy")
	assert.NotNil(t, e.revokedAt(t, evInv.ID), "an invite for someone else's event")
	assert.True(t, e.clk.Now().Equal(*e.revokedAt(t, gbInv.ID)))
	assert.Nil(t, e.revokedAt(t, ownGBInv.ID), "a group buy they created")
	assert.Nil(t, e.revokedAt(t, ownEvInv.ID), "an event they created")
	assert.Nil(t, e.revokedAt(t, managedGBInv.ID), "a group buy they manage")
	assert.Nil(t, e.revokedAt(t, managedEvInv.ID), "an event they manage")
	assert.Nil(t, e.revokedAt(t, usedInv.ID), "a used invite is untouched")
	assert.NotNil(t, e.row(t, usedInv.ID).UsedAt)
	assert.Nil(t, e.revokedAt(t, bossInv.ID), "another sysadmin's invite")

	late := fixtures.User(t, e.db, "gb24-sa-late", user.RoleUser)
	_, err = e.accept(late, gbTok)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Equal(t, "INVITE_UNUSABLE", reasonOf(err))
	_, err = e.accept(late, evTok)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Equal(t, "INVITE_UNUSABLE", reasonOf(err))
	_, err = e.users.GetManagerInvite(fixtures.AuthContext(late), gbTok)
	require.ErrorIs(t, err, service.ErrNotFound)
	_, err = e.users.GetManagerInvite(fixtures.AuthContext(late), evTok)
	require.ErrorIs(t, err, service.ErrNotFound)
	_, err = e.accept(late, ownGBTok)
	require.NoError(t, err, "the creator's own invite still works")
	_, err = e.accept(fixtures.User(t, e.db, "gb24-sa-late2", user.RoleUser), bossTok)
	require.NoError(t, err)
	assert.Zero(t, e.managerRows(t, theirs, late.ID))
}

func userRole(t *testing.T, e *evEnv, u *user.User) user.Role {
	t.Helper()
	var r string
	require.NoError(t, e.db.Raw(`SELECT role FROM users WHERE id = ?`, u.ID).Scan(&r).Error)
	return user.Role(r)
}

// A request that started while the person was still a sysadmin cannot leave
// an invite behind after the demotion: the insert re-reads the stored role
// under the user row's lock.
func TestRule_GB24_DemotedSysadminMakesNoNewInvite(t *testing.T) {
	e := newEvEnv(t)
	sa := fixtures.User(t, e.db, "gb24-stale", user.RoleSysAdmin)
	boss := fixtures.User(t, e.db, "gb24-stale-boss", user.RoleSysAdmin)
	_, err := e.users.UpdateUserRole(fixtures.AuthContext(boss), sa.ID, user.RoleUser)
	require.NoError(t, err)
	stale := fixtures.AuthContext(sa)
	stale = auth.NewContext(stale, auth.Identity{UserID: sa.ID, Role: user.RoleSysAdmin})
	gb := e.create(t, nil)
	ev := e.createEvent(t, nil).Event.ID

	_, _, err = e.svc.CreateManagerInvite(stale, gb, nil)
	require.ErrorIs(t, err, service.ErrPermissionDenied)
	_, _, err = e.events.CreateEventManagerInvite(stale, ev, nil)
	require.ErrorIs(t, err, service.ErrPermissionDenied)
	var n int
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM manager_invites WHERE created_by = ?`, sa.ID).Scan(&n).Error)
	assert.Zero(t, n)
}

// lockWaits waits until n sessions of the test database wait on a lock.
func lockWaits(t *testing.T, db *gorm.DB, n int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var c int
		require.NoError(t, db.Raw(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&c).Error)
		return c >= n
	}, 5*time.Second, 5*time.Millisecond, "fewer than %d calls waited", n)
}

// inBackground runs call in a goroutine; the channel gets what it returned.
func inBackground(call func() error) <-chan error {
	done := make(chan error, 1)
	go func() { done <- call() }()
	return done
}

// A demotion and an accept of one of the demoted sysadmin's invites, by the
// actor or by the person demoted, at the same time: both take the user row
// before the invite row, so one waits for the other and the result is one
// of the two legal orders, never a deadlock. A third transaction holds what
// the first one needs after the user rows, so both are under way at once.
func TestRule_GB24_DemotionVersusAcceptingAnInvite(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	e := newEvEnv(t)
	for _, who := range []string{"actor", "target"} {
		setup := func(t *testing.T, name string) (actor, target, acceptor *user.User, gb, hold, inv, tok string) {
			actor = fixtures.User(t, e.db, name+"-actor", user.RoleSysAdmin)
			target = fixtures.User(t, e.db, name+"-target", user.RoleSysAdmin)
			acceptor = actor
			if who == "target" {
				acceptor = target
			}
			gb = e.create(t, nil)
			first, _, err := e.svc.CreateManagerInvite(fixtures.AuthContext(target), gb, nil)
			require.NoError(t, err)
			second, tok, err := e.svc.CreateManagerInvite(fixtures.AuthContext(target), gb, nil)
			require.NoError(t, err)
			return actor, target, acceptor, gb, first.ID, second.ID, tok
		}
		demote := func(actor, target *user.User) func() error {
			return func() error {
				_, err := e.users.UpdateUserRole(fixtures.AuthContext(actor), target.ID, user.RoleUser)
				return err
			}
		}

		t.Run("demotion first, accept by the "+who, func(t *testing.T) {
			actor, target, acceptor, gb, hold, inv, tok := setup(t, "dva-d-"+who)
			t0 := e.db.Begin()
			t.Cleanup(func() { t0.Rollback() })
			require.NoError(t, t0.Exec(`SELECT id FROM manager_invites WHERE id = ? FOR UPDATE`, hold).Error)
			demoted := inBackground(demote(actor, target))
			lockWaits(t, e.db, 1) // holds both user rows, its revoke waits on t0
			accepted := inBackground(func() error { _, err := e.accept(acceptor, tok); return err })
			lockWaits(t, e.db, 2) // waits for the acceptor's user row
			require.NoError(t, t0.Commit().Error)

			require.NoError(t, <-demoted)
			err := <-accepted
			require.ErrorIs(t, err, service.ErrFailedPrecondition)
			assert.Equal(t, "INVITE_UNUSABLE", reasonOf(err))
			assert.NotNil(t, e.revokedAt(t, inv))
			assert.Zero(t, e.managerRows(t, gb, acceptor.ID))
		})

		t.Run("accept first, by the "+who, func(t *testing.T) {
			actor, target, acceptor, gb, _, inv, tok := setup(t, "dva-a-"+who)
			t0 := e.db.Begin()
			t.Cleanup(func() { t0.Rollback() })
			require.NoError(t, t0.Exec(`INSERT INTO group_buy_managers (group_buy_id, user_id) VALUES (?, ?)`, gb, acceptor.ID).Error)
			accepted := inBackground(func() error { _, err := e.accept(acceptor, tok); return err })
			lockWaits(t, e.db, 1) // holds the acceptor's row and the invite, its insert waits on t0
			demoted := inBackground(demote(actor, target))
			lockWaits(t, e.db, 2) // waits for the acceptor's user row
			require.NoError(t, t0.Rollback().Error)

			require.NoError(t, <-accepted)
			require.NoError(t, <-demoted)
			assert.Nil(t, e.revokedAt(t, inv), "a used invite is not revoked")
			assert.NotNil(t, e.row(t, inv).UsedAt)
			assert.Equal(t, 1, e.managerRows(t, gb, acceptor.ID))
		})
	}
}
