package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/announcement"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

func TestAnnouncementRepository(t *testing.T) {
	db := pgtest.New(t)
	ctx := context.Background()
	repo := NewAnnouncementRepository(db)
	t0 := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	admin := &user.User{ID: testid.ID("admin"), DisplayName: "Admin", Email: "admin@example.test", Role: user.RoleSysAdmin, CreatedAt: t0}
	require.NoError(t, NewUserRepository(db).Create(ctx, admin))

	end := t0.Add(2 * time.Hour)
	mk := func(name, title string, starts time.Time, ends *time.Time, pinned bool) *announcement.Announcement {
		return &announcement.Announcement{
			ID: testid.ID(name), Title: title, Body: "line1\nline2", Pinned: pinned, StartsAt: starts, EndsAt: ends,
			CreatedBy: admin.ID, CreatedAt: t0, UpdatedAt: t0,
		}
	}
	a := mk("a", "pinned", t0.Add(-time.Hour), nil, true)
	b := mk("b", "newer", t0.Add(-time.Minute), &end, false)
	c := mk("c", "older", t0.Add(-3*time.Hour), nil, false)
	d := mk("d", "future", t0.Add(time.Hour), nil, false)
	e := mk("e", "ended", t0.Add(-3*time.Hour), ptrTo(t0.Add(-time.Hour)), false)
	f := mk("f", "ends now", t0.Add(-3*time.Hour), ptrTo(t0), false)
	for _, x := range []*announcement.Announcement{c, d, a, e, b, f} {
		require.NoError(t, repo.Create(ctx, x))
	}

	t.Run("List keeps active rows, pinned first, then newest start, then id", func(t *testing.T) {
		got, total, err := repo.List(ctx, announcement.ListFilter{Now: t0, Limit: 10})
		require.NoError(t, err)
		assert.Equal(t, 3, total)
		require.Len(t, got, 3)
		assert.Equal(t, []string{"pinned", "newer", "older"}, []string{got[0].Title, got[1].Title, got[2].Title})
		assert.Equal(t, "line1\nline2", got[0].Body)
		assert.Nil(t, got[0].EndsAt)
		require.NotNil(t, got[1].EndsAt)
		assert.True(t, got[1].EndsAt.Equal(end))
	})
	t.Run("the time comes from the filter, not the database", func(t *testing.T) {
		got, _, err := repo.List(ctx, announcement.ListFilter{Now: t0.Add(90 * time.Minute), Limit: 10})
		require.NoError(t, err)
		assert.Equal(t, []string{"pinned", "future", "newer", "older"}, titlesOf(got))
		got, _, err = repo.List(ctx, announcement.ListFilter{Now: t0.Add(-10 * time.Hour), Limit: 10})
		require.NoError(t, err)
		assert.Empty(t, got)
	})
	t.Run("IncludeInactive returns everything in the same order", func(t *testing.T) {
		got, total, err := repo.List(ctx, announcement.ListFilter{Now: t0, IncludeInactive: true, Limit: 10})
		require.NoError(t, err)
		assert.Equal(t, 6, total)
		assert.Equal(t, "pinned", got[0].Title)
		assert.Equal(t, "future", got[1].Title)
		assert.Equal(t, "newer", got[2].Title)
	})
	t.Run("paging", func(t *testing.T) {
		got, total, err := repo.List(ctx, announcement.ListFilter{Now: t0, Limit: 1, Offset: 1})
		require.NoError(t, err)
		assert.Equal(t, 3, total)
		assert.Equal(t, []string{"newer"}, titlesOf(got))
	})
	t.Run("equal starts fall to the id", func(t *testing.T) {
		got, _, err := repo.List(ctx, announcement.ListFilter{Now: t0, IncludeInactive: true, Limit: 10})
		require.NoError(t, err)
		var tied []string
		for _, x := range got {
			if x.StartsAt.Equal(t0.Add(-3 * time.Hour)) {
				tied = append(tied, x.ID)
			}
		}
		require.Len(t, tied, 3)
		assert.IsIncreasing(t, tied)
	})
	t.Run("Update replaces the fields and keeps who and when it was created", func(t *testing.T) {
		upd := &announcement.Announcement{ID: c.ID, Title: "edited", Body: "", Pinned: true, StartsAt: t0.Add(-30 * time.Minute), UpdatedAt: t0.Add(time.Minute)}
		require.NoError(t, repo.Update(ctx, upd))
		assert.Equal(t, admin.ID, upd.CreatedBy, "the stored row is read back into the argument")
		assert.True(t, upd.CreatedAt.Equal(t0))
		got, _, err := repo.List(ctx, announcement.ListFilter{Now: t0, Limit: 10})
		require.NoError(t, err)
		assert.Equal(t, "edited", got[0].Title, "pinned, and starting later than the other pinned row")
	})
	t.Run("Update and Delete of an unknown id are NotFound", func(t *testing.T) {
		assert.ErrorIs(t, repo.Update(ctx, &announcement.Announcement{ID: testid.ID("none"), Title: "x", StartsAt: t0}), domainerr.ErrNotFound)
		assert.ErrorIs(t, repo.Delete(ctx, testid.ID("none")), domainerr.ErrNotFound)
	})
	t.Run("Delete removes the row", func(t *testing.T) {
		require.NoError(t, repo.Delete(ctx, a.ID))
		_, total, err := repo.List(ctx, announcement.ListFilter{Now: t0, IncludeInactive: true, Limit: 10})
		require.NoError(t, err)
		assert.Equal(t, 5, total)
	})
	t.Run("the table's CHECKs are the last line of defence", func(t *testing.T) {
		bad := mk("bad", "", t0, nil, false)
		assert.Error(t, repo.Create(ctx, bad), "empty title")
		bad = mk("bad2", "x", t0, ptrTo(t0), false)
		assert.Error(t, repo.Create(ctx, bad), "end not after start")
	})
}

func titlesOf(list []*announcement.Announcement) []string {
	out := make([]string, 0, len(list))
	for _, a := range list {
		out = append(out, a.Title)
	}
	return out
}
