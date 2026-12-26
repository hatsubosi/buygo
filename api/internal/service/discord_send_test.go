package service_test

import (
	"bytes"
	"context"
	"encoding/json"

	"errors"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/hatsubosi/buygo/api/internal/adapter/discord"
	"github.com/hatsubosi/buygo/api/internal/adapter/memory"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// channelEnv is a channel loop against a stand-in receiver.
type channelEnv struct {
	db     *gorm.DB
	clk    *clock.Fake
	repo   *postgres.NotificationRepository
	svc    *service.ChannelService
	client *discord.Client
	orgID  string

	mu    sync.Mutex
	got   []string // message contents, in order
	reply func(n int, w http.ResponseWriter)
}

func newChannelEnv(t *testing.T) *channelEnv {
	t.Helper()
	db := pgtest.New(t)
	e := &channelEnv{db: db, clk: clock.New(orderT0), repo: postgres.NewNotificationRepository(db),
		orgID: fixtures.User(t, db, "channel-organizer", user.RoleOrganizer).ID}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Content string `json:"content"`
		}
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		e.mu.Lock()
		e.got = append(e.got, body.Content)
		n, reply := len(e.got), e.reply
		e.mu.Unlock()
		if reply != nil {
			reply(n, w)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	e.client = discord.New(srv.URL)
	var err error
	e.svc, err = service.NewChannelService(e.repo, e.client, memory.NewRateLimiter(0.1, 1, e.clk.Now), e.clk.Now, "https://buygo.example")
	require.NoError(t, err)
	return e
}

func (e *channelEnv) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	require.NoError(t, e.db.Exec(sql, args...).Error)
}

// groupBuy is one with a webhook, in the stored status.
func (e *channelEnv) groupBuy(t *testing.T, name, status string) string {
	t.Helper()
	id := testid.ID("channel-" + name)
	e.exec(t, `INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate, status, discord_webhook_url,
		archived_at) VALUES (?, ?, ?, 'TWD', 1, ?, ?, CASE WHEN ? = 'archived' THEN now() END)`,
		id, e.orgID, name, status, hookURL, status)
	return id
}

func (e *channelEnv) event(t *testing.T, name, status string) string {
	t.Helper()
	id := testid.ID("channel-ev-" + name)
	e.exec(t, `INSERT INTO events (id, creator_id, title, start_time, end_time, status, discord_webhook_url)
		VALUES (?, ?, ?, now(), now(), ?, ?)`, id, e.orgID, name, status, hookURL)
	return id
}

// closing gives one a deadline two hours away that the scan has seen.
func (e *channelEnv) closing(t *testing.T, table, column, id string) string {
	t.Helper()
	at := e.clk.Now().Add(2 * time.Hour)
	e.exec(t, `UPDATE `+table+` SET `+column+` = ?, deadline_reminded_for = ? WHERE id = ?`, at, at, id)
	return id
}

// queue records a message due now and moves on a second, so that the order
// of queuing is the order of sending.
func (e *channelEnv) queue(t *testing.T, kind notify.Kind, id string) {
	t.Helper()
	now := e.clk.Now()
	e.exec(t, `INSERT INTO notifications (id, kind, context_id, subject_id, created_at, not_before)
		VALUES (gen_random_uuid(), ?, ?, ?, ?, ?)`, string(kind), id, id, now, now)
	e.clk.Advance(time.Second)
}

func (e *channelEnv) send(t *testing.T) int {
	t.Helper()
	n, err := e.svc.SendDue(context.Background())
	require.NoError(t, err)
	return n
}

type channelRow struct {
	Outcome   string
	Attempts  int
	NotBefore time.Time
}

func (e *channelEnv) row(t *testing.T, id string) channelRow {
	t.Helper()
	var r channelRow
	require.NoError(t, e.db.Raw(`SELECT coalesce(outcome, '') AS outcome, attempts, not_before
		FROM notifications WHERE subject_id = ?`, id).Scan(&r).Error)
	return r
}

