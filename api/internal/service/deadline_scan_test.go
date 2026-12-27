package service_test

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func (sh *shop) scanner(messages bool) *service.DeadlineService {
	return service.NewDeadlineService(postgres.NewNotificationRepository(sh.db), sh.clk.Now, messages)
}

func scan(t *testing.T, s *service.DeadlineService) int {
	t.Helper()
	n, err := s.Scan(context.Background())
	require.NoError(t, err)
	return n
}

// deadlineIn moves the group buy's deadline to d from now.
func (sh *shop) deadlineIn(t *testing.T, d time.Duration) {
	t.Helper()
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET deadline = ? WHERE id = ?`, sh.clk.Now().Add(d), sh.gb.ID).Error)
}

func deadlineMarks(t *testing.T, db *gorm.DB, table, id string) (soon, closed time.Time, updated time.Time) {
	t.Helper()
	var a, b sql.NullTime
	require.NoError(t, db.Raw(`SELECT deadline_reminded_for, deadline_closed_posted_for, updated_at
		FROM `+table+` WHERE id = ?`, id).Row().Scan(&a, &b, &updated))
	return a.Time.UTC(), b.Time.UTC(), updated.UTC()
}

// quiet is a hooked shop with nothing in its outbox.
func quiet(t *testing.T) *shop {
	t.Helper()
	sh := hooked(t)
	forgetPosts(t, sh.db)
	return sh
}

func TestRule_NT28_SoonWindow(t *testing.T) {
	for name, c := range map[string]struct {
		in   time.Duration
		want []string
	}{
		"under an hour": {time.Hour - time.Second, []string{}},
		"an hour":       {time.Hour, []string{"discord_deadline_soon"}},
		"a day":         {24 * time.Hour, []string{"discord_deadline_soon"}},
		"over a day":    {24*time.Hour + time.Second, []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			sh := quiet(t)
			sh.deadlineIn(t, c.in)
			_, _, updated := deadlineMarks(t, sh.db, "group_buys", sh.gb.ID)
			assert.Equal(t, len(c.want), scan(t, sh.scanner(true)))
			assert.Equal(t, c.want, postKinds(t, sh.db))
			soon, closed, after := deadlineMarks(t, sh.db, "group_buys", sh.gb.ID)
			assert.Equal(t, len(c.want) == 1, soon.Equal(sh.clk.Now().Add(c.in)))
			assert.True(t, closed.IsZero())
			assert.Equal(t, updated, after, "nothing anyone edits has changed")
			for _, p := range posts(t, sh.db) {
				assert.Equal(t, sh.clk.Now().Add(10*time.Minute), p.NotBefore.UTC())
				assert.Equal(t, []string{sh.gb.ID, sh.gb.ID}, []string{p.ContextID, p.SubjectID})
			}
		})
	}
}

func TestRule_NT28_ClosedWindow(t *testing.T) {
	for name, c := range map[string]struct {
		in   time.Duration
		want []string
	}{
		"over a day ago": {-24*time.Hour - time.Second, []string{}},
		"a day ago":      {-24 * time.Hour, []string{"discord_closed"}},
		"now":            {0, []string{"discord_closed"}},
		"just ahead":     {time.Second, []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			sh := quiet(t)
			sh.deadlineIn(t, c.in)
			scan(t, sh.scanner(true))
			assert.Equal(t, c.want, postKinds(t, sh.db))
			_, closed, _ := deadlineMarks(t, sh.db, "group_buys", sh.gb.ID)
			assert.Equal(t, len(c.want) == 1, closed.Equal(sh.clk.Now().Add(c.in)))
			for _, p := range posts(t, sh.db) {
				assert.Equal(t, sh.clk.Now(), p.NotBefore.UTC())
			}
		})
	}
}

// The mark keeps one deadline from being told twice; another deadline is told
// again.
func TestRule_NT28_OncePerDeadline(t *testing.T) {
	for name, in := range map[string]time.Duration{"soon": 2 * time.Hour, "closed": -time.Minute} {
		t.Run(name, func(t *testing.T) {
			sh := quiet(t)
			sh.deadlineIn(t, in)
			s := sh.scanner(true)
			require.Equal(t, 1, scan(t, s))
			forgetPosts(t, sh.db)
			sh.clk.Advance(time.Minute)
			assert.Zero(t, scan(t, s))
			assert.Empty(t, posts(t, sh.db))
			sh.deadlineIn(t, in)
			assert.Equal(t, 1, scan(t, s))
			assert.Len(t, posts(t, sh.db), 1)
		})
	}
}

// soonRows counts the "closes soon" channel messages of the group buy.
func (sh *shop) soonRows(t *testing.T) int {
	t.Helper()
	n := 0
	for _, p := range posts(t, sh.db) {
		if p.Kind == "discord_deadline_soon" && p.SubjectID == sh.gb.ID {
			n++
		}
	}
	return n
}

func TestRule_NT28_ChannelRemindedOnceInADay(t *testing.T) {
	// first is a shop whose group buy has had one "closes soon" message.
	first := func(t *testing.T) (*shop, *service.DeadlineService) {
		t.Helper()
		sh := quiet(t)
		sh.deadlineIn(t, 2*time.Hour)
		s := sh.scanner(true)
		require.Equal(t, 1, scan(t, s))
		require.Equal(t, 1, sh.soonRows(t))
		return sh, s
	}
	finish := func(t *testing.T, sh *shop, outcome string) {
		t.Helper()
		require.NoError(t, sh.db.Exec(`UPDATE notifications SET done_at = ?, outcome = ?
			WHERE kind = 'discord_deadline_soon'`, sh.clk.Now(), outcome).Error)
	}
	// move waits, moves the deadline inside the window and scans: the new
	// deadline is marked whether or not a message is written.
	move := func(t *testing.T, sh *shop, s *service.DeadlineService, wait, in time.Duration) {
		t.Helper()
		sh.clk.Advance(wait)
		sh.deadlineIn(t, in)
		require.Equal(t, 1, scan(t, s))
		soon, _, _ := deadlineMarks(t, sh.db, "group_buys", sh.gb.ID)
		require.True(t, soon.Equal(sh.clk.Now().Add(in)))
	}

	t.Run("after a delivered one", func(t *testing.T) {
		sh, s := first(t)
		finish(t, sh, "sent")
		move(t, sh, s, time.Minute, 3*time.Hour)
		assert.Equal(t, 1, sh.soonRows(t))
		move(t, sh, s, 2*time.Hour, 3*time.Hour)
		assert.Equal(t, 1, sh.soonRows(t), "two hours later")
	})
	t.Run("while one is waiting", func(t *testing.T) {
		sh, s := first(t)
		move(t, sh, s, time.Minute, 3*time.Hour)
		assert.Equal(t, 1, sh.soonRows(t))
	})
	// A claimed row is outside the index of waiting rows, which would keep an
	// unclaimed one alone by itself.
	t.Run("while one is being sent", func(t *testing.T) {
		sh, s := first(t)
		require.NoError(t, sh.db.Exec(`UPDATE notifications SET claimed_at = ?
			WHERE kind = 'discord_deadline_soon'`, sh.clk.Now()).Error)
		move(t, sh, s, time.Minute, 3*time.Hour)
		assert.Equal(t, 1, sh.soonRows(t))
	})
	for _, outcome := range []string{"skipped", "gave_up"} {
		t.Run("after one that was "+outcome, func(t *testing.T) {
			sh, s := first(t)
			finish(t, sh, outcome)
			move(t, sh, s, time.Minute, 3*time.Hour)
			assert.Equal(t, 2, sh.soonRows(t))
		})
	}
	t.Run("a day later", func(t *testing.T) {
		sh, s := first(t)
		finish(t, sh, "sent")
		move(t, sh, s, 24*time.Hour-time.Second, 3*time.Hour)
		assert.Equal(t, 1, sh.soonRows(t))
		move(t, sh, s, time.Second, 4*time.Hour)
		assert.Equal(t, 2, sh.soonRows(t))
	})
	// The query for an earlier message has subject_id = the scanned one's id.
	t.Run("another one's message does not count", func(t *testing.T) {
		sh, s := first(t)
		finish(t, sh, "sent")
		require.NoError(t, sh.db.Exec(`UPDATE notifications SET subject_id = gen_random_uuid()
			WHERE kind = 'discord_deadline_soon'`).Error)
		require.Zero(t, sh.soonRows(t))
		move(t, sh, s, time.Minute, 3*time.Hour)
		assert.Equal(t, 1, sh.soonRows(t))
	})
	t.Run("closed is told for each deadline", func(t *testing.T) {
		sh, s := first(t)
		finish(t, sh, "sent")
		for i := range 2 {
			sh.clk.Advance(time.Minute)
			sh.deadlineIn(t, -time.Minute)
			require.Equal(t, 1, scan(t, s))
			assert.Len(t, posts(t, sh.db), 2+i)
			require.NoError(t, sh.db.Exec(`UPDATE notifications SET done_at = ?, outcome = 'sent'
				WHERE done_at IS NULL`, sh.clk.Now()).Error)
		}
		assert.Equal(t, []string{"discord_deadline_soon", "discord_closed", "discord_closed"}, postKinds(t, sh.db))
	})
}

// Who has just heard that it opened is not told in the same hour that it
// closes soon.
func TestRule_NT28_NoSoonRightAfterOpened(t *testing.T) {
	sh := hooked(t) // setting the webhook records nothing
	sh.status(t, groupbuy.GroupBuyStatusDraft, nil)
	sh.status(t, groupbuy.GroupBuyStatusActive, nil)
	require.Equal(t, []string{"discord_opened"}, postKinds(t, sh.db))
	sh.clk.Advance(59 * time.Minute)
	sh.deadlineIn(t, 2*time.Hour)
	assert.Equal(t, 1, scan(t, sh.scanner(true)), "marked all the same")
	assert.Equal(t, []string{"discord_opened"}, postKinds(t, sh.db))

	sh.clk.Advance(2 * time.Minute)
	sh.deadlineIn(t, 2*time.Hour)
	scan(t, sh.scanner(true))
	assert.Equal(t, []string{"discord_opened", "discord_deadline_soon"}, postKinds(t, sh.db))
}

func TestRule_NT28_OnlyWhatIsOpen(t *testing.T) {
	for name, sql := range map[string]string{
		"draft":    `UPDATE group_buys SET status = 'draft' WHERE id = ?`,
		"closed":   `UPDATE group_buys SET status = 'closed' WHERE id = ?`,
		"archived": `UPDATE group_buys SET status = 'archived', archived_at = now() WHERE id = ?`,
	} {
		for _, in := range []time.Duration{2 * time.Hour, -time.Hour} {
			t.Run(name, func(t *testing.T) {
				sh := quiet(t)
				sh.deadlineIn(t, in)
				require.NoError(t, sh.db.Exec(sql, sh.gb.ID).Error)
				assert.Zero(t, scan(t, sh.scanner(true)))
				assert.Empty(t, posts(t, sh.db))
			})
		}
	}
}

// With channel messages off a passed deadline is left alone and no message
// is recorded.
func TestRule_NT28_MessagesOff(t *testing.T) {
	sh := quiet(t)
	sh.deadlineIn(t, -time.Minute)
	assert.Zero(t, scan(t, sh.scanner(false)))
	sh.deadlineIn(t, 2*time.Hour)
	assert.Equal(t, 1, scan(t, sh.scanner(false)), "the reminder has its mark")
	assert.Empty(t, posts(t, sh.db))
}

func TestRule_NT28_Event(t *testing.T) {
	e := newRegEnv(t, nil)
	require.NoError(t, e.db.Exec(`UPDATE events SET discord_webhook_url = ? WHERE id = ?`, hookURL, e.evID).Error)
	s := service.NewDeadlineService(postgres.NewNotificationRepository(e.db), e.clk.Now, true)
	in := func(d time.Duration) {
		require.NoError(t, e.db.Exec(`UPDATE events SET registration_deadline = ? WHERE id = ?`, e.clk.Now().Add(d), e.evID).Error)
		require.NoError(t, e.db.Exec(`DELETE FROM notifications`).Error)
	}
	in(2 * time.Hour)
	assert.Equal(t, 1, scan(t, s))
	assert.Equal(t, []string{"discord_deadline_soon"}, postKinds(t, e.db))
	in(-time.Hour)
	assert.Equal(t, 1, scan(t, s))
	assert.Equal(t, []string{"discord_closed"}, postKinds(t, e.db))
	soon, closed, _ := deadlineMarks(t, e.db, "events", e.evID)
	assert.False(t, soon.IsZero())
	assert.Equal(t, e.clk.Now().Add(-time.Hour), closed)
}

func TestRule_NT28_ScansAtOnce(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := quiet(t)
	sh.deadlineIn(t, -time.Minute)
	s := sh.scanner(true)
	var wg sync.WaitGroup
	marked := make([]int, 8)
	for i := range marked {
		wg.Go(func() { marked[i] = scan(t, s) })
	}
	wg.Wait()
	sum := 0
	for _, n := range marked {
		sum += n
	}
	assert.Equal(t, 1, sum)
	assert.Len(t, posts(t, sh.db), 1)
}

// A row somebody is writing is left for the next minute, without waiting.
func TestRule_NT28_SkipsALockedRow(t *testing.T) {
	sh := quiet(t)
	sh.deadlineIn(t, -time.Minute)
	s := sh.scanner(true)
	require.NoError(t, sh.db.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, tx.Exec(`SELECT 1 FROM group_buys WHERE id = ? FOR UPDATE`, sh.gb.ID).Error)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		n, err := s.Scan(ctx)
		require.NoError(t, err)
		assert.Zero(t, n)
		return nil
	}))
	assert.Equal(t, 1, scan(t, s))
}

// The scan and the writes of the same group buy never deadlock.
func TestRule_NT28_NoDeadlockWithWrites(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := quiet(t)
	_, id := sh.buyerOrder(t, want(sh.s, 1))
	sh.ordered(t)
	require.NotEmpty(t, id)
	s := sh.scanner(true)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			scan(t, s)
		}
	})
	for i := range 200 {
		require.NoError(t, sh.db.Exec(`UPDATE group_buys SET deadline = ?, deadline_reminded_for = NULL,
			deadline_closed_posted_for = NULL WHERE id = ?`, sh.clk.Now().Add(time.Duration(i%2*3-1)*time.Hour), sh.gb.ID).Error)
		require.NoError(t, sh.db.Exec(`DELETE FROM notifications`).Error)
		require.NoError(t, sh.db.Exec(`UPDATE order_items SET status = 'unordered'`).Error)
		later := sh.clk.Now().Add(3 * time.Hour)
		var both sync.WaitGroup
		both.Go(func() {
			_, err := sh.svc.UpdateGroupBuyStatus(sh.orgCtx, sh.gb.ID, groupbuy.GroupBuyStatusEnded, nil, false)
			assert.NoError(t, err)
		})
		both.Go(func() {
			_, err := sh.svc.AddOrderAdjustment(sh.orgCtx, id, "x", 1)
			assert.NoError(t, err)
		})
		both.Go(func() {
			// Refused for what the status change has made of it, or saved.
			_, _, err := sh.svc.UpdateGroupBuy(sh.orgCtx, sh.gb.ID, shopSettings())
			if err != nil && !errors.Is(err, service.ErrFailedPrecondition) && !errors.Is(err, service.ErrInvalidArgument) {
				assert.NoError(t, err)
			}
		})
		both.Go(func() {
			_, err := sh.svc.AdvanceStatus(sh.orgCtx, sh.advanceInput(stUnordered, stDomestic, line(sh.s, 1)))
			assert.NoError(t, err)
		})
		both.Wait()
		_, err := sh.svc.UpdateGroupBuyStatus(sh.orgCtx, sh.gb.ID, groupbuy.GroupBuyStatusActive, &later, false)
		require.NoError(t, err)
	}
	close(stop)
	wg.Wait()
}

// The same edges as a group buy's.
func TestRule_NT28_EventWindows(t *testing.T) {
	for name, c := range map[string]struct {
		in   time.Duration
		want []string
	}{
		"under an hour":   {time.Hour - time.Second, []string{}},
		"an hour":         {time.Hour, []string{"discord_deadline_soon"}},
		"a day":           {24 * time.Hour, []string{"discord_deadline_soon"}},
		"over a day":      {24*time.Hour + time.Second, []string{}},
		"passed a day":    {-24 * time.Hour, []string{"discord_closed"}},
		"passed long ago": {-24*time.Hour - time.Second, []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			e := newRegEnv(t, nil)
			require.NoError(t, e.db.Exec(`UPDATE events SET discord_webhook_url = ?, registration_deadline = ? WHERE id = ?`,
				hookURL, e.clk.Now().Add(c.in), e.evID).Error)
			require.NoError(t, e.db.Exec(`DELETE FROM notifications`).Error)
			s := service.NewDeadlineService(postgres.NewNotificationRepository(e.db), e.clk.Now, true)
			assert.Equal(t, len(c.want), scan(t, s))
			assert.Equal(t, c.want, postKinds(t, e.db))
		})
	}
}
