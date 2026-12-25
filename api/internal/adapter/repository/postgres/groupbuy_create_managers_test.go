package postgres

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// AU-19: GB-07 and FM-02 let a manager be added only while the person exists; a
// person who deleted their account (AU-15) is not a live user, and adding
// them answers NotFound (A-1d). Creating a group buy with managers named in
// the row must follow the same rule: the people are locked as live users
// (lockLiveUser), so a deletion that commits first is seen and refuses the
// creation, and one that comes later finds the manager rows and removes
// them (AU-15). The repository is the only code that writes managers at
// creation; the service does not name any today, so this is the guard that
// keeps it right if it does.
type createMgrEnv struct {
	db      *gorm.DB
	repo    *GroupBuyRepository
	creator *user.User
}

func newCreateMgrEnv(t *testing.T) *createMgrEnv {
	t.Helper()
	db := pgtest.New(t)
	repo := NewUserRepository(db)
	e := &createMgrEnv{db: db, repo: NewGroupBuyRepository(db)}
	e.creator = e.user(t, repo, "cm-creator")
	return e
}

func (e *createMgrEnv) user(t *testing.T, repo *UserRepository, name string) *user.User {
	t.Helper()
	u := &user.User{ID: testid.ID(name), DisplayName: name, Email: name + "@test.com", Role: user.RoleUser}
	require.NoError(t, repo.Create(context.Background(), u))
	return u
}

func (e *createMgrEnv) gb(name string, managers ...string) *groupbuy.GroupBuy {
	return &groupbuy.GroupBuy{
		ID: testid.ID(name), Title: name, CreatorID: e.creator.ID, ManagerIDs: managers,
		ExchangeRate: decimal.RequireFromString("0.23"), SourceCurrency: "JPY", Status: groupbuy.GroupBuyStatusDraft,
	}
}

func (e *createMgrEnv) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, e.db.Raw(q, args...).Scan(&n).Error)
	return n
}

func (e *createMgrEnv) softDelete(t *testing.T, id string) {
	t.Helper()
	require.NoError(t, e.db.Exec(deletedUserSQL, time.Now(), id).Error)
}

func TestRule_AU19_CreatingWithAManagerBeingDeleted(t *testing.T) {
	t.Run("a manager who deleted their account refuses the creation and nothing is written", func(t *testing.T) {
		e := newCreateMgrEnv(t)
		gone := e.user(t, NewUserRepository(e.db), "cm-gone")
		live := e.user(t, NewUserRepository(e.db), "cm-live")
		e.softDelete(t, gone.ID)

		err := e.repo.Create(context.Background(), e.gb("cm-gb-1", live.ID, gone.ID))
		require.ErrorIs(t, err, domainerr.ErrNotFound)
		assert.Zero(t, e.count(t, `SELECT count(*) FROM group_buys`))
		assert.Zero(t, e.count(t, `SELECT count(*) FROM group_buy_managers`))
	})

	t.Run("a deletion that commits while the creation waits for the manager refuses it", func(t *testing.T) {
		e := newCreateMgrEnv(t)
		m := e.user(t, NewUserRepository(e.db), "cm-racer")

		// The deleting transaction holds the manager's row, as AU-15 does.
		t0 := e.db.Begin()
		t.Cleanup(func() { t0.Rollback() })
		require.NoError(t, t0.Exec(`SELECT id FROM users WHERE id = ? FOR UPDATE`, m.ID).Error)
		created := make(chan error, 1)
		go func() { created <- e.repo.Create(context.Background(), e.gb("cm-gb-2", m.ID)) }()
		lockWaits(t, e.db, 1) // the creation waits for the person, it does not insert past them
		require.NoError(t, t0.Exec(deletedUserSQL, time.Now(), m.ID).Error)
		require.NoError(t, t0.Commit().Error)

		require.ErrorIs(t, <-created, domainerr.ErrNotFound)
		assert.Zero(t, e.count(t, `SELECT count(*) FROM group_buys`))
		assert.Zero(t, e.count(t, `SELECT count(*) FROM group_buy_managers`))
	})

	t.Run("a deletion that rolls back lets the creation through", func(t *testing.T) {
		e := newCreateMgrEnv(t)
		m := e.user(t, NewUserRepository(e.db), "cm-stays")
		t0 := e.db.Begin()
		t.Cleanup(func() { t0.Rollback() })
		require.NoError(t, t0.Exec(`SELECT id FROM users WHERE id = ? FOR UPDATE`, m.ID).Error)
		created := make(chan error, 1)
		go func() { created <- e.repo.Create(context.Background(), e.gb("cm-gb-3", m.ID)) }()
		lockWaits(t, e.db, 1)
		require.NoError(t, t0.Rollback().Error)

		require.NoError(t, <-created)
		assert.Equal(t, 1, e.count(t, `SELECT count(*) FROM group_buy_managers WHERE user_id = ?`, m.ID))
	})

	t.Run("managers, a suspended one included, are added as before", func(t *testing.T) {
		e := newCreateMgrEnv(t)
		repo := NewUserRepository(e.db)
		a, b := e.user(t, repo, "cm-a"), e.user(t, repo, "cm-b")
		require.NoError(t, e.db.Exec(`UPDATE users SET suspended_at = now() WHERE id = ?`, b.ID).Error)

		// B twice, and the creator among them: each is locked once, the creator is no manager.
		require.NoError(t, e.repo.Create(context.Background(), e.gb("cm-gb-4", b.ID, a.ID, b.ID)))
		got, err := e.repo.GetByID(context.Background(), testid.ID("cm-gb-4"))
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{a.ID, b.ID}, got.ManagerIDs)
	})
}

