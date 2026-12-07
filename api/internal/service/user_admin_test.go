package service_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// sessionsOf counts the user's stored sessions.
func (e *userEnv) sessionsOf(t *testing.T, u *user.User) int64 {
	t.Helper()
	var n int64
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM sessions WHERE user_id = ?`, u.ID).Scan(&n).Error)
	return n
}

func (e *userEnv) addSession(t *testing.T, u *user.User, name string) {
	t.Helper()
	require.NoError(t, postgres.NewSessionRepository(e.db).Create(context.Background(), &user.Session{
		ID:         fixtures.ID("session-" + name),
		TokenHash:  []byte("hash-" + name),
		UserID:     u.ID,
		CreatedAt:  userT0,
		LastSeenAt: userT0,
		ExpiresAt:  userT0.AddDate(0, 0, 30),
	}))
}

func (e *userEnv) roleOf(t *testing.T, u *user.User) user.Role {
	t.Helper()
	got, err := e.users.GetByID(context.Background(), u.ID)
	require.NoError(t, err)
	return got.Role
}

func TestRule_AU08_SuspendedUserIsRejectedEverywhere(t *testing.T) {
	e := newUserEnv(t)
	admin := fixtures.User(t, e.db, "admin-1", user.RoleSysAdmin)
	creator := fixtures.User(t, e.db, "creator-1", user.RoleOrganizer)
	buyer := fixtures.User(t, e.db, "buyer-1", user.RoleUser)
	other := fixtures.User(t, e.db, "buyer-2", user.RoleUser)

	gbSvc := service.NewGroupBuyService(postgres.NewGroupBuyRepository(e.db), time.Now)
	created, err := gbSvc.CreateGroupBuy(fixtures.AuthContext(creator), service.GroupBuySettingsInput{Title: "Spring order", SourceCurrency: "JPY", ExchangeRate: "0.23"})
	require.NoError(t, err)
	gbID := created.GroupBuy.ID
	// Opened straight in SQL: the status change is work item 2-4.
	require.NoError(t, e.db.Exec(`UPDATE group_buys SET status = 'open' WHERE id = ?`, gbID).Error)
	orderID := fixtures.Order(t, e.db, "order-1", gbID, buyer.ID)

	e.addSession(t, buyer, "b1")
	e.addSession(t, buyer, "b2")
	e.addSession(t, other, "o1")

	got, err := e.svc.SetUserSuspended(fixtures.AuthContext(admin), buyer.ID, true)
	require.NoError(t, err)
	require.NotNil(t, got.User.SuspendedAt)
	assert.Equal(t, userT0, got.User.SuspendedAt.UTC(), "the suspension time comes from the injected clock")
	assert.Equal(t, int64(0), e.sessionsOf(t, buyer), "all of the suspended user's sessions are gone")
	assert.Equal(t, int64(1), e.sessionsOf(t, other), "other users keep theirs")

	var orders int64
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM orders WHERE id = ? AND user_id = ?`, orderID, buyer.ID).Scan(&orders).Error)
	assert.Equal(t, int64(1), orders, "the order stays")

	stored, err := e.users.GetByID(context.Background(), buyer.ID)
	require.NoError(t, err)
	assert.NotNil(t, stored.SuspendedAt)

	got, err = e.svc.SetUserSuspended(fixtures.AuthContext(admin), buyer.ID, false)
	require.NoError(t, err)
	assert.Nil(t, got.User.SuspendedAt, "restoring clears the suspension")
	e.addSession(t, buyer, "b3")
	assert.Equal(t, int64(1), e.sessionsOf(t, buyer), "restoring does not delete anything, and new sessions work")
}

