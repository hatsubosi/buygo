package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/visibility"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

func ids[T any](items []T, id func(T) string) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, id(it))
	}
	return out
}

// HM-04, GB-25: the lists and the featured pick of the home page leave out a
// group buy only signed-in people can see, in every status, for any caller.
func TestRule_GB25_GroupBuyListsAndFeaturedLeaveOutSignedIn(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()
	creator := testid.ID("vis-gb-creator")
	seedUser(t, db, creator, "Creator", "c@example.com")
	now := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	soon, later := now.Add(24*time.Hour), now.Add(48*time.Hour)
	past := now.Add(-time.Hour)

	add := func(name string, status groupbuy.GroupBuyStatus, v visibility.Visibility, deadline *time.Time) string {
		gb := &groupbuy.GroupBuy{ExchangeRate: decimal.RequireFromString("0.23"), SourceCurrency: "JPY",
			ID: testid.ID(name), Title: name, CreatorID: creator, Status: status, Deadline: deadline, Visibility: v,
			CreatedAt: now, UpdatedAt: now}
		if status == groupbuy.GroupBuyStatusArchived {
			gb.ArchivedAt = &now
		}
		require.NoError(t, repo.Create(ctx, gb))
		return gb.ID
	}
	// The signed-in ones have the nearest deadline, so without the rule they would be featured first.
	add("open-signed-in", groupbuy.GroupBuyStatusActive, visibility.SignedIn, &soon)
	add("closed-signed-in", groupbuy.GroupBuyStatusEnded, visibility.SignedIn, nil)
	add("lapsed-signed-in", groupbuy.GroupBuyStatusActive, visibility.SignedIn, &past)
	add("draft-signed-in", groupbuy.GroupBuyStatusDraft, visibility.SignedIn, nil)
	add("archived-signed-in", groupbuy.GroupBuyStatusArchived, visibility.SignedIn, nil)

	list, total, err := repo.ListPublic(ctx, now, 10, 0)
	require.NoError(t, err)
	assert.Empty(t, list, "only signed-in group buys exist")
	assert.Zero(t, total)
	f, err := repo.GetFeatured(ctx, now)
	require.NoError(t, err)
	assert.Nil(t, f, "a signed-in group buy is never featured, even when it is the only open one")

	openID := add("open-everyone", groupbuy.GroupBuyStatusActive, visibility.Everyone, &later)
	closedID := add("closed-everyone", groupbuy.GroupBuyStatusEnded, visibility.Everyone, nil)
	unsetID := add("open-unset", groupbuy.GroupBuyStatusActive, visibility.Unspecified, nil)

	list, total, err = repo.ListPublic(ctx, now, 10, 0)
	require.NoError(t, err)
	assert.Equal(t, []string{openID, unsetID, closedID}, ids(list, func(g *groupbuy.GroupBuy) string { return g.ID }))
	assert.Equal(t, 3, total, "the total leaves them out too")
	for _, g := range list {
		assert.Equal(t, visibility.Everyone, g.Visibility, g.Title)
	}
	f, err = repo.GetFeatured(ctx, now)
	require.NoError(t, err)
	require.NotNil(t, f)
	assert.Equal(t, openID, f.ID, "the next candidate, not the nearer signed-in one")

	all, _, err := repo.ListAll(ctx, "", 20, 0)
	require.NoError(t, err)
	assert.Len(t, all, 8, "the sysadmin's list still holds every group buy")
	managed, _, err := repo.ListManaged(ctx, creator, true, 20, 0)
	require.NoError(t, err)
	assert.Len(t, managed, 8, "so does the managers' list")
}

// EV-07, HM-04: the same for events.
func TestRule_EV07_EventListsAndFeaturedLeaveOutSignedIn(t *testing.T) {
	db := pgtest.New(t)
	repo := NewEventRepository(db)
	ctx := context.Background()
	creator := testid.ID("vis-ev-creator")
	seedUser(t, db, creator, "Creator", "c@example.com")
	soon, later := evT0.Add(24*time.Hour), evT0.Add(48*time.Hour)

	add := func(name string, status lifecycle.Status, v visibility.Visibility, deadline *time.Time) string {
		ev := seedEvent(t, repo, name, creator, lifecycle.Draft, evT0)
		var archivedAt *time.Time
		if status == lifecycle.Archived {
			archivedAt = &evT0
		}
		require.NoError(t, db.Exec(`UPDATE events SET status = ?, visibility = ?, registration_deadline = ?, archived_at = ? WHERE id = ?`,
			status.Text(), string(v), deadline, archivedAt, ev.ID).Error)
		return ev.ID
	}
	add("open-signed-in", lifecycle.Open, visibility.SignedIn, &soon)
	add("closed-signed-in", lifecycle.Closed, visibility.SignedIn, nil)
	add("draft-signed-in", lifecycle.Draft, visibility.SignedIn, nil)
	add("archived-signed-in", lifecycle.Archived, visibility.SignedIn, nil)

	list, total, err := repo.ListPublic(ctx, evT0, 10, 0)
	require.NoError(t, err)
	assert.Empty(t, list)
	assert.Zero(t, total)
	f, err := repo.GetFeatured(ctx, evT0)
	require.NoError(t, err)
	assert.Nil(t, f, "a signed-in event is never featured, even when it is the only open one")

	openID := add("open-everyone", lifecycle.Open, visibility.Everyone, &later)
	closedID := add("closed-everyone", lifecycle.Closed, visibility.Everyone, nil)

	list, total, err = repo.ListPublic(ctx, evT0, 10, 0)
	require.NoError(t, err)
	assert.Equal(t, []string{openID, closedID}, ids(list, func(e *event.Event) string { return e.ID }))
	assert.Equal(t, 2, total)
	for _, e := range list {
		assert.Equal(t, visibility.Everyone, e.Visibility, e.Title)
	}
	f, err = repo.GetFeatured(ctx, evT0)
	require.NoError(t, err)
	require.NotNil(t, f)
	assert.Equal(t, openID, f.ID, "the next candidate, not the nearer signed-in one")

	all, _, err := repo.ListAll(ctx, "", 20, 0)
	require.NoError(t, err)
	assert.Len(t, all, 6)
}
