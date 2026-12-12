package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/announcement"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

var announcementT0 = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

type announcementEnv struct {
	db    *gorm.DB
	clk   *clock.Fake
	svc   *service.AnnouncementService
	guest context.Context
	user  context.Context
	org   context.Context
	admin context.Context
}

func newAnnouncementEnv(t *testing.T) *announcementEnv {
	t.Helper()
	db := pgtest.New(t)
	clk := clock.New(announcementT0)
	return &announcementEnv{
		db: db, clk: clk,
		svc:   service.NewAnnouncementService(postgres.NewAnnouncementRepository(db), clk.Now),
		guest: context.Background(),
		user:  fixtures.AuthContext(fixtures.User(t, db, "member-1", user.RoleUser)),
		org:   fixtures.AuthContext(fixtures.User(t, db, "organizer-1", user.RoleOrganizer)),
		admin: fixtures.AuthContext(fixtures.User(t, db, "admin-1", user.RoleSysAdmin)),
	}
}

func validAnnouncement() service.AnnouncementInput {
	return service.AnnouncementInput{Title: "系統維護", Body: "週日凌晨維護\n請提早完成訂單", StartsAt: announcementT0.Add(-time.Hour)}
}

// titles lists the titles of a result, in order.
func titles(list []*announcement.Announcement) []string {
	out := make([]string, 0, len(list))
	for _, a := range list {
		out = append(out, a.Title)
	}
	return out
}

func TestRule_AN01_AnnouncementsWritableBySysadminOnly(t *testing.T) {
	e := newAnnouncementEnv(t)
	existing, err := e.svc.Create(e.admin, validAnnouncement())
	require.NoError(t, err)

	callers := []struct {
		name string
		ctx  context.Context
		want error // nil: allowed
	}{
		{"guest", e.guest, service.ErrUnauthorized},
		{"member", e.user, service.ErrPermissionDenied},
		{"organizer", e.org, service.ErrPermissionDenied},
		{"sysadmin", e.admin, nil},
		{"sysadmin with an access token", auth.NewContext(context.Background(), auth.Identity{UserID: fixtures.ID("admin-1"), Role: user.RoleSysAdmin, ViaToken: true}), service.ErrPermissionDenied},
	}
	for _, c := range callers {
		t.Run(c.name, func(t *testing.T) {
			created, err := e.svc.Create(c.ctx, service.AnnouncementInput{Title: "new by " + c.name, StartsAt: announcementT0})
			updated := validAnnouncement()
			updated.Title = "edited by " + c.name
			_, errU := e.svc.Update(c.ctx, existing.ID, updated)
			// Delete a row of its own so the denied cases leave `existing` for the next caller.
			victim, verr := e.svc.Create(e.admin, service.AnnouncementInput{Title: "victim of " + c.name, StartsAt: announcementT0})
			require.NoError(t, verr)
			errD := e.svc.Delete(c.ctx, victim.ID)

			if c.want == nil {
				assert.NoError(t, err)
				assert.NotNil(t, created)
				assert.NoError(t, errU)
				assert.NoError(t, errD)
				return
			}
			assert.ErrorIs(t, err, c.want, "create")
			assert.ErrorIs(t, errU, c.want, "update")
			assert.ErrorIs(t, errD, c.want, "delete")
			var n int64
			require.NoError(t, e.db.Raw(`SELECT count(*) FROM announcements WHERE id = ?`, victim.ID).Scan(&n).Error)
			assert.EqualValues(t, 1, n, "the denied delete removed nothing")
			var title string
			require.NoError(t, e.db.Raw(`SELECT title FROM announcements WHERE id = ?`, existing.ID).Scan(&title).Error)
			assert.NotEqual(t, updated.Title, title, "the denied update changed nothing")
			require.NoError(t, e.db.Raw(`SELECT count(*) FROM announcements WHERE title = ?`, "new by "+c.name).Scan(&n).Error)
			assert.Zero(t, n, "the denied create stored nothing")
		})
	}
}