func (e *channelEnv) failedMark(t *testing.T, id string) bool {
	t.Helper()
	var n int
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM group_buys WHERE id = ? AND discord_webhook_failed_at IS NOT NULL`, id).Scan(&n).Error)
	return n == 1
}

func status(code int, header ...string) func(int, http.ResponseWriter) {
	return func(_ int, w http.ResponseWriter) {
		if len(header) > 0 {
			w.Header().Set("Retry-After", header[0])
		}
		w.WriteHeader(code)
	}
}

func TestRule_NT27_Messages(t *testing.T) {
	e := newChannelEnv(t)
	gb := e.groupBuy(t, "a", "open")
	e.exec(t, `UPDATE group_buys SET title = ? WHERE id = ?`, "**買** @everyone\n<@1> [x](y)", gb)
	ev := e.event(t, "b", "closed")
	e.closing(t, "group_buys", "deadline", gb)
	e.queue(t, notify.KindDiscordOpened, gb)
	e.queue(t, notify.KindDiscordClosed, ev)
	e.queue(t, notify.KindDiscordDeadlineSoon, gb)
	e.queue(t, notify.KindDiscordArrived, gb)
	assert.Equal(t, 4, e.send(t))
	name := `\*\*買\*\* @everyone \<@1\> \[x\]\(y\)`
	assert.Equal(t, []string{
		"開放下單了：" + name + "\nhttps://buygo.example/g/" + gb,
		"活動報名已截止：b\nhttps://buygo.example/e/" + ev,
		"快截止了：" + name + "\nhttps://buygo.example/g/" + gb,
		"有商品到國內了：" + name + "\nhttps://buygo.example/g/" + gb,
	}, e.got)
	assert.Equal(t, "sent", e.row(t, ev).Outcome)

	e.got = nil
	ev2 := e.event(t, "c", "open")
	gb2 := e.groupBuy(t, "d", "closed")
	e.queue(t, notify.KindDiscordOpened, ev2)
	e.queue(t, notify.KindDiscordDeadlineSoon, e.closing(t, "events", "registration_deadline", e.event(t, "f", "open")))
	e.queue(t, notify.KindDiscordClosed, gb2)
	e.send(t)
	require.Len(t, e.got, 3)
	assert.True(t, strings.HasPrefix(e.got[0], "活動開放報名了：c\n"), e.got[0])
	assert.True(t, strings.HasPrefix(e.got[1], "活動報名快截止了：f\n"), e.got[1])
	assert.True(t, strings.HasPrefix(e.got[2], "團購已截止：d\n"), e.got[2])
}

// A name cannot turn the words and the address after it around.
func TestRule_NT27_NameHasNoBidiControls(t *testing.T) {
	e := newChannelEnv(t)
	gb := e.groupBuy(t, "a", "open")
	e.exec(t, `UPDATE group_buys SET title = ? WHERE id = ?`, "\u202e零\u2066食\u200f團\u061c\u2028一\u2029二", gb)
	e.queue(t, notify.KindDiscordOpened, gb)
	e.send(t)
	assert.Equal(t, []string{"開放下單了：零食團 一 二\nhttps://buygo.example/g/" + gb}, e.got)
}

func TestRule_NT27_StateCheckedWhenSent(t *testing.T) {
	e := newChannelEnv(t)
	past, future := orderT0.Add(-time.Hour), orderT0.Add(time.Hour)
	type c struct {
		name, status string
		kind         notify.Kind
		change       string
		deadline     *time.Time
		sent         bool
	}
	const marked = `deadline_reminded_for = deadline`
	cases := []c{
		{name: "opened then closed", status: "closed", kind: notify.KindDiscordOpened},
		{name: "opened then back to draft", status: "draft", kind: notify.KindDiscordOpened},
		{name: "opened and expired", status: "open", deadline: &past, kind: notify.KindDiscordOpened},
		{name: "soon but closed", status: "closed", deadline: &future, kind: notify.KindDiscordDeadlineSoon, change: marked},
		{name: "soon but passed", status: "open", deadline: &past, kind: notify.KindDiscordDeadlineSoon, change: marked},
		{name: "soon", status: "open", deadline: &future, kind: notify.KindDiscordDeadlineSoon, change: marked, sent: true},
		{name: "soon but moved", status: "open", deadline: &future, kind: notify.KindDiscordDeadlineSoon,
			change: `deadline_reminded_for = deadline - interval '1 hour'`},
		{name: "soon but never scanned", status: "open", deadline: &future, kind: notify.KindDiscordDeadlineSoon},
		{name: "soon but the deadline is gone", status: "open", kind: notify.KindDiscordDeadlineSoon,
			change: `deadline_reminded_for = now()`},
		{name: "closed but reopened", status: "open", deadline: &future, kind: notify.KindDiscordClosed},
		{name: "closed but archived", status: "archived", kind: notify.KindDiscordClosed},
		{name: "closed by the deadline", status: "open", deadline: &past, kind: notify.KindDiscordClosed, sent: true},
		{name: "arrived after closing", status: "closed", kind: notify.KindDiscordArrived, sent: true},
		{name: "arrived but draft", status: "draft", kind: notify.KindDiscordArrived},
		{name: "webhook cleared", status: "open", kind: notify.KindDiscordOpened, change: `discord_webhook_url = NULL`},
		{name: "webhook failed", status: "open", kind: notify.KindDiscordOpened, change: `discord_webhook_failed_at = now()`},
	}
	ids := map[string]string{}
	want := 0
	for _, c := range cases {
		id := e.groupBuy(t, c.name, c.status)
		ids[c.name] = id
		e.exec(t, `UPDATE group_buys SET deadline = ? WHERE id = ?`, c.deadline, id)
		if c.change != "" {
			e.exec(t, `UPDATE group_buys SET `+c.change+` WHERE id = ?`, id)
		}
		e.queue(t, c.kind, id)
		if c.sent {
			want++
		}
	}
	gone := testid.ID("channel-deleted")
	e.queue(t, notify.KindDiscordOpened, gone)
	assert.Equal(t, want, e.send(t))
	assert.Len(t, e.got, want)
	for _, c := range cases {
		outcome := "skipped"
		if c.sent {
			outcome = "sent"
		}
		assert.Equal(t, outcome, e.row(t, ids[c.name]).Outcome, c.name)
	}
	assert.Equal(t, "skipped", e.row(t, gone).Outcome)
}

func TestRule_NT27_TooManyRequests(t *testing.T) {
	for header, wait := range map[string]time.Duration{
		"": 5 * time.Minute, "1": 5 * time.Minute, "420": 7 * time.Minute, "90000": time.Hour,
	} {
		e := newChannelEnv(t)
		ids := []string{e.groupBuy(t, "a", "open"), e.groupBuy(t, "b", "open"), e.groupBuy(t, "c", "open"), e.groupBuy(t, "d", "open")}
		for _, id := range ids {
			e.queue(t, notify.KindDiscordOpened, id)
		}
		e.reply = status(429)
		if header != "" {
			e.reply = status(429, header)
		}
		assert.Zero(t, e.send(t))
		assert.Len(t, e.got, 3, "three in a row stop the round")
		assert.Zero(t, e.row(t, ids[3]).Attempts)
		for _, id := range ids[:3] {
			r := e.row(t, id)
			assert.Equal(t, "", r.Outcome)
			assert.Zero(t, r.Attempts, "not counted")
			assert.True(t, r.NotBefore.Equal(e.clk.Now().Add(wait)), "%q: %v", header, r.NotBefore.Sub(e.clk.Now()))
			assert.False(t, e.failedMark(t, id))
		}
	}
}

func TestRule_NT27_ThreeUnavailableStopTheRound(t *testing.T) {
	e := newChannelEnv(t)
	var ids []string
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		id := e.groupBuy(t, name, "open")
		ids = append(ids, id)
		e.queue(t, notify.KindDiscordOpened, id)
	}
	// 503, 503, sent, then 500 three times: the success starts the count over.
	e.reply = func(n int, w http.ResponseWriter) {
		if n == 3 {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}
	assert.Equal(t, 1, e.send(t))
	assert.Len(t, e.got, 6, "the seventh waits for the next round")
	r := e.row(t, ids[0])
	assert.Equal(t, "", r.Outcome)
	assert.Equal(t, 1, r.Attempts)
	assert.True(t, r.NotBefore.Equal(e.clk.Now().Add(5*time.Minute)), "%v", r.NotBefore.Sub(e.clk.Now()))
	assert.Zero(t, e.row(t, ids[6]).Attempts)
	assert.False(t, e.failedMark(t, ids[0]))
}

// A blocked address or a limit on the whole site answers every channel alike:
// no address is marked for it, and the round stops after three.
func TestRule_NT27_BlockedEverywhere(t *testing.T) {
	for _, codes := range [][]int{{403, 403, 403}, {429, 403, 500}, {403, 429, 429}} {
		e := newChannelEnv(t)
		var ids []string
		for _, name := range []string{"a", "b", "c", "d", "e"} {
			id := e.groupBuy(t, name, "open")
			ids = append(ids, id)
			e.queue(t, notify.KindDiscordOpened, id)
		}
		e.reply = func(n int, w http.ResponseWriter) { w.WriteHeader(codes[min(n, len(codes))-1]) }
		assert.Zero(t, e.send(t), codes)
		assert.Len(t, e.got, 3, "%v", codes)
		for i, id := range ids {
			assert.Equal(t, "", e.row(t, id).Outcome, "%v %d", codes, i)
			assert.False(t, e.failedMark(t, id), "%v %d", codes, i)
		}
		r := e.row(t, ids[0])
		assert.True(t, r.NotBefore.Equal(e.clk.Now().Add(5*time.Minute)), "%v: %v", codes, r.NotBefore.Sub(e.clk.Now()))
	}
}

// A reply that refuses one address shows the host is not turning everything
// away, so the count of three starts over, as it does after a success.
func TestRule_NT27_ARefusalStartsTheCountOver(t *testing.T) {
	e := newChannelEnv(t)
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		e.queue(t, notify.KindDiscordOpened, e.groupBuy(t, name, "open"))
	}
	e.reply = func(n int, w http.ResponseWriter) {
		if n == 3 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusForbidden)
	}
	assert.Zero(t, e.send(t))
	assert.Len(t, e.got, 6, "the seventh waits for the next round")
}

func TestRule_NT27_TimeoutWaits(t *testing.T) {
	e := newChannelEnv(t)
	release := make(chan struct{})
	e.client.HTTP.Timeout = 100 * time.Millisecond
	e.reply = func(int, http.ResponseWriter) { <-release }
	t.Cleanup(func() { close(release) }) // before the server closes
	id := e.groupBuy(t, "a", "open")
	e.queue(t, notify.KindDiscordOpened, id)
	assert.Zero(t, e.send(t))
	r := e.row(t, id)
	assert.Equal(t, "", r.Outcome)
	assert.True(t, r.NotBefore.Equal(e.clk.Now().Add(5*time.Minute)))
	assert.False(t, e.failedMark(t, id))
}

func TestRule_NT27_RefusedMarksTheWebhook(t *testing.T) {
	for _, code := range []int{301, 400, 401, 404} {
		e := newChannelEnv(t)
		id := e.groupBuy(t, "a", "open")
		e.queue(t, notify.KindDiscordOpened, id)
		e.queue(t, notify.KindDiscordArrived, id)
		e.reply = status(code)
		assert.Zero(t, e.send(t), code)
		assert.Len(t, e.got, 1, "the next one is not posted to an address that failed")
		var outcomes []string
		require.NoError(t, e.db.Raw(`SELECT outcome FROM notifications ORDER BY created_at`).Scan(&outcomes).Error)
		assert.Equal(t, []string{"gave_up", "skipped"}, outcomes, code)
		assert.True(t, e.failedMark(t, id), code)
	}
}

func TestRule_NT27_OldAddressDoesNotMarkTheNewOne(t *testing.T) {
	e := newChannelEnv(t)
	id := e.groupBuy(t, "a", "open")
	e.queue(t, notify.KindDiscordOpened, id)
	fresh := strings.Replace(hookURL, "123", "999", 1)
	e.reply = func(_ int, w http.ResponseWriter) {
		assert.NoError(t, e.db.Exec(`UPDATE group_buys SET discord_webhook_url = ? WHERE id = ?`, fresh, id).Error)
		w.WriteHeader(http.StatusNotFound)
	}
	e.send(t)
	assert.Equal(t, "gave_up", e.row(t, id).Outcome)
	assert.False(t, e.failedMark(t, id))
}

// Neither a log line nor an error of the loop holds the token.
func TestRule_NT27_NoTokenInLogs(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	e := newChannelEnv(t)
	ids := []string{}
	for i, code := range []int{404, 429, 500} {
		ids = append(ids, e.groupBuy(t, string(rune('a'+i)), "open"))
		e.queue(t, notify.KindDiscordOpened, ids[i])
		e.reply = status(code)
		e.send(t)
	}
	e.client.HTTP.Transport = failingTransport{}
	e.queue(t, notify.KindDiscordArrived, ids[1])
	e.send(t)
	assert.NotContains(t, logs.String(), hookToken)
	assert.NotContains(t, logs.String(), "/api/webhooks/")
	assert.Contains(t, logs.String(), ids[0])
	assert.Contains(t, logs.String(), `"status":404`)
}

type failingTransport struct{}

func (failingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return nil, &url.Error{Op: "Post", URL: r.URL.String(), Err: errors.New("no route to " + r.URL.Path)}
}

// Stopping the server mid-post counts no attempt.
func TestRule_NT27_StoppingCountsNothing(t *testing.T) {
	e := newChannelEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	release := make(chan struct{})
	e.reply = func(int, http.ResponseWriter) { cancel(); <-release }
	t.Cleanup(func() { close(release) })
	id := e.groupBuy(t, "a", "open")
	e.queue(t, notify.KindDiscordOpened, id)
	_, _ = e.svc.SendDue(ctx)
	r := e.row(t, id)
	assert.Equal(t, "", r.Outcome)
	assert.Zero(t, r.Attempts)
}

// The two loops keep to their own rows, and both give up on old ones.
func TestRule_NT27_OwnRowsAndExpiry(t *testing.T) {
	e := newChannelEnv(t)
	id := e.groupBuy(t, "a", "open")
	e.queue(t, notify.KindDiscordOpened, id)
	rows, err := e.repo.Claim(context.Background(), notify.MailKinds, e.clk.Now(), e.clk.Now().Add(-5*time.Minute))
	require.NoError(t, err)
	assert.Empty(t, rows, "the mail loop takes no channel message")

	e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
		VALUES (gen_random_uuid(), 'arrived', ?, ?, ?, ?, ?)`, e.orgID, id, testid.ID("an-order"), e.clk.Now(), e.clk.Now())
	unknownKinds(t, e.db)
	e.queue(t, "discord_of_a_newer_version", e.groupBuy(t, "b", "open"))
	assert.Equal(t, 1, e.send(t))
	var left int
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM notifications WHERE claimed_at IS NULL AND done_at IS NULL`).Scan(&left).Error)
	assert.Equal(t, 2, left, "the letter and the unknown kind wait")

	e.clk.Advance(3*24*time.Hour + time.Minute)
	e.send(t)
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM notifications WHERE outcome = 'gave_up'`).Scan(&left).Error)
	assert.Equal(t, 2, left)
}