// Creating a group buy locks the creator and the managers in ID order
// (algorithms.md, lock order), whoever is named first. There is no rule code
// for it, so the test has a descriptive name. The creator is made the person
// with the greater ID: without the sort Create would lock the creator first,
// and while it waits for the lower-ID manager it would already hold the
// creator's row.
func TestCreateGroupBuyLocksPeopleInIDOrder(t *testing.T) {
	e := newCreateMgrEnv(t)
	repo := NewUserRepository(e.db)
	var low *user.User
	for i := 0; low == nil; i++ {
		name := fmt.Sprintf("cm-low-%d", i)
		if testid.ID(name) < e.creator.ID {
			low = e.user(t, repo, name)
		}
	}

	// T1 holds the lower-ID manager, so Create must wait on that row.
	t1 := e.db.Begin()
	t.Cleanup(func() { t1.Rollback() })
	require.NoError(t, t1.Exec(`SELECT id FROM users WHERE id = ? FOR UPDATE`, low.ID).Error)

	created := make(chan error, 1)
	go func() { created <- e.repo.Create(context.Background(), e.gb("cm-gb-order", low.ID)) }()
	lockWaits(t, e.db, 1)

	// In ID order Create is stuck on the lower ID and has not touched the
	// creator, so a no-wait exclusive lock on the creator succeeds. Out of
	// order it already holds KEY SHARE there and this fails (55P03).
	t2 := e.db.Begin()
	t.Cleanup(func() { t2.Rollback() })
	require.NoError(t, t2.Exec(`SELECT id FROM users WHERE id = ? FOR UPDATE NOWAIT`, e.creator.ID).Error,
		"Create locked the higher ID (the creator) before the lower one")
	require.NoError(t, t2.Rollback().Error)
	require.NoError(t, t1.Rollback().Error)

	select {
	case err := <-created:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("Create did not finish after the locks were released")
	}
	assert.Equal(t, 1, e.count(t, `SELECT count(*) FROM group_buy_managers WHERE user_id = ?`, low.ID))
}

// deletedUserSQL is the end of AU-15's deletion: the row is kept, marked and
// cleared as users_deleted_check demands.
const deletedUserSQL = `UPDATE users SET deleted_at = ?, email = NULL, avatar_url = NULL, suspended_at = NULL, role = 'user',
	default_contact_platform = NULL, default_contact_handle = NULL, notify_activity = false, notify_deadline = false WHERE id = ?`