func TestRule_AU09_OnlySysadminChangesRolesAndSuspension(t *testing.T) {
	e := newUserEnv(t)
	admin := fixtures.User(t, e.db, "admin-1", user.RoleSysAdmin)
	organizer := fixtures.User(t, e.db, "organizer-1", user.RoleOrganizer)
	plain := fixtures.User(t, e.db, "user-1", user.RoleUser)
	target := fixtures.User(t, e.db, "target-1", user.RoleUser)
	anon := context.Background()
	adminViaToken := viaToken(admin)

	t.Run("callers who are not sysadmin", func(t *testing.T) {
		for name, ctx := range map[string]context.Context{
			"organizer":      fixtures.AuthContext(organizer),
			"plain user":     fixtures.AuthContext(plain),
			"sysadmin token": adminViaToken,
		} {
			_, err := e.svc.UpdateUserRole(ctx, target.ID, user.RoleOrganizer)
			assert.ErrorIs(t, err, service.ErrPermissionDenied, "%s: UpdateUserRole", name)
			_, err = e.svc.SetUserSuspended(ctx, target.ID, true)
			assert.ErrorIs(t, err, service.ErrPermissionDenied, "%s: SetUserSuspended", name)
			_, _, err = e.svc.ListUsers(ctx, service.ListUsersQuery{})
			assert.ErrorIs(t, err, service.ErrPermissionDenied, "%s: ListUsers", name)
		}
		_, err := e.svc.UpdateUserRole(anon, target.ID, user.RoleOrganizer)
		assert.ErrorIs(t, err, service.ErrUnauthorized)
		_, err = e.svc.SetUserSuspended(anon, target.ID, true)
		assert.ErrorIs(t, err, service.ErrUnauthorized)
		_, _, err = e.svc.ListUsers(anon, service.ListUsersQuery{})
		assert.ErrorIs(t, err, service.ErrUnauthorized)

		assert.Equal(t, user.RoleUser, e.roleOf(t, target), "nothing changed")
		got, err := e.users.GetByID(context.Background(), target.ID)
		require.NoError(t, err)
		assert.Nil(t, got.SuspendedAt)
	})

	t.Run("a stale identity does not outrank the stored role", func(t *testing.T) {
		// The context says sysadmin, the database says user (demoted a moment ago).
		stale := auth.NewContext(context.Background(), auth.Identity{UserID: plain.ID, Role: user.RoleSysAdmin})
		_, err := e.svc.UpdateUserRole(stale, target.ID, user.RoleOrganizer)
		assert.ErrorIs(t, err, service.ErrPermissionDenied)
		_, err = e.svc.SetUserSuspended(stale, target.ID, true)
		assert.ErrorIs(t, err, service.ErrPermissionDenied)
		assert.Equal(t, user.RoleUser, e.roleOf(t, target))
	})

	t.Run("sysadmin grants and removes roles", func(t *testing.T) {
		ctx := fixtures.AuthContext(admin)
		got, err := e.svc.UpdateUserRole(ctx, target.ID, user.RoleOrganizer)
		require.NoError(t, err)
		assert.Equal(t, user.RoleOrganizer, got.User.Role)
		got, err = e.svc.UpdateUserRole(ctx, target.ID, user.RoleSysAdmin)
		require.NoError(t, err)
		assert.Equal(t, user.RoleSysAdmin, got.User.Role)
		got, err = e.svc.UpdateUserRole(ctx, target.ID, user.RoleUser)
		require.NoError(t, err)
		assert.Equal(t, user.RoleUser, got.User.Role)
		assert.Equal(t, user.RoleUser, e.roleOf(t, target))
	})

	t.Run("cannot change own role or suspend self", func(t *testing.T) {
		ctx := fixtures.AuthContext(admin)
		_, err := e.svc.UpdateUserRole(ctx, admin.ID, user.RoleUser)
		assert.ErrorIs(t, err, service.ErrSelfChange)
		_, err = e.svc.UpdateUserRole(ctx, admin.ID, user.RoleSysAdmin)
		assert.ErrorIs(t, err, service.ErrSelfChange, "even to the role they already have")
		_, err = e.svc.SetUserSuspended(ctx, admin.ID, true)
		assert.ErrorIs(t, err, service.ErrSelfChange)
		_, err = e.svc.SetUserSuspended(ctx, admin.ID, false)
		assert.ErrorIs(t, err, service.ErrSelfChange)

		got, err := e.users.GetByID(context.Background(), admin.ID)
		require.NoError(t, err)
		assert.Equal(t, user.RoleSysAdmin, got.Role)
		assert.Nil(t, got.SuspendedAt)
	})

	t.Run("bad requests", func(t *testing.T) {
		ctx := fixtures.AuthContext(admin)
		_, err := e.svc.UpdateUserRole(ctx, target.ID, user.Role(""))
		assert.ErrorIs(t, err, service.ErrInvalidArgument)
		_, err = e.svc.UpdateUserRole(ctx, target.ID, user.Role("root"))
		assert.ErrorIs(t, err, service.ErrInvalidArgument)
		_, err = e.svc.UpdateUserRole(ctx, fixtures.ID("nobody"), user.RoleOrganizer)
		assert.ErrorIs(t, err, service.ErrNotFound)
		_, err = e.svc.SetUserSuspended(ctx, fixtures.ID("nobody"), true)
		assert.ErrorIs(t, err, service.ErrNotFound)
	})

	t.Run("two sysadmins acting on each other at once leave one", func(t *testing.T) {
		a := fixtures.User(t, e.db, "admin-a", user.RoleSysAdmin)
		b := fixtures.User(t, e.db, "admin-b", user.RoleSysAdmin)
		for _, tc := range []struct {
			name string
			act  func(ctx context.Context, target *user.User) error
		}{
			{"demote", func(ctx context.Context, target *user.User) error {
				_, err := e.svc.UpdateUserRole(ctx, target.ID, user.RoleUser)
				return err
			}},
			{"suspend", func(ctx context.Context, target *user.User) error {
				_, err := e.svc.SetUserSuspended(ctx, target.ID, true)
				return err
			}},
		} {
			for round := 0; round < 5; round++ {
				require.NoError(t, e.db.Exec(`UPDATE users SET role = 'sysadmin', suspended_at = NULL WHERE id IN (?, ?)`, a.ID, b.ID).Error)
				errs := make([]error, 2)
				var wg sync.WaitGroup
				wg.Add(2)
				go func() { defer wg.Done(); errs[0] = tc.act(fixtures.AuthContext(a), b) }()
				go func() { defer wg.Done(); errs[1] = tc.act(fixtures.AuthContext(b), a) }()
				wg.Wait()

				var active int64
				require.NoError(t, e.db.Raw(`SELECT count(*) FROM users WHERE id IN (?, ?) AND role = 'sysadmin' AND suspended_at IS NULL`, a.ID, b.ID).Scan(&active).Error)
				assert.Equal(t, int64(1), active, "%s round %d: exactly one of them is still an active sysadmin (errors %v)", tc.name, round, errs)
			}
		}
	})
}