func TestRule_NT27_ConcurrentSendersPostOnce(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	e := newChannelEnv(t)
	for i := range 12 {
		e.queue(t, notify.KindDiscordOpened, e.groupBuy(t, string(rune('a'+i)), "open"))
	}
	var wg sync.WaitGroup
	total := make([]int, 4)
	for i := range total {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := e.svc.SendDue(context.Background())
			assert.NoError(t, err)
			total[i] = n
		}()
	}
	wg.Wait()
	assert.Equal(t, 12, total[0]+total[1]+total[2]+total[3])
	assert.Len(t, e.got, 12)
}

// At its most talkative the database's log writes every statement with its
// values: the ones that carry an address are kept out of it.
func TestRule_NT27_NoTokenInSQLLogs(t *testing.T) {
	sh := newShop(t).channels()
	var out bytes.Buffer
	db := sh.db.Session(&gorm.Session{Logger: logger.New(log.New(&out, "", 0),
		logger.Config{LogLevel: logger.Info})})
	svc := service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), sh.clk.Now, service.WithDiscord())
	_, err := svc.SetDiscordWebhook(sh.orgCtx, sh.gb.ID, hookURL)
	require.NoError(t, err)
	repo := postgres.NewNotificationRepository(db)
	require.NoError(t, repo.MarkWebhookFailed(context.Background(), sh.gb.ID, hookURL, sh.clk.Now()))
	_, failed := storedHook(t, sh, "group_buys", sh.gb.ID)
	assert.True(t, failed)
	_, err = repo.Channel(context.Background(), sh.gb.ID)
	require.NoError(t, err)
	assert.Contains(t, out.String(), "FOR UPDATE", "the log is on")
	assert.NotContains(t, out.String(), hookToken)
}