// lockWaits waits until n sessions of the test database wait on a lock.
func lockWaits(t *testing.T, db *gorm.DB, n int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var c int
		require.NoError(t, db.Raw(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&c).Error)
		return c >= n
	}, 5*time.Second, 5*time.Millisecond, "fewer than %d calls waited", n)
}

// favorite puts userID on the creator's 常用 VIP list, straight in SQL, so
// that a row for a deleted user can be written too.
func (e *createMgrEnv) favorite(t *testing.T, userID string) {
	t.Helper()
	require.NoError(t, e.db.Exec(`INSERT INTO favorite_vips (owner_id, user_id) VALUES (?, ?)`, e.creator.ID, userID).Error)
}

// AU-15 removes a deleted user's favourite rows; a creation running at the
// same moment may still have read one, which is what the row inserted here
// after the deletion stands for.
func TestRule_VP12_CreateSkipsDeletedFavorite(t *testing.T) {
	e := newCreateMgrEnv(t)
	repo := NewUserRepository(e.db)
	gone, live := e.user(t, repo, "cm-gone"), e.user(t, repo, "cm-live")
	e.softDelete(t, gone.ID)
	e.favorite(t, gone.ID)
	e.favorite(t, live.ID)

	require.NoError(t, e.repo.Create(context.Background(), e.gb("cm-gb-fav")))
	var vips []string
	require.NoError(t, e.db.Raw(`SELECT user_id FROM group_buy_vips WHERE group_buy_id = ?`, testid.ID("cm-gb-fav")).Scan(&vips).Error)
	assert.Equal(t, []string{live.ID}, vips)
}

// The favourite VIPs' user rows are locked in the same ID-ordered pass as the
// creator's, and the favourite rows after the users (algorithms.md, lock
// order).
func TestRule_VP12_CreateLocksFavoritesInIDOrder(t *testing.T) {
	e := newCreateMgrEnv(t)
	repo := NewUserRepository(e.db)
	var low *user.User
	for i := 0; low == nil; i++ {
		name := fmt.Sprintf("cm-fav-%d", i)
		if testid.ID(name) < e.creator.ID {
			low = e.user(t, repo, name)
		}
	}
	e.favorite(t, low.ID)

	t1 := e.db.Begin()
	t.Cleanup(func() { t1.Rollback() })
	require.NoError(t, t1.Exec(`SELECT id FROM users WHERE id = ? FOR UPDATE`, low.ID).Error)

	created := make(chan error, 1)
	go func() { created <- e.repo.Create(context.Background(), e.gb("cm-gb-fav-order")) }()
	lockWaits(t, e.db, 1)

	t2 := e.db.Begin()
	t.Cleanup(func() { t2.Rollback() })
	require.NoError(t, t2.Exec(`SELECT id FROM users WHERE id = ? FOR UPDATE NOWAIT`, e.creator.ID).Error,
		"Create locked the creator before the lower-ID favourite")
	require.NoError(t, t2.Exec(`SELECT user_id FROM favorite_vips WHERE owner_id = ? FOR UPDATE NOWAIT`, e.creator.ID).Error,
		"Create locked the favourite row before the favourite's user row")
	require.NoError(t, t2.Rollback().Error)
	require.NoError(t, t1.Rollback().Error)

	select {
	case err := <-created:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("Create did not finish after the locks were released")
	}
	assert.Equal(t, 1, e.count(t, `SELECT count(*) FROM group_buy_vips WHERE user_id = ?`, low.ID))
}

// vips is the group buy's VIP list, straight from the table.
func (e *createMgrEnv) vips(t *testing.T, name string) []string {
	t.Helper()
	var ids []string
	require.NoError(t, e.db.Raw(`SELECT user_id FROM group_buy_vips WHERE group_buy_id = ?`, testid.ID(name)).Scan(&ids).Error)
	return ids
}

