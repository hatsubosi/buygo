package service_test

import (
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/service"
)

type post struct {
	Kind, ContextID, SubjectID string
	NotBefore, CreatedAt       time.Time
}

// posts reads the channel messages in the outbox, oldest first.
func posts(t *testing.T, db *gorm.DB) []post {
	t.Helper()
	var rows []post
	require.NoError(t, db.Raw(`SELECT kind, context_id, subject_id, not_before, created_at FROM notifications
		WHERE kind LIKE 'discord%' AND user_id IS NULL ORDER BY created_at, kind`).Scan(&rows).Error)
	return rows
}

func postKinds(t *testing.T, db *gorm.DB) []string {
	t.Helper()
	out := []string{}
	for _, p := range posts(t, db) {
		out = append(out, p.Kind)
	}
	return out
}

func forgetPosts(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Exec(`DELETE FROM notifications`).Error)
}

// closedMark is deadline_closed_posted_for of a row, zero for none.
func closedMark(t *testing.T, db *gorm.DB, table, id string) time.Time {
	t.Helper()
	var at sql.NullTime
	require.NoError(t, db.Raw(`SELECT deadline_closed_posted_for FROM `+table+` WHERE id = ?`, id).Row().Scan(&at))
	return at.Time.UTC()
}

// hooked is a shop with channels on and a webhook set; its group buy is open.
func hooked(t *testing.T) *shop {
	t.Helper()
	sh := newShop(t).channels()
	_, err := sh.svc.SetDiscordWebhook(sh.orgCtx, sh.gb.ID, hookURL)
	require.NoError(t, err)
	return sh
}

func (sh *shop) status(t *testing.T, to groupbuy.GroupBuyStatus, deadline *time.Time) {
	t.Helper()
	sh.clk.Advance(time.Second)
	_, err := sh.svc.UpdateGroupBuyStatus(sh.orgCtx, sh.gb.ID, to, deadline, false)
	require.NoError(t, err)
}