// heard records what was posted.
type heard struct{ said []string }

func (h *heard) Post(_ context.Context, _, content string) error {
	h.said = append(h.said, content)
	return nil
}

func TestRule_NT27_SoonOnlyForTheDeadlineScanned(t *testing.T) {
	for name, c := range map[string]struct {
		moved any
		said  int
	}{
		"moved a week out": {orderT0.Add(8 * 24 * time.Hour), 0},
		"removed":          {nil, 0},
		"left alone":       {orderT0.Add(2 * time.Hour), 1},
	} {
		t.Run(name, func(t *testing.T) {
			sh := quiet(t)
			sh.deadlineIn(t, 2*time.Hour)
			require.Equal(t, 1, scan(t, sh.scanner(true)))
			require.NoError(t, sh.db.Exec(`UPDATE group_buys SET deadline = ? WHERE id = ?`, c.moved, sh.gb.ID).Error)
			scan(t, sh.scanner(true))
			sh.clk.Advance(notify.Delay)
			h := &heard{}
			l, err := service.NewChannelService(postgres.NewNotificationRepository(sh.db), h,
				memory.NewRateLimiter(0.1, 1, sh.clk.Now), sh.clk.Now, "https://buygo.example")
			require.NoError(t, err)
			_, err = l.SendDue(context.Background())
			require.NoError(t, err)
			assert.Len(t, h.said, c.said)
		})
	}
}

