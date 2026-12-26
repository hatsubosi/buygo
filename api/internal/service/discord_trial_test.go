package service_test

import (
	"bytes"
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/memory"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// trialPoster records what a test send posts and answers with err.
type trialPoster struct {
	mu       sync.Mutex
	webhooks []string
	contents []string
	err      error
	during   func()
}

func (p *trialPoster) Post(_ context.Context, webhook, content string) error {
	p.mu.Lock()
	p.webhooks, p.contents = append(p.webhooks, webhook), append(p.contents, content)
	p.mu.Unlock()
	if p.during != nil {
		p.during()
	}
	return p.err
}

// trialShop is a shop with channels on, a stored webhook and a stand-in poster.
func trialShop(t *testing.T) (*shop, *trialPoster) {
	t.Helper()
	sh := newShop(t)
	p := &trialPoster{}
	channel, err := service.NewChannelService(postgres.NewNotificationRepository(sh.db), p,
		memory.NewRateLimiter(0.1, 1, sh.clk.Now), sh.clk.Now, "https://buygo.example")
	require.NoError(t, err)
	sh.svc = service.NewGroupBuyService(postgres.NewGroupBuyRepository(sh.db), sh.clk.Now, service.WithDiscord(channel))
	_, err = sh.svc.SetDiscordWebhook(sh.orgCtx, sh.gb.ID, hookURL)
	require.NoError(t, err)
	return sh, p
}

// trialEvent is the same for an event.
func trialEvent(t *testing.T) (*evEnv, *trialPoster, string) {
	t.Helper()
	e := newEvEnv(t)
	p := &trialPoster{}
	channel, err := service.NewChannelService(postgres.NewNotificationRepository(e.db), p,
		memory.NewRateLimiter(0.1, 1, e.clk.Now), e.clk.Now, "https://buygo.example")
	require.NoError(t, err)
	e.events = service.NewEventService(postgres.NewEventRepository(e.db), e.clk.Now, service.WithEventDiscord(channel))
	id := e.readyEvent(t)
	_, err = e.events.SetDiscordWebhook(e.orgCtx, id, hookURL)
	require.NoError(t, err)
	return e, p, id
}

func TestRule_NT32_WhoMaySend(t *testing.T) {
	sh, p := trialShop(t)
	_, buyerCtx := sh.buyer(t)
	sh.save(t, buyerCtx, sh.order(want(sh.s, 1)))
	ctxs := sh.managerContexts(t)
	ctxs["buyer"] = buyerCtx
	for _, who := range []string{"creator", "manager", "sysadmin"} {
		t.Run(who, func(t *testing.T) {
			sh.clk.Advance(10 * time.Second)
			v, err := sh.svc.SendDiscordTest(ctxs[who], sh.gb.ID)
			require.NoError(t, err)
			assert.True(t, v.DiscordEnabled && v.GroupBuy.DiscordSet)
			assert.False(t, v.GroupBuy.DiscordFailed)
			assert.NotContains(t, jsonText(t, v), hookToken)
		})
	}
	assert.Equal(t, []string{hookURL, hookURL, hookURL}, p.webhooks)
	sh.clk.Advance(10 * time.Second)
	for _, who := range []string{"token", "buyer"} {
		t.Run(who, func(t *testing.T) {
			_, err := sh.svc.SendDiscordTest(ctxs[who], sh.gb.ID)
			assert.ErrorIs(t, err, service.ErrPermissionDenied)
		})
	}
	t.Run("invisible", func(t *testing.T) {
		require.NoError(t, sh.db.Exec(`UPDATE group_buys SET status = 'draft' WHERE id = ?`, sh.gb.ID).Error)
		stranger := fixtures.AuthContext(fixtures.User(t, sh.db, "trial-stranger", user.RoleUser))
		_, err := sh.svc.SendDiscordTest(stranger, sh.gb.ID)
		assert.ErrorIs(t, err, service.ErrNotFound)
	})
	assert.Len(t, p.contents, 3)
}

func TestRule_NT32_Refusals(t *testing.T) {
	const failedText = "發不出去，請重新貼上網址（不支援論壇頻道）"
	refused := func(t *testing.T, sh *shop, p *trialPoster, text string) {
		t.Helper()
		_, err := sh.svc.SendDiscordTest(sh.orgCtx, sh.gb.ID)
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		assert.ErrorContains(t, err, text)
		assert.Empty(t, p.contents)
	}
	t.Run("archived", func(t *testing.T) {
		sh, p := trialShop(t)
		require.NoError(t, sh.db.Exec(`UPDATE group_buys SET status = 'archived', archived_at = now() WHERE id = ?`, sh.gb.ID).Error)
		refused(t, sh, p, "團購已封存，請先還原成已截止")
	})
	t.Run("channels off", func(t *testing.T) {
		sh, p := trialShop(t)
		sh.svc = service.NewGroupBuyService(postgres.NewGroupBuyRepository(sh.db), sh.clk.Now)
		refused(t, sh, p, "這個網站沒有開啟 Discord 頻道通知")
	})
	t.Run("not set", func(t *testing.T) {
		sh, p := trialShop(t)
		_, err := sh.svc.SetDiscordWebhook(sh.orgCtx, sh.gb.ID, "")
		require.NoError(t, err)
		refused(t, sh, p, "還沒設定 Discord 頻道")
	})
	t.Run("marked failed", func(t *testing.T) {
		sh, p := trialShop(t)
		require.NoError(t, sh.db.Exec(`UPDATE group_buys SET discord_webhook_failed_at = now() WHERE id = ?`, sh.gb.ID).Error)
		refused(t, sh, p, failedText)
		_, failed := storedHook(t, sh, "group_buys", sh.gb.ID)
		assert.True(t, failed)
	})
}

func TestRule_NT32_Cooldown(t *testing.T) {
	sh, p := trialShop(t)
	// A call refused for permission takes no token.
	stranger := fixtures.AuthContext(fixtures.User(t, sh.db, "trial-stranger", user.RoleUser))
	_, err := sh.svc.SendDiscordTest(stranger, sh.gb.ID)
	require.ErrorIs(t, err, service.ErrPermissionDenied)

	_, err = sh.svc.SendDiscordTest(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	sh.clk.Advance(9 * time.Second)
	_, err = sh.svc.SendDiscordTest(sh.orgCtx, sh.gb.ID)
	require.ErrorIs(t, err, service.ErrResourceExhausted)
	assert.ErrorContains(t, err, "剛試發過，請過幾秒再試")
	assert.Len(t, p.contents, 1)
	sh.clk.Advance(time.Second)
	_, err = sh.svc.SendDiscordTest(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	assert.Len(t, p.contents, 2)
}

// A test refused for what is stored takes no token.
func TestRule_NT32_CooldownCountsNoRefusal(t *testing.T) {
	t.Run("nothing stored", func(t *testing.T) {
		sh, p := trialShop(t)
		_, err := sh.svc.SetDiscordWebhook(sh.orgCtx, sh.gb.ID, "")
		require.NoError(t, err)
		_, err = sh.svc.SendDiscordTest(sh.orgCtx, sh.gb.ID)
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		_, err = sh.svc.SetDiscordWebhook(sh.orgCtx, sh.gb.ID, hookURL)
		require.NoError(t, err)
		_, err = sh.svc.SendDiscordTest(sh.orgCtx, sh.gb.ID)
		require.NoError(t, err)
		assert.Len(t, p.contents, 1)
	})
	t.Run("marked failed", func(t *testing.T) {
		sh, p := trialShop(t)
		p.err = &notify.PostError{Failure: notify.PostRefused, Status: 404, Cause: "status 404"}
		_, err := sh.svc.SendDiscordTest(sh.orgCtx, sh.gb.ID)
		require.NoError(t, err)
		p.err = nil
		sh.clk.Advance(11 * time.Second)
		_, err = sh.svc.SendDiscordTest(sh.orgCtx, sh.gb.ID)
		require.ErrorIs(t, err, service.ErrFailedPrecondition)
		_, err = sh.svc.SetDiscordWebhook(sh.orgCtx, sh.gb.ID, hookURL)
		require.NoError(t, err)
		_, err = sh.svc.SendDiscordTest(sh.orgCtx, sh.gb.ID)
		require.NoError(t, err)
		assert.Len(t, p.contents, 2)
	})
}

// A failed test's log line has the id and not the address.
func TestRule_NT32_NoAddressInLogs(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	for name, failure := range map[string]notify.PostFailure{
		"refused": notify.PostRefused, "not answering": notify.PostUnavailable,
	} {
		t.Run(name, func(t *testing.T) {
			sh, p := trialShop(t)
			p.err = &notify.PostError{Failure: failure, Status: 404, Cause: "status 404"}
			logs.Reset()
			_, _ = sh.svc.SendDiscordTest(sh.orgCtx, sh.gb.ID)
			assert.Contains(t, logs.String(), sh.gb.ID)
			assert.NotContains(t, logs.String(), hookURL)
			assert.NotContains(t, logs.String(), hookToken)
		})
	}
}

// Channels on and nothing to send through: refused as with channels off.
func TestRule_NT32_NoTester(t *testing.T) {
	refused := func(t *testing.T, send func() error) {
		t.Helper()
		assert.NotPanics(t, func() {
			err := send()
			assert.ErrorIs(t, err, service.ErrFailedPrecondition)
			assert.ErrorContains(t, err, "這個網站沒有開啟 Discord 頻道通知")
		})
	}
	t.Run("group buy", func(t *testing.T) {
		sh, _ := trialShop(t)
		sh.svc = service.NewGroupBuyService(postgres.NewGroupBuyRepository(sh.db), sh.clk.Now, service.WithDiscord())
		refused(t, func() error {
			_, err := sh.svc.SendDiscordTest(sh.orgCtx, sh.gb.ID)
			return err
		})
	})
	t.Run("event", func(t *testing.T) {
		e, _, id := trialEvent(t)
		e.events = service.NewEventService(postgres.NewEventRepository(e.db), e.clk.Now, service.WithEventDiscord())
		refused(t, func() error {
			_, err := e.events.SendDiscordTest(e.orgCtx, id)
			return err
		})
	})
}

func TestRule_NT32_Message(t *testing.T) {
	t.Run("group buy", func(t *testing.T) {
		sh, p := trialShop(t)
		require.NoError(t, sh.db.Exec(`UPDATE group_buys SET title = '零食*團*' WHERE id = ?`, sh.gb.ID).Error)
		_, err := sh.svc.SendDiscordTest(sh.orgCtx, sh.gb.ID)
		require.NoError(t, err)
		assert.Equal(t, []string{"試發，這個團購的訊息會發到這個頻道：零食\\*團\\*\nhttps://buygo.example/g/" + sh.gb.ID}, p.contents)
	})
	t.Run("event", func(t *testing.T) {
		e, p, id := trialEvent(t)
		require.NoError(t, e.db.Exec(`UPDATE events SET title = '春季*講座' WHERE id = ?`, id).Error)
		v, err := e.events.SendDiscordTest(e.orgCtx, id)
		require.NoError(t, err)
		assert.True(t, v.DiscordEnabled && v.Event.DiscordSet)
		assert.False(t, v.Event.DiscordFailed)
		assert.Equal(t, []string{"試發，這個活動的訊息會發到這個頻道：春季\\*講座\nhttps://buygo.example/e/" + id}, p.contents)
	})
}

func TestRule_NT32_ArchivedEvent(t *testing.T) {
	e, p, id := trialEvent(t)
	require.NoError(t, e.db.Exec(`UPDATE events SET status = 'archived', archived_at = now() WHERE id = ?`, id).Error)
	_, err := e.events.SendDiscordTest(e.orgCtx, id)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.ErrorContains(t, err, "活動已封存，請先還原成已截止")
	assert.Empty(t, p.contents)
}

func TestRule_NT32_RefusedByDiscord(t *testing.T) {
	sh, p := trialShop(t)
	p.err = &notify.PostError{Failure: notify.PostRefused, Status: 404, Cause: "status 404"}
	v, err := sh.svc.SendDiscordTest(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	assert.True(t, v.GroupBuy.DiscordFailed)
	_, failed := storedHook(t, sh, "group_buys", sh.gb.ID)
	assert.True(t, failed)
	sh.clk.Advance(10 * time.Second)
	_, err = sh.svc.SendDiscordTest(sh.orgCtx, sh.gb.ID)
	assert.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Len(t, p.contents, 1)
}

func TestRule_NT32_RefusalOfAReplacedAddressMarksNothing(t *testing.T) {
	sh, p := trialShop(t)
	p.err = &notify.PostError{Failure: notify.PostRefused, Status: 404, Cause: "status 404"}
	p.during = func() {
		require.NoError(t, sh.db.Exec(`UPDATE group_buys SET discord_webhook_url = ? WHERE id = ?`, hookURL+"new", sh.gb.ID).Error)
	}
	_, err := sh.svc.SendDiscordTest(sh.orgCtx, sh.gb.ID)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.ErrorContains(t, err, "網址剛換過，請再試發一次")
	url, failed := storedHook(t, sh, "group_buys", sh.gb.ID)
	assert.Equal(t, hookURL+"new", url)
	assert.False(t, failed)
}

func TestRule_NT32_DiscordNotAnswering(t *testing.T) {
	for name, postErr := range map[string]error{
		"later":       &notify.PostError{Failure: notify.PostLater, Status: 429, Cause: "status 429"},
		"unavailable": &notify.PostError{Failure: notify.PostUnavailable, Status: 500, Cause: "status 500"},
		"other error": context.DeadlineExceeded,
	} {
		t.Run(name, func(t *testing.T) {
			sh, p := trialShop(t)
			p.err = postErr
			_, err := sh.svc.SendDiscordTest(sh.orgCtx, sh.gb.ID)
			require.ErrorIs(t, err, service.ErrUnavailable)
			assert.ErrorContains(t, err, "Discord 現在沒有回應，請稍後再試")
			assert.NotContains(t, err.Error(), hookToken)
			url, failed := storedHook(t, sh, "group_buys", sh.gb.ID)
			assert.Equal(t, hookURL, url)
			assert.False(t, failed)
		})
	}
}

func TestRule_NT32_WritesNoNotification(t *testing.T) {
	sh, p := trialShop(t)
	_, err := sh.svc.SendDiscordTest(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	sh.clk.Advance(10 * time.Second)
	p.err = &notify.PostError{Failure: notify.PostRefused, Status: 404, Cause: "status 404"}
	_, err = sh.svc.SendDiscordTest(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	var rows int64
	require.NoError(t, sh.db.Raw(`SELECT count(*) FROM notifications`).Scan(&rows).Error)
	assert.Zero(t, rows)
}

// The row can be written while the message is on its way.
func TestRule_NT32_NoLockWhilePosting(t *testing.T) {
	sh, p := trialShop(t)
	p.during = func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		assert.NoError(t, sh.db.WithContext(ctx).Exec(`UPDATE group_buys SET title = title WHERE id = ?`, sh.gb.ID).Error)
	}
	_, err := sh.svc.SendDiscordTest(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	assert.Len(t, p.contents, 1)
}

// AZ-01: a test goes to the channel of what the caller runs, and nobody else
// reaches it.
func TestRule_AZ01_GroupBuyDiscordTest(t *testing.T) {
	sh, p := trialShop(t)
	other := newShopIn(t, sh.db, "other")
	_, buyerCtx := sh.buyer(t)
	sh.save(t, buyerCtx, sh.order(want(sh.s, 1)))
	for _, c := range []struct {
		name string
		ctx  context.Context
		id   string
		want error
	}{
		{"a buyer", buyerCtx, sh.gb.ID, service.ErrPermissionDenied},
		{"another group buy's organizer", other.orgCtx, sh.gb.ID, service.ErrPermissionDenied},
		{"not signed in", context.Background(), sh.gb.ID, service.ErrUnauthorized},
		{"a missing group buy", sh.orgCtx, testid.ID("no-such-gb"), service.ErrNotFound},
	} {
		_, err := sh.svc.SendDiscordTest(c.ctx, c.id)
		assert.ErrorIs(t, err, c.want, c.name)
	}
	assert.Empty(t, p.contents)
	url, failed := storedHook(t, sh, "group_buys", sh.gb.ID)
	assert.Equal(t, hookURL, url)
	assert.False(t, failed)
}

func TestRule_AZ01_EventDiscordTest(t *testing.T) {
	e, p, id := trialEvent(t)
	e.putEvent(t, id, lifecycle.Open, nil)
	other := fixtures.User(t, e.db, "another-organizer", user.RoleOrganizer)
	theirs, err := e.events.CreateEvent(fixtures.AuthContext(other), evInput())
	require.NoError(t, err)
	for _, c := range []struct {
		name string
		ctx  context.Context
		id   string
		want error
	}{
		{"token", tokenContext(e.org), id, service.ErrPermissionDenied},
		{"a member who sees it", e.strangerCtx, id, service.ErrPermissionDenied},
		{"another event's organizer", fixtures.AuthContext(other), id, service.ErrPermissionDenied},
		{"another event's ID", e.orgCtx, theirs.Event.ID, service.ErrNotFound},
		{"not signed in", context.Background(), id, service.ErrUnauthorized},
		{"a missing event", e.orgCtx, testid.ID("no-such-event"), service.ErrNotFound},
	} {
		_, err := e.events.SendDiscordTest(c.ctx, c.id)
		assert.ErrorIs(t, err, c.want, c.name)
	}
	assert.Empty(t, p.contents)
	var url string
	var failed bool
	require.NoError(t, e.db.Raw(`SELECT discord_webhook_url, discord_webhook_failed_at IS NOT NULL FROM events WHERE id = ?`, id).
		Row().Scan(&url, &failed))
	assert.Equal(t, hookURL, url)
	assert.False(t, failed)
}