func TestRule_NT26_OpeningIsAnnounced(t *testing.T) {
	sh := hooked(t)
	sh.status(t, groupbuy.GroupBuyStatusDraft, nil)
	assert.Empty(t, posts(t, sh.db), "back to draft says nothing")

	sh.status(t, groupbuy.GroupBuyStatusActive, nil)
	got := posts(t, sh.db)
	require.Len(t, got, 1)
	now := sh.clk.Now()
	assert.Equal(t, "discord_opened", got[0].Kind)
	assert.Equal(t, sh.gb.ID, got[0].ContextID)
	assert.Equal(t, sh.gb.ID, got[0].SubjectID)
	assert.True(t, got[0].NotBefore.Equal(now.Add(10*time.Minute)) && got[0].CreatedAt.Equal(now), "%+v", got[0])

	// Closed and opened again, and an expired one given a new deadline.
	forgetPosts(t, sh.db)
	sh.status(t, groupbuy.GroupBuyStatusEnded, nil)
	forgetPosts(t, sh.db)
	soon := sh.clk.Now().Add(2 * time.Hour)
	sh.status(t, groupbuy.GroupBuyStatusActive, &soon)
	assert.Equal(t, []string{"discord_opened"}, postKinds(t, sh.db), "closed to open")
	forgetPosts(t, sh.db)
	sh.clk.Advance(3 * time.Hour)
	later := sh.clk.Now().Add(48 * time.Hour)
	sh.status(t, groupbuy.GroupBuyStatusActive, &later)
	assert.Equal(t, []string{"discord_opened"}, postKinds(t, sh.db), "expired to open")

	// No webhook, one that failed, or the feature off: nothing.
	for name, change := range map[string]string{
		"failed":  `UPDATE group_buys SET discord_webhook_failed_at = now() WHERE id = ?`,
		"no hook": `UPDATE group_buys SET discord_webhook_url = NULL, discord_webhook_failed_at = NULL WHERE id = ?`,
	} {
		sh.status(t, groupbuy.GroupBuyStatusEnded, nil)
		require.NoError(t, sh.db.Exec(change, sh.gb.ID).Error)
		forgetPosts(t, sh.db)
		sh.status(t, groupbuy.GroupBuyStatusActive, &later)
		assert.Empty(t, posts(t, sh.db), name)
	}
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET discord_webhook_url = ? WHERE id = ?`, hookURL, sh.gb.ID).Error)
	sh.status(t, groupbuy.GroupBuyStatusEnded, nil)
	forgetPosts(t, sh.db)
	sh.svc = service.NewGroupBuyService(postgres.NewGroupBuyRepository(sh.db), sh.clk.Now)
	sh.status(t, groupbuy.GroupBuyStatusActive, &later)
	assert.Empty(t, posts(t, sh.db), "switched off")
}

func TestRule_NT26_ClosingByHand(t *testing.T) {
	sh := hooked(t)
	sh.status(t, groupbuy.GroupBuyStatusEnded, nil)
	got := posts(t, sh.db)
	require.Len(t, got, 1)
	assert.Equal(t, "discord_closed", got[0].Kind)
	assert.True(t, got[0].NotBefore.Equal(sh.clk.Now()), "at once: %+v", got[0])
	assert.True(t, closedMark(t, sh.db, "group_buys", sh.gb.ID).IsZero(), "closing an open one marks nothing")

	// Restoring an archived one to closed says nothing.
	forgetPosts(t, sh.db)
	sh.status(t, groupbuy.GroupBuyStatusArchived, nil)
	sh.status(t, groupbuy.GroupBuyStatusEnded, nil)
	assert.Empty(t, posts(t, sh.db))

	// Expired, still stored open: once for that deadline.
	at := sh.clk.Now().Add(2 * time.Hour)
	sh.status(t, groupbuy.GroupBuyStatusActive, &at)
	forgetPosts(t, sh.db)
	sh.clk.Advance(3 * time.Hour)
	var updated time.Time
	require.NoError(t, sh.db.Raw(`SELECT updated_at FROM group_buys WHERE id = ?`, sh.gb.ID).Scan(&updated).Error)
	sh.status(t, groupbuy.GroupBuyStatusEnded, nil)
	assert.Equal(t, []string{"discord_closed"}, postKinds(t, sh.db))
	assert.True(t, closedMark(t, sh.db, "group_buys", sh.gb.ID).Equal(at))

	// The scan has said it already: closing by hand does not say it again.
	forgetPosts(t, sh.db)
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET status = 'open' WHERE id = ?`, sh.gb.ID).Error)
	sh.status(t, groupbuy.GroupBuyStatusEnded, nil)
	assert.Empty(t, posts(t, sh.db))
}

// "Closed" is news for a day after the deadline, by hand as by the scan.
func TestRule_NT26_ClosingByHandLongAfterSaysNothing(t *testing.T) {
	for name, c := range map[string]struct {
		after time.Duration
		want  []string
	}{
		"a day after": {24 * time.Hour, []string{"discord_closed"}},
		"later":       {24*time.Hour + time.Second, []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			sh := hooked(t)
			sh.deadlineIn(t, time.Hour)
			forgetPosts(t, sh.db)
			sh.clk.Advance(time.Hour + c.after - time.Second) // status() adds the second
			sh.status(t, groupbuy.GroupBuyStatusEnded, nil)
			assert.Equal(t, c.want, postKinds(t, sh.db))
		})
	}
}

func TestRule_NT26_ArrivalIsAnnouncedOnce(t *testing.T) {
	sh := hooked(t)
	_, ctx := sh.buyer(t)
	sh.save(t, ctx, sh.order(want(sh.s, 1), want(sh.m, 1)))
	sh.ordered(t)
	forgetPosts(t, sh.db)
	sh.advance(t, stUnordered, stOrdered, line(sh.s, 1), line(sh.m, 1))
	assert.Empty(t, posts(t, sh.db), "only arriving is news")
	sh.advance(t, stOrdered, stDomestic, line(sh.s, 1), line(sh.m, 1))
	assert.Equal(t, []string{"discord_arrived"}, postKinds(t, sh.db), "one message for the whole step")
}