// The same for an event: its mark is read, not its deadline.
func TestRule_NT27_SoonOnlyForTheEventDeadlineScanned(t *testing.T) {
	for name, c := range map[string]struct {
		later time.Duration
		said  int
	}{"moved": {8 * 24 * time.Hour, 0}, "left alone": {0, 1}} {
		t.Run(name, func(t *testing.T) {
			e := newRegEnv(t, nil)
			at := e.clk.Now().Add(2 * time.Hour)
			require.NoError(t, e.db.Exec(`UPDATE events SET discord_webhook_url = ?, registration_deadline = ? WHERE id = ?`,
				hookURL, at, e.evID).Error)
			require.NoError(t, e.db.Exec(`DELETE FROM notifications`).Error)
			s := service.NewDeadlineService(postgres.NewNotificationRepository(e.db), e.clk.Now, true)
			require.Equal(t, 1, scan(t, s))
			require.NoError(t, e.db.Exec(`UPDATE events SET registration_deadline = ? WHERE id = ?`, at.Add(c.later), e.evID).Error)
			e.clk.Advance(notify.Delay)
			h := &heard{}
			l, err := service.NewChannelService(postgres.NewNotificationRepository(e.db), h,
				memory.NewRateLimiter(0.1, 1, e.clk.Now), e.clk.Now, "https://buygo.example")
			require.NoError(t, err)
			_, err = l.SendDue(context.Background())
			require.NoError(t, err)
			assert.Len(t, h.said, c.said)
		})
	}
}
