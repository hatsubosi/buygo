package service_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

func newMailingEvEnv(t *testing.T) *evEnv {
	t.Helper()
	e := newEvEnv(t)
	e.svc = service.NewGroupBuyService(postgres.NewGroupBuyRepository(e.db), e.clk.Now,
		service.WithImageStore(e.bucket.Store), service.WithMail())
	e.events = service.NewEventService(postgres.NewEventRepository(e.db), e.clk.Now,
		service.WithEventImageStore(e.bucket.Store), service.WithEventMail())
	return e
}

// runKind is what a group buy and an event have in common here.
type runKind struct {
	name, table, managers, column, path string
	create                              func(t *testing.T, e *evEnv) string
	add                                 func(e *evEnv, ctx context.Context, id string, ids ...string) error
	transfer                            func(e *evEnv, ctx context.Context, id, to string) error
}

var runKinds = []runKind{
	{name: "group buy", table: "group_buys", managers: "group_buy_managers", column: "group_buy_id", path: "g",
		create: func(t *testing.T, e *evEnv) string { return e.create(t, nil) },
		add: func(e *evEnv, ctx context.Context, id string, ids ...string) error {
			_, err := e.svc.AddManagersFromFavorites(ctx, id, ids)
			return err
		},
		transfer: func(e *evEnv, ctx context.Context, id, to string) error {
			_, err := e.svc.TransferGroupBuy(ctx, id, to)
			return err
		}},
	{name: "event", table: "events", managers: "event_managers", column: "event_id", path: "e",
		create: func(t *testing.T, e *evEnv) string { return e.createEvent(t, nil).Event.ID },
		add: func(e *evEnv, ctx context.Context, id string, ids ...string) error {
			_, err := e.events.AddEventManagersFromFavorites(ctx, id, ids)
			return err
		},
		transfer: func(e *evEnv, ctx context.Context, id, to string) error {
			_, err := e.events.TransferEvent(ctx, id, to)
			return err
		}},
}

func (k runKind) people(t *testing.T, e *evEnv, id string) (creator string, managers []string) {
	t.Helper()
	require.NoError(t, e.db.Raw(`SELECT creator_id FROM `+k.table+` WHERE id = ?`, id).Scan(&creator).Error)
	require.NoError(t, e.db.Raw(`SELECT user_id FROM `+k.managers+` WHERE `+k.column+` = ? ORDER BY user_id`, id).Scan(&managers).Error)
	return creator, managers
}

func favorites(t *testing.T, e *evEnv, owner string, n int) []*user.User {
	t.Helper()
	var out []*user.User
	for _, name := range []string{"fav-a", "fav-b", "fav-c"}[:n] {
		u := fixtures.User(t, e.db, name, user.RoleUser)
		fixtures.FavoriteManager(t, e.db, owner, u.ID)
		out = append(out, u)
	}
	return out
}

// Only the people really added are told, never the creator, who is skipped.
func TestRule_NT22_ManagerAdded(t *testing.T) {
	for _, k := range runKinds {
		t.Run(k.name, func(t *testing.T) {
			e := newMailingEvEnv(t)
			id := k.create(t, e)
			f := favorites(t, e, e.org.ID, 3)
			require.NoError(t, k.add(e, e.orgCtx, id, f[0].ID))
			require.NoError(t, e.db.Exec(`DELETE FROM notifications`).Error)

			atomicNotice(t, e.db, notify.KindManagerAdded, []string{f[1].ID, f[2].ID},
				func() any { _, m := k.people(t, e, id); return m },
				func() error { return k.add(e, e.orgCtx, id, f[0].ID, f[1].ID, f[2].ID) })
			for _, r := range outbox(t, e.db) {
				assert.Equal(t, []string{id, id}, []string{r.ContextID, r.SubjectID})
			}

			require.NoError(t, e.db.Exec(`DELETE FROM notifications`).Error)
			require.NoError(t, k.add(e, e.orgCtx, id, f[0].ID))
			fixtures.FavoriteManager(t, e.db, e.admin.ID, e.org.ID)
			require.NoError(t, k.add(e, e.adminCtx, id, e.org.ID))
			assert.Empty(t, outbox(t, e.db), "already a manager, or the creator")
		})
	}
}