func TestRule_AN02_ActiveAnnouncementsOrder(t *testing.T) {
	e := newAnnouncementEnv(t)
	now := announcementT0
	at := func(d time.Duration) time.Time { return now.Add(d) }
	end := func(d time.Duration) *time.Time { v := now.Add(d); return &v }
	create := func(in service.AnnouncementInput) *announcement.Announcement {
		a, err := e.svc.Create(e.admin, in)
		require.NoError(t, err, in.Title)
		return a
	}
	create(service.AnnouncementInput{Title: "not started", StartsAt: at(time.Hour)})
	create(service.AnnouncementInput{Title: "ended", StartsAt: at(-2 * time.Hour), EndsAt: end(-time.Hour)})
	create(service.AnnouncementInput{Title: "starts exactly now", StartsAt: now})
	create(service.AnnouncementInput{Title: "ends exactly now", StartsAt: at(-time.Hour), EndsAt: end(0)})
	create(service.AnnouncementInput{Title: "no end", StartsAt: at(-240 * time.Hour)})
	create(service.AnnouncementInput{Title: "pinned older", StartsAt: at(-720 * time.Hour), Pinned: true})
	create(service.AnnouncementInput{Title: "pinned newer", StartsAt: at(-480 * time.Hour), Pinned: true, EndsAt: end(time.Hour)})
	tieA := create(service.AnnouncementInput{Title: "same start A", StartsAt: at(-5 * time.Hour)})
	tieB := create(service.AnnouncementInput{Title: "same start B", StartsAt: at(-5 * time.Hour)})
	create(service.AnnouncementInput{Title: "pinned but not started", StartsAt: at(time.Minute), Pinned: true})

	tie := []string{tieA.Title, tieB.Title}
	if tieB.ID < tieA.ID {
		tie = []string{tieB.Title, tieA.Title}
	}
	wantActive := append(append([]string{"pinned newer", "pinned older", "starts exactly now"}, tie...), "no end")

	t.Run("a guest sees the active ones, pinned first then newest start", func(t *testing.T) {
		got, total, err := e.svc.List(e.guest, service.ListAnnouncementsQuery{})
		require.NoError(t, err)
		assert.Equal(t, wantActive, titles(got))
		assert.Equal(t, len(wantActive), total)
	})
	t.Run("include_inactive is ignored for a guest, a member, an organizer and a token", func(t *testing.T) {
		tokenAdmin := auth.NewContext(context.Background(), auth.Identity{UserID: fixtures.ID("admin-1"), Role: user.RoleSysAdmin, ViaToken: true})
		for name, ctx := range map[string]context.Context{"guest": e.guest, "member": e.user, "organizer": e.org, "token": tokenAdmin} {
			got, total, err := e.svc.List(ctx, service.ListAnnouncementsQuery{IncludeInactive: true})
			require.NoError(t, err, name)
			assert.Equal(t, wantActive, titles(got), name)
			assert.Equal(t, len(wantActive), total, name)
		}
	})
	t.Run("a sysadmin sees only the active ones unless asking for everything", func(t *testing.T) {
		got, _, err := e.svc.List(e.admin, service.ListAnnouncementsQuery{})
		require.NoError(t, err)
		assert.Equal(t, wantActive, titles(got))
	})
	t.Run("a sysadmin with include_inactive gets everything in the same order", func(t *testing.T) {
		got, total, err := e.svc.List(e.admin, service.ListAnnouncementsQuery{IncludeInactive: true})
		require.NoError(t, err)
		// Pinned first (newest start first), then the rest by start, newest first.
		want := append([]string{"pinned but not started", "pinned newer", "pinned older", "not started", "starts exactly now", "ends exactly now", "ended"}, append(append([]string{}, tie...), "no end")...)
		assert.Equal(t, want, titles(got))
		assert.Equal(t, 10, total)
	})
	t.Run("the clock decides: later, the boundary rows change state", func(t *testing.T) {
		e.clk.Advance(time.Hour) // "not started" starts now; "pinned newer" ends now; "pinned but not started" is on
		got, _, err := e.svc.List(e.guest, service.ListAnnouncementsQuery{})
		require.NoError(t, err)
		assert.Equal(t, append(append([]string{"pinned but not started", "pinned older", "not started", "starts exactly now"}, tie...), "no end"), titles(got))
	})
}

