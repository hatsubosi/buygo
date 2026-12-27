package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

type previewRig struct {
	t     *testing.T
	db    *gorm.DB
	owner *user.User
}

func newPreviewRig(t *testing.T) *previewRig {
	t.Helper()
	database := pgtest.New(t)
	return &previewRig{t: t, db: database, owner: fixtures.User(t, database, "shop", user.RoleOrganizer)}
}

func (r *previewRig) service(images image.PublicBase) *service.PreviewService {
	return service.NewPreviewService(
		service.NewGroupBuyService(postgres.NewGroupBuyRepository(r.db), time.Now),
		service.NewEventService(postgres.NewEventRepository(r.db), time.Now),
		postgres.NewImagePreviewRepository(r.db), images, "https://buygo.test", "Asia/Tokyo")
}

func (r *previewRig) exec(query string, args ...any) {
	r.t.Helper()
	require.NoError(r.t, r.db.Exec(query, args...).Error)
}

// groupBuy inserts an open group buy that everyone sees.
func (r *previewRig) groupBuy(title, cover string, deadline *time.Time) string {
	r.t.Helper()
	id := uuid.NewString()
	r.exec(`INSERT INTO group_buys (id, creator_id, title, status, source_currency, exchange_rate, cover_image_key, deadline)
		VALUES (?, ?, ?, 'open', 'JPY', 1, ?, ?)`, id, r.owner.ID, title, cover, deadline)
	return id
}

// event inserts an open event that everyone sees.
func (r *previewRig) event(title, cover string, start, end time.Time, zone, location string) string {
	r.t.Helper()
	id := uuid.NewString()
	r.exec(`INSERT INTO events (id, creator_id, title, status, cover_image_key, start_time, end_time, time_zone, location)
		VALUES (?, ?, ?, 'open', ?, ?, ?, ?, ?)`, id, r.owner.ID, title, cover, start, end, zone, location)
	return id
}