// A favourite removed after Create first read the list, while it waits for the
// users' rows, is left out: the list is read again after the locks.
func TestRule_VP12_CreateLeavesOutFavoriteRemovedMeanwhile(t *testing.T) {
	e := newCreateMgrEnv(t)
	repo := NewUserRepository(e.db)
	held, removed := e.user(t, repo, "cm-held"), e.user(t, repo, "cm-removed")
	e.favorite(t, held.ID)
	e.favorite(t, removed.ID)

	t1 := e.db.Begin()
	t.Cleanup(func() { t1.Rollback() })
	require.NoError(t, t1.Exec(`SELECT id FROM users WHERE id = ? FOR UPDATE`, held.ID).Error)
	created := make(chan error, 1)
	go func() { created <- e.repo.Create(context.Background(), e.gb("cm-gb-removed")) }()
	lockWaits(t, e.db, 1)
	require.NoError(t, NewManagementRepository(e.db).RemoveFavoriteVip(context.Background(), e.creator.ID, removed.ID))
	require.NoError(t, t1.Rollback().Error)

	select {
	case err := <-created:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("Create did not finish after the locks were released")
	}
	assert.Equal(t, []string{held.ID}, e.vips(t, "cm-gb-removed"))
}

func TestRule_VP12_ManagerWhoIsFavoriteListedOnce(t *testing.T) {
	e := newCreateMgrEnv(t)
	m := e.user(t, NewUserRepository(e.db), "cm-both")
	e.favorite(t, m.ID)

	require.NoError(t, e.repo.Create(context.Background(), e.gb("cm-gb-both", m.ID)))
	assert.Equal(t, []string{m.ID}, e.vips(t, "cm-gb-both"))
	assert.Equal(t, 1, e.count(t, `SELECT count(*) FROM group_buy_managers WHERE user_id = ?`, m.ID))
}

// Being on the favourite list, which lets a deleted user be skipped, does not
// make a deleted manager skippable.
func TestRule_VP12_DeletedManagerWhoIsFavoriteRefuses(t *testing.T) {
	e := newCreateMgrEnv(t)
	gone := e.user(t, NewUserRepository(e.db), "cm-gone")
	e.softDelete(t, gone.ID)
	e.favorite(t, gone.ID)

	err := e.repo.Create(context.Background(), e.gb("cm-gb-gone", gone.ID))
	require.ErrorIs(t, err, domainerr.ErrNotFound)
	assert.Zero(t, e.count(t, `SELECT count(*) FROM group_buys`))
	assert.Zero(t, e.count(t, `SELECT count(*) FROM group_buy_managers`))
	assert.Zero(t, e.count(t, `SELECT count(*) FROM group_buy_vips`))
}

// The re-read holds the favourite rows until the creation commits: a removal
// cannot take one between the read and the copy.
func TestRule_VP12_CreateHoldsFavoriteRows(t *testing.T) {
	e := newCreateMgrEnv(t)
	f := e.user(t, NewUserRepository(e.db), "cm-fav-held")
	e.favorite(t, f.ID)

	// T1 stops Create at its insert into the VIP list.
	t1 := e.db.Begin()
	t.Cleanup(func() { t1.Rollback() })
	require.NoError(t, t1.Exec(`LOCK TABLE group_buy_vips IN SHARE MODE`).Error)
	created := make(chan error, 1)
	go func() { created <- e.repo.Create(context.Background(), e.gb("cm-gb-held")) }()
	lockWaits(t, e.db, 1)

	t2 := e.db.Begin()
	t.Cleanup(func() { t2.Rollback() })
	require.Error(t, t2.Exec(`SELECT user_id FROM favorite_vips WHERE owner_id = ? FOR UPDATE NOWAIT`, e.creator.ID).Error,
		"Create holds no lock on the favourite row")
	require.NoError(t, t2.Rollback().Error)
	require.NoError(t, t1.Rollback().Error)

	select {
	case err := <-created:
		require.NoError(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("Create did not finish after the locks were released")
	}
	assert.Equal(t, []string{f.ID}, e.vips(t, "cm-gb-held"))
}