func TestAnnouncementService_Paging(t *testing.T) {
	e := newAnnouncementEnv(t)
	for i := 0; i < 5; i++ {
		in := service.AnnouncementInput{Title: string(rune('A' + i)), StartsAt: announcementT0.Add(-time.Duration(i+1) * time.Hour)}
		_, err := e.svc.Create(e.admin, in)
		require.NoError(t, err)
	}
	got, total, err := e.svc.List(e.guest, service.ListAnnouncementsQuery{Limit: 2, Offset: 1})
	require.NoError(t, err)
	assert.Equal(t, []string{"B", "C"}, titles(got))
	assert.Equal(t, 5, total, "total ignores the paging")

	got, _, err = e.svc.List(e.guest, service.ListAnnouncementsQuery{Offset: 4})
	require.NoError(t, err)
	assert.Equal(t, []string{"E"}, titles(got))
	got, _, err = e.svc.List(e.guest, service.ListAnnouncementsQuery{Offset: 50})
	require.NoError(t, err)
	assert.Empty(t, got)

	got, _, err = e.svc.List(e.guest, service.ListAnnouncementsQuery{})
	require.NoError(t, err)
	assert.Len(t, got, 5, "limit 0 means the default")

	_, _, err = e.svc.List(e.guest, service.ListAnnouncementsQuery{Limit: -1})
	assert.ErrorIs(t, err, service.ErrInvalidArgument)
	_, _, err = e.svc.List(e.guest, service.ListAnnouncementsQuery{Offset: -1})
	assert.ErrorIs(t, err, service.ErrInvalidArgument)
}

func TestAnnouncementService_Validation(t *testing.T) {
	e := newAnnouncementEnv(t)
	cjk := func(n int) string { return strings.Repeat("字", n) }
	start := announcementT0
	before := start.Add(-time.Minute)
	later := start.Add(time.Hour)

	cases := []struct {
		name    string
		mutate  func(in *service.AnnouncementInput)
		wantErr bool
	}{
		{"title of 100 Chinese characters is accepted", func(in *service.AnnouncementInput) { in.Title = cjk(100) }, false},
		{"title of 101 Chinese characters is rejected", func(in *service.AnnouncementInput) { in.Title = cjk(101) }, true},
		{"empty title is rejected", func(in *service.AnnouncementInput) { in.Title = "" }, true},
		{"whitespace-only title is rejected", func(in *service.AnnouncementInput) { in.Title = " \t　\n " }, true},
		{"100 characters plus surrounding spaces is accepted", func(in *service.AnnouncementInput) { in.Title = "  " + cjk(100) + "  " }, false},
		{"body of 5000 Chinese characters is accepted", func(in *service.AnnouncementInput) { in.Body = cjk(5000) }, false},
		{"body of 5001 Chinese characters is rejected", func(in *service.AnnouncementInput) { in.Body = cjk(5001) }, true},
		{"empty body is accepted", func(in *service.AnnouncementInput) { in.Body = "" }, false},
		{"missing start is rejected", func(in *service.AnnouncementInput) { in.StartsAt = time.Time{} }, true},
		{"end equal to start is rejected", func(in *service.AnnouncementInput) { in.EndsAt = &start }, true},
		{"end before start is rejected", func(in *service.AnnouncementInput) { in.EndsAt = &before }, true},
		{"end after start is accepted", func(in *service.AnnouncementInput) { in.EndsAt = &later }, false},
	}
	for _, c := range cases {
		t.Run("create: "+c.name, func(t *testing.T) {
			in := service.AnnouncementInput{Title: "t", StartsAt: start}
			c.mutate(&in)
			got, err := e.svc.Create(e.admin, in)
			if c.wantErr {
				assert.ErrorIs(t, err, service.ErrInvalidArgument)
				assert.Nil(t, got)
				return
			}
			require.NoError(t, err)
			assert.NotEmpty(t, got.ID)
		})
		t.Run("update: "+c.name, func(t *testing.T) {
			base, err := e.svc.Create(e.admin, service.AnnouncementInput{Title: "base", StartsAt: start})
			require.NoError(t, err)
			in := service.AnnouncementInput{Title: "t", StartsAt: start}
			c.mutate(&in)
			_, err = e.svc.Update(e.admin, base.ID, in)
			if c.wantErr {
				assert.ErrorIs(t, err, service.ErrInvalidArgument)
				return
			}
			require.NoError(t, err)
		})
	}

	t.Run("the title is stored trimmed and the body as given", func(t *testing.T) {
		body := "  第一行\n\n第三行  \n"
		got, err := e.svc.Create(e.admin, service.AnnouncementInput{Title: "  標題 \n", Body: body, StartsAt: start})
		require.NoError(t, err)
		assert.Equal(t, "標題", got.Title)
		assert.Equal(t, body, got.Body)
		var stored struct{ Title, Body string }
		require.NoError(t, e.db.Raw(`SELECT title, body FROM announcements WHERE id = ?`, got.ID).Scan(&stored).Error)
		assert.Equal(t, "標題", stored.Title)
		assert.Equal(t, body, stored.Body)
	})
	t.Run("the role is checked before the input: a member sending nothing is denied, not told it is invalid", func(t *testing.T) {
		_, err := e.svc.Create(e.user, service.AnnouncementInput{})
		assert.ErrorIs(t, err, service.ErrPermissionDenied)
	})
}