func utc(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestRule_PV01_GuestReadableHasACard(t *testing.T) {
	r := newPreviewRig(t)
	s := r.service("https://img.test")
	ctx := context.Background()
	past := utc("2020-01-02T03:00:00Z")
	start := utc("2030-05-01T03:00:00Z")

	for name, id := range map[string]string{
		"open":              r.groupBuy("T", "", nil),
		"past the deadline": r.groupBuy("T", "", &past),
		"closed":            r.groupBuy("T", "", nil),
	} {
		if name == "closed" {
			r.exec(`UPDATE group_buys SET status = 'closed' WHERE id = ?`, id)
		}
		p, err := s.GroupBuy(ctx, id)
		require.NoError(t, err, name)
		require.NotNil(t, p, name)
		assert.Equal(t, "T", p.Title, name)
	}
	for _, status := range []string{"open", "closed"} {
		id := r.event("E", "", start, start, "Asia/Taipei", "")
		r.exec(`UPDATE events SET status = ?, registration_deadline = ? WHERE id = ?`, status, past, id)
		p, err := s.Event(ctx, id)
		require.NoError(t, err, status)
		require.NotNil(t, p, status)
		assert.Equal(t, "E", p.Title, status)
	}
}

func TestRule_PV04_Words(t *testing.T) {
	r := newPreviewRig(t)
	s := r.service("")
	ctx := context.Background()
	line := func(p *service.Preview, err error) string {
		t.Helper()
		require.NoError(t, err)
		require.NotNil(t, p)
		return p.Line
	}

	assert.Equal(t, "User shop", line(s.GroupBuy(ctx, r.groupBuy("T", "", nil))))
	// 16:00 UTC is the next day in Tokyo, the site's default zone here.
	midnight := utc("2026-12-31T16:00:00Z")
	assert.Equal(t, "User shop · 2027/01/01 截止", line(s.GroupBuy(ctx, r.groupBuy("T", "", &midnight))))

	// The event's own zone decides its dates, not the default.
	oneDay := r.event("E", "", utc("2026-10-02T07:00:00Z"), utc("2026-10-03T06:59:00Z"), "America/Los_Angeles", "台北\n車站")
	assert.Equal(t, "2026/10/02 · 台北 車站", line(s.Event(ctx, oneDay)))
	span := r.event("E", "", utc("2026-12-31T02:00:00Z"), utc("2027-01-02T02:00:00Z"), "Asia/Taipei", "")
	assert.Equal(t, "2026/12/31–2027/01/02", line(s.Event(ctx, span)))

	// A title of which nothing is left on one line.
	p, err := s.GroupBuy(ctx, r.groupBuy("\u202e\n", "", nil))
	require.NoError(t, err)
	assert.Equal(t, "BuyGo", p.Title)

	// The row as deleting the account leaves it (AU-15).
	r.exec(`UPDATE users SET display_name = ?, avatar_url = NULL, email = NULL, role = 'user', unsubscribe_token = NULL,
		notify_activity = false, notify_deadline = false, deleted_at = now() WHERE id = ?`, user.DeletedDisplayName, r.owner.ID)
	assert.Equal(t, "已刪除的使用者", line(s.GroupBuy(ctx, r.groupBuy("T", "", nil))))
}

func TestRule_PV06_ImageChoice(t *testing.T) {
	r := newPreviewRig(t)
	ctx := context.Background()
	start := utc("2030-05-01T03:00:00Z")
	copied := image.NewKey(image.PurposeCover, r.owner.ID, uuid.NewString())
	uncopied := image.NewKey(image.PurposeCover, r.owner.ID, uuid.NewString())
	require.NoError(t, postgres.NewImagePreviewRepository(r.db).SaveCopy(ctx, image.FileID(copied), 1200, 800, start))

	card := service.Preview{ImageURL: "https://buygo.test/social-card.png", ImageType: "image/png", Width: 1200, Height: 630}
	jpeg := service.Preview{ImageURL: "https://img.test/" + image.CopyKey(copied), ImageType: "image/jpeg", Width: 1200, Height: 800}
	for name, c := range map[string]struct {
		base  image.PublicBase
		cover string
		want  service.Preview
	}{
		"a copy and a public address": {"https://img.test", copied, jpeg},
		"no row":                      {"https://img.test", uncopied, card},
		"no public address":           {"", copied, card},
		"no cover":                    {"https://img.test", "", card},
	} {
		s := r.service(c.base)
		of := map[string]func() (*service.Preview, error){
			"group buy": func() (*service.Preview, error) { return s.GroupBuy(ctx, r.groupBuy("T", c.cover, nil)) },
			"event": func() (*service.Preview, error) {
				return s.Event(ctx, r.event("T", c.cover, start, start, "Asia/Taipei", ""))
			},
		}
		for kind, read := range of {
			p, err := read()
			require.NoError(t, err, name)
			require.NotNil(t, p, name)
			got := *p
			got.Title, got.Line, got.PageURL = "", "", "" // PV-04, PV-11
			assert.Equal(t, c.want, got, "%s, %s", name, kind)
		}
	}
}

func TestRule_PV11_PageAddress(t *testing.T) {
	r := newPreviewRig(t)
	s := r.service("")
	ctx := context.Background()
	start := utc("2030-05-01T03:00:00Z")

	gb := r.groupBuy("T", "", nil)
	p, err := s.GroupBuy(ctx, gb)
	require.NoError(t, err)
	require.NotNil(t, p)
	assert.Equal(t, "https://buygo.test/g/"+gb, p.PageURL)

	ev := r.event("E", "", start, start, "Asia/Taipei", "")
	p, err = s.Event(ctx, ev)
	require.NoError(t, err)
	require.NotNil(t, p)
	assert.Equal(t, "https://buygo.test/e/"+ev, p.PageURL)
}