func TestRule_SA01_ListAndSearchUsers(t *testing.T) {
	e := newUserEnv(t)
	admin := fixtures.User(t, e.db, "admin-1", user.RoleSysAdmin)
	ctx := fixtures.AuthContext(admin)

	// Distinct creation times fix the order: oldest first.
	mk := func(name, display, email string, role user.Role, age int) *user.User {
		u := fixtures.User(t, e.db, name, role)
		u.DisplayName = display
		u.Email = email
		u.CreatedAt = userT0.Add(-1000 * time.Hour).Add(time.Duration(age) * time.Hour)
		require.NoError(t, e.users.Update(context.Background(), u))
		return u
	}
	require.NoError(t, e.db.Exec(`UPDATE users SET created_at = ? WHERE id = ?`, userT0.Add(-2000*time.Hour), admin.ID).Error)
	alice := mk("alice", "Alice Chen", "alice@example.test", user.RoleOrganizer, 1)
	bob := mk("bob", "Bob 100%_off", "bob@mail.test", user.RoleUser, 2)
	carol := mk("carol", "carol", "CAROL@Example.test", user.RoleUser, 3)
	dave := mk("dave", "Dave\\Slash", "dave@mail.test", user.RoleOrganizer, 4)
	e.link(t, alice, user.ProviderDiscord)
	e.link(t, alice, user.ProviderGoogle)
	require.NoError(t, e.users.Suspend(context.Background(), carol.ID, userT0))

	// alice creates a group buy and an event, manages bob's group buy and carol's event;
	// bob lists himself as manager of his own event too (not counted).
	gbRepo := postgres.NewGroupBuyRepository(e.db)
	evRepo := postgres.NewEventRepository(e.db)
	require.NoError(t, gbRepo.Create(context.Background(), &groupbuy.GroupBuy{ExchangeRate: dec("0.23"), SourceCurrency: "JPY", ID: fixtures.ID("gb-a"), Title: "A", Status: groupbuy.GroupBuyStatusActive, CreatorID: alice.ID, CreatedAt: userT0}))
	require.NoError(t, gbRepo.Create(context.Background(), &groupbuy.GroupBuy{ExchangeRate: dec("0.23"), SourceCurrency: "JPY", ID: fixtures.ID("gb-b"), Title: "B", Status: groupbuy.GroupBuyStatusActive, CreatorID: bob.ID, ManagerIDs: []string{alice.ID}, CreatedAt: userT0}))
	require.NoError(t, evRepo.Create(context.Background(), &event.Event{ID: fixtures.ID("ev-a"), Title: "EA", CreatorID: alice.ID, StartTime: userT0, EndTime: userT0, CreatedAt: userT0}))
	require.NoError(t, evRepo.Create(context.Background(), &event.Event{ID: fixtures.ID("ev-c"), Title: "EC", CreatorID: carol.ID, ManagerIDs: []string{alice.ID, carol.ID}, StartTime: userT0, EndTime: userT0, CreatedAt: userT0}))

	names := func(us []*user.AdminUser) []string {
		out := []string{}
		for _, u := range us {
			out = append(out, u.User.ID)
		}
		return out
	}
	list := func(q service.ListUsersQuery) ([]string, int) {
		us, total, err := e.svc.ListUsers(ctx, q)
		require.NoError(t, err)
		return names(us), total
	}

	t.Run("everyone, oldest first, with counts and providers", func(t *testing.T) {
		us, total, err := e.svc.ListUsers(ctx, service.ListUsersQuery{})
		require.NoError(t, err)
		assert.Equal(t, 5, total)
		assert.Equal(t, []string{admin.ID, alice.ID, bob.ID, carol.ID, dave.ID}, names(us))
		a := us[1]
		assert.Equal(t, []user.Provider{user.ProviderDiscord, user.ProviderGoogle}, a.Providers)
		assert.Equal(t, 1, a.GroupBuysCreated)
		assert.Equal(t, 1, a.EventsCreated)
		assert.Equal(t, 2, a.ManagedCount, "managing bob's group buy and carol's event")
		assert.Equal(t, 1, us[2].GroupBuysCreated)
		assert.Equal(t, 0, us[2].ManagedCount)
		assert.Equal(t, 1, us[3].EventsCreated)
		assert.Equal(t, 0, us[3].ManagedCount, "carol manages her own event, which is not counted")
		assert.NotNil(t, us[3].User.SuspendedAt)
		assert.Empty(t, us[4].Providers)
	})

	t.Run("query matches display name or email, any case", func(t *testing.T) {
		got, total := list(service.ListUsersQuery{Query: "ALICE"})
		assert.Equal(t, []string{alice.ID}, got)
		assert.Equal(t, 1, total)
		got, _ = list(service.ListUsersQuery{Query: "example.test"})
		assert.Equal(t, []string{admin.ID, alice.ID, carol.ID}, got, "email match, case-insensitive")
		got, _ = list(service.ListUsersQuery{Query: "mail.test"})
		assert.Equal(t, []string{bob.ID, dave.ID}, got)
		got, _ = list(service.ListUsersQuery{Query: "  alice  "})
		assert.Equal(t, []string{alice.ID}, got, "surrounding spaces are ignored")
		got, total = list(service.ListUsersQuery{Query: "nobody-has-this"})
		assert.Empty(t, got)
		assert.Equal(t, 0, total)
	})

	t.Run("wildcards in the query are literal", func(t *testing.T) {
		got, _ := list(service.ListUsersQuery{Query: "%"})
		assert.Equal(t, []string{bob.ID}, got, "% matches only a real percent sign")
		got, _ = list(service.ListUsersQuery{Query: "_"})
		assert.Equal(t, []string{bob.ID}, got, "_ matches only a real underscore")
		got, _ = list(service.ListUsersQuery{Query: "\\"})
		assert.Equal(t, []string{dave.ID}, got, "a backslash matches only a real backslash")
		got, _ = list(service.ListUsersQuery{Query: "a%e"})
		assert.Empty(t, got)
	})

	t.Run("role filter and suspended_only", func(t *testing.T) {
		got, total := list(service.ListUsersQuery{Role: user.RoleOrganizer})
		assert.Equal(t, []string{alice.ID, dave.ID}, got)
		assert.Equal(t, 2, total)
		got, _ = list(service.ListUsersQuery{Role: user.RoleSysAdmin})
		assert.Equal(t, []string{admin.ID}, got)
		got, _ = list(service.ListUsersQuery{SuspendedOnly: true})
		assert.Equal(t, []string{carol.ID}, got)
		got, _ = list(service.ListUsersQuery{SuspendedOnly: true, Role: user.RoleOrganizer})
		assert.Empty(t, got)
		got, _ = list(service.ListUsersQuery{Role: user.RoleUser, Query: "bob"})
		assert.Equal(t, []string{bob.ID}, got, "filters combine")
	})

	t.Run("paging: total ignores limit and offset", func(t *testing.T) {
		got, total := list(service.ListUsersQuery{Limit: 2})
		assert.Equal(t, []string{admin.ID, alice.ID}, got)
		assert.Equal(t, 5, total)
		got, total = list(service.ListUsersQuery{Limit: 2, Offset: 2})
		assert.Equal(t, []string{bob.ID, carol.ID}, got)
		assert.Equal(t, 5, total)
		got, total = list(service.ListUsersQuery{Limit: 2, Offset: 4})
		assert.Equal(t, []string{dave.ID}, got)
		assert.Equal(t, 5, total)
		got, total = list(service.ListUsersQuery{Limit: 2, Offset: 99})
		assert.Empty(t, got)
		assert.Equal(t, 5, total, "total is still the matching count past the end")
	})

	t.Run("limit defaults to 50 and is capped at 200", func(t *testing.T) {
		for i := 0; i < 205; i++ {
			require.NoError(t, e.db.Exec(`INSERT INTO users (id, display_name, role, created_at) VALUES (?, ?, 'user', ?)`,
				fixtures.ID(fmt.Sprintf("bulk-%d", i)), fmt.Sprintf("bulk %03d", i), userT0).Error)
		}
		got, total := list(service.ListUsersQuery{Query: "bulk"})
		assert.Len(t, got, 50)
		assert.Equal(t, 205, total)
		got, _ = list(service.ListUsersQuery{Query: "bulk", Limit: 1000})
		assert.Len(t, got, 200)
		got, _ = list(service.ListUsersQuery{Query: "bulk", Limit: 200, Offset: 200})
		assert.Len(t, got, 5)
	})

	t.Run("negative paging is invalid", func(t *testing.T) {
		_, _, err := e.svc.ListUsers(ctx, service.ListUsersQuery{Limit: -1})
		assert.ErrorIs(t, err, service.ErrInvalidArgument)
		_, _, err = e.svc.ListUsers(ctx, service.ListUsersQuery{Offset: -1})
		assert.ErrorIs(t, err, service.ErrInvalidArgument)
		_, _, err = e.svc.ListUsers(ctx, service.ListUsersQuery{Role: user.Role("root")})
		assert.ErrorIs(t, err, service.ErrInvalidArgument)
	})
}