func TestAnnouncementService_CreateUpdateDelete(t *testing.T) {
	e := newAnnouncementEnv(t)
	endsAt := announcementT0.Add(48 * time.Hour)
	created, err := e.svc.Create(e.admin, service.AnnouncementInput{Title: "初版", Body: "內容", Pinned: true, StartsAt: announcementT0, EndsAt: &endsAt})
	require.NoError(t, err)
	assert.Equal(t, fixtures.ID("admin-1"), created.CreatedBy)
	assert.True(t, created.CreatedAt.Equal(announcementT0), "created_at comes from the injected clock")
	assert.True(t, created.UpdatedAt.Equal(announcementT0))
	assert.True(t, created.Pinned)
	require.NotNil(t, created.EndsAt)

	e.clk.Advance(time.Hour)
	updated, err := e.svc.Update(e.admin, created.ID, service.AnnouncementInput{Title: "二版", Body: "", StartsAt: announcementT0.Add(time.Minute)})
	require.NoError(t, err)
	assert.Equal(t, created.ID, updated.ID)
	assert.Equal(t, "二版", updated.Title)
	assert.False(t, updated.Pinned)
	assert.Nil(t, updated.EndsAt, "an update replaces every field, so an unset end clears it")
	assert.Equal(t, created.CreatedBy, updated.CreatedBy)
	assert.True(t, updated.CreatedAt.Equal(created.CreatedAt), "created_at stays")
	assert.True(t, updated.UpdatedAt.Equal(announcementT0.Add(time.Hour)), "updated_at comes from the clock")

	missing := fixtures.ID("no-such-announcement")
	_, err = e.svc.Update(e.admin, missing, validAnnouncement())
	assert.ErrorIs(t, err, service.ErrNotFound)
	assert.ErrorIs(t, e.svc.Delete(e.admin, missing), service.ErrNotFound)

	require.NoError(t, e.svc.Delete(e.admin, created.ID))
	assert.ErrorIs(t, e.svc.Delete(e.admin, created.ID), service.ErrNotFound, "deleted: gone")
	got, total, err := e.svc.List(e.admin, service.ListAnnouncementsQuery{IncludeInactive: true})
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Zero(t, total)
}