func TestRule_NT26_EventAnnouncements(t *testing.T) {
	e := newEvEnv(t)
	e.events = service.NewEventService(postgres.NewEventRepository(e.db), e.clk.Now, service.WithEventDiscord())
	id := e.readyEvent(t)
	to := func(s lifecycle.Status, deadline *time.Time) {
		t.Helper()
		e.clk.Advance(time.Second)
		_, err := e.events.UpdateEventStatus(e.orgCtx, id, s, deadline, false)
		require.NoError(t, err)
	}
	to(lifecycle.Open, nil)
	assert.Empty(t, posts(t, e.db), "no webhook yet")
	to(lifecycle.Closed, nil)
	_, err := e.events.SetDiscordWebhook(e.orgCtx, id, hookURL)
	require.NoError(t, err)
	at := e.clk.Now().Add(2 * time.Hour)
	to(lifecycle.Open, &at)
	assert.Equal(t, []string{"discord_opened"}, postKinds(t, e.db))
	forgetPosts(t, e.db)
	e.clk.Advance(3 * time.Hour)
	to(lifecycle.Closed, nil)
	assert.Equal(t, []string{"discord_closed"}, postKinds(t, e.db))
	assert.True(t, closedMark(t, e.db, "events", id).Equal(at))

	later := e.clk.Now().Add(2 * time.Hour)
	to(lifecycle.Open, &later)
	forgetPosts(t, e.db)
	e.clk.Advance(27 * time.Hour)
	to(lifecycle.Closed, nil)
	assert.Empty(t, posts(t, e.db), "closed more than a day after the deadline")
}

// With channels off nothing is recorded for one, though an address is stored.
func TestRule_NT31_NothingRecordedWithChannelsOff(t *testing.T) {
	t.Run("an event's opening and closing", func(t *testing.T) {
		e := newEvEnv(t)
		id := e.readyEvent(t)
		require.NoError(t, e.db.Exec(`UPDATE events SET discord_webhook_url = ? WHERE id = ?`, hookURL, id).Error)
		for _, to := range []lifecycle.Status{lifecycle.Open, lifecycle.Closed} {
			_, err := e.events.UpdateEventStatus(e.orgCtx, id, to, nil, false)
			require.NoError(t, err)
		}
		assert.Empty(t, posts(t, e.db))
	})
	t.Run("arrival, with mail on", func(t *testing.T) {
		sh, _ := mailShop(t, 0)
		require.NoError(t, sh.db.Exec(`UPDATE group_buys SET discord_webhook_url = ? WHERE id = ?`, hookURL, sh.gb.ID).Error)
		_, ctx := sh.buyer(t)
		sh.save(t, ctx, sh.order(want(sh.s, 1)))
		sh.ordered(t)
		sh.advance(t, stUnordered, stOrdered, line(sh.s, 1))
		sh.advance(t, stOrdered, stDomestic, line(sh.s, 1))
		assert.Empty(t, posts(t, sh.db))
	})
}

// An event whose address stopped working records nothing more for it.
func TestRule_NT26_NothingForAFailedEventAddress(t *testing.T) {
	e := newEvEnv(t)
	e.events = service.NewEventService(postgres.NewEventRepository(e.db), e.clk.Now, service.WithEventDiscord())
	id := e.readyEvent(t)
	require.NoError(t, e.db.Exec(`UPDATE events SET discord_webhook_url = ?, discord_webhook_failed_at = now()
		WHERE id = ?`, hookURL, id).Error)
	_, err := e.events.UpdateEventStatus(e.orgCtx, id, lifecycle.Open, nil, false)
	require.NoError(t, err)
	assert.Empty(t, posts(t, e.db))
}