// The new creator is told; the old one, now a manager, is not.
func TestRule_NT23_MadeCreator(t *testing.T) {
	for _, k := range runKinds {
		t.Run(k.name, func(t *testing.T) {
			e := newMailingEvEnv(t)
			id := k.create(t, e)

			atomicNotice(t, e.db, notify.KindMadeCreator, []string{e.plain.ID},
				func() any { c, _ := k.people(t, e, id); return c },
				func() error { return k.transfer(e, e.orgCtx, id, e.plain.ID) })
			assert.Len(t, outbox(t, e.db), 1)

			require.NoError(t, e.db.Exec(`DELETE FROM notifications`).Error)
			require.NoError(t, k.transfer(e, e.adminCtx, id, e.admin.ID))
			assert.Empty(t, outbox(t, e.db), "a sysadmin taking it over themself")
			require.NoError(t, k.transfer(e, e.adminCtx, id, e.stranger.ID))
			assert.Equal(t, []string{e.stranger.ID}, told(t, e.db, notify.KindMadeCreator))
		})
	}
}

func TestRule_NT22_ManagerLetters(t *testing.T) {
	for _, k := range runKinds {
		t.Run(k.name, func(t *testing.T) {
			e := newMailingEvEnv(t)
			id := k.create(t, e)
			require.NoError(t, e.db.Exec(`UPDATE `+k.table+` SET title = 'run' WHERE id = ?`, id).Error)
			f := favorites(t, e, e.org.ID, 1)[0]
			m := newMailEnv(t, e.db, e.clk, 0)
			m.confirm(t, f.ID, "member@example.com")
			what := map[string]string{"group buy": "團購", "event": "活動"}[k.name]

			require.NoError(t, k.add(e, e.orgCtx, id, f.ID))
			e.clk.Advance(notify.Delay)
			require.Equal(t, 1, m.send(t))
			letter := m.mailer.calls[0]
			assert.Equal(t, "「run」你被加為管理員", letter.Subject)
			assert.Contains(t, letter.Body, "你被加為這個"+what+"的管理員。\n")
			assert.Contains(t, letter.Body, siteOrigin+"/manage/"+k.path+"/"+id+"\n")

			require.NoError(t, k.transfer(e, e.orgCtx, id, f.ID))
			e.clk.Advance(notify.Delay)
			require.Equal(t, 1, m.send(t))
			letter = m.mailer.calls[1]
			assert.Equal(t, "「run」你成為創建者", letter.Subject)
			assert.Contains(t, letter.Body, "你成為這個"+what+"的創建者。\n")
			assert.Contains(t, letter.Body, siteOrigin+"/manage/"+k.path+"/"+id+"\n")
		})
	}
}

func TestRule_NT22_ManagerCheckedWhenSent(t *testing.T) {
	for _, k := range runKinds {
		for name, change := range map[string]struct {
			transfer bool
			sql      string
		}{
			"removed since":       {sql: `DELETE FROM {managers} WHERE {column} = ?`},
			"archived":            {sql: `UPDATE {table} SET status = 'archived', archived_at = now() WHERE id = ?`},
			"creator elsewhere":   {transfer: true, sql: `UPDATE {table} SET creator_id = '{other}' WHERE id = ?`},
			"made, then archived": {transfer: true, sql: `UPDATE {table} SET status = 'archived', archived_at = now() WHERE id = ?`},
		} {
			t.Run(k.name+" "+name, func(t *testing.T) {
				e := newMailingEvEnv(t)
				id := k.create(t, e)
				f := favorites(t, e, e.org.ID, 1)[0]
				m := newMailEnv(t, e.db, e.clk, 0)
				m.confirm(t, f.ID, "member@example.com")
				if change.transfer {
					require.NoError(t, k.transfer(e, e.orgCtx, id, f.ID))
				} else {
					require.NoError(t, k.add(e, e.orgCtx, id, f.ID))
				}
				sql := strings.NewReplacer("{managers}", k.managers, "{column}", k.column, "{table}", k.table, "{other}", e.plain.ID).Replace(change.sql)
				require.NoError(t, e.db.Exec(sql, id).Error)
				e.clk.Advance(notify.Delay)
				assert.Equal(t, 0, m.send(t))
				rows := outbox(t, e.db)
				require.Len(t, rows, 1)
				assert.Equal(t, "skipped", rows[0].Outcome)
			})
		}
	}
}
