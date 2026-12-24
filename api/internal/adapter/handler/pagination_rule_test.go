package handler

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"gorm.io/gorm"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/orderrow"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// A paged list: the rows it must return, in the documented order, and a way
// to read one page of it.
type pagedList struct {
	name string
	want []string // IDs in the documented order
	read func(page *v1.Page) (ids []string, total int32, err error)
}

// checkPaged reads the list two rows at a time and expects every row once, in
// order, with the same total on every page (PG-01); a page past the end is
// empty; a negative limit or offset is InvalidArgument.
func checkPaged(t *testing.T, l pagedList) {
	t.Helper()
	require.GreaterOrEqual(t, len(l.want), 5, "%s: the test needs several rows", l.name)
	var got []string
	for offset := int32(0); offset <= int32(len(l.want)); offset += 2 {
		ids, total, err := l.read(&v1.Page{Limit: 2, Offset: offset})
		require.NoError(t, err, l.name)
		assert.Equal(t, int32(len(l.want)), total, "%s: total at offset %d", l.name, offset)
		assert.LessOrEqual(t, len(ids), 2, "%s: page at offset %d", l.name, offset)
		got = append(got, ids...)
	}
	assert.Equal(t, l.want, got, "%s: every row once, in order", l.name)

	ids, total, err := l.read(&v1.Page{Limit: 2, Offset: 1000})
	require.NoError(t, err, l.name)
	assert.Empty(t, ids, "%s: past the end", l.name)
	assert.Equal(t, int32(len(l.want)), total, "%s: total past the end", l.name)

	_, _, err = l.read(&v1.Page{Limit: -1})
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "%s: negative limit", l.name)
	_, _, err = l.read(&v1.Page{Offset: -1})
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "%s: negative offset", l.name)
}

// timed is a row with the time its list sorts by.
type timed struct {
	id string
	at time.Time
}

// orderTimed returns the IDs ordered by time (newest first when asked), then
// by ID, the way the lists must.
func orderTimed(rows []timed, newestFirst bool) []string {
	rows = slices.Clone(rows)
	slices.SortFunc(rows, func(a, b timed) int {
		if c := a.at.Compare(b.at); c != 0 {
			if newestFirst {
				return -c
			}
			return c
		}
		return strings.Compare(a.id, b.id)
	})
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.id
	}
	return ids
}

// uid is a fixed uuid whose order is the order of n.
func uid(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

// uidFor is a user ID whose order is the reverse of the row's, so an index on
// (parent, user) does not hand the rows back in ID order by luck.
func uidFor(r timed) string {
	n, err := strconv.Atoi(r.id[len(r.id)-12:])
	if err != nil {
		panic(err)
	}
	return uid(400 - n)
}

// pgTimes: several rows share a time, so only the ID can order them.
var pgT0 = time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
var pgTimes = []time.Time{pgT0, pgT0, pgT0, pgT0.Add(time.Hour), pgT0.Add(time.Hour), pgT0.Add(2 * time.Hour)}

// pgRows is six rows with the IDs uid(base) to uid(base+5) and pgTimes.
func pgRows(base int) []timed {
	rows := make([]timed, len(pgTimes))
	for i, at := range pgTimes {
		rows[i] = timed{uid(base + i), at}
	}
	return rows
}

// insertDescending calls insert for the rows from the highest ID to the
// lowest, so the table's heap order is the reverse of the ID order and a list
// that does not order by ID shows it.
func insertDescending(rows []timed, insert func(r timed)) {
	rows = slices.Clone(rows)
	slices.SortFunc(rows, func(a, b timed) int { return strings.Compare(b.id, a.id) })
	for _, r := range rows {
		insert(r)
	}
}

// rewriteDescending gives the existing rows (created some other way, with
// IDs of their own) the pgTimes by ID rank and writes them from the highest ID
// to the lowest, for the same reason as insertDescending.
func rewriteDescending(ids []string, write func(id string, at time.Time)) []timed {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	rows := make([]timed, len(ids))
	for i, id := range ids {
		rows[i] = timed{id, pgTimes[i%len(pgTimes)]}
	}
	for i := len(rows) - 1; i >= 0; i-- {
		write(rows[i].id, rows[i].at)
	}
	return rows
}

func exec(t *testing.T, db *gorm.DB, sql string, args ...any) {
	t.Helper()
	require.NoError(t, db.Exec(sql, args...).Error)
}

func mkUser(t *testing.T, db *gorm.DB, id, name string, role user.Role) *user.User {
	t.Helper()
	u := &user.User{ID: id, DisplayName: name, Email: id + "@example.test", Role: role,
		CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	require.NoError(t, postgres.NewUserRepository(db).Create(context.Background(), u))
	return u
}

func newUserHandlerOn(db *gorm.DB, opts ...UserHandlerOption) *UserHandler {
	clk := clock.New(userHandlerT0)
	users := postgres.NewUserRepository(db)
	tokens := postgres.NewAccessTokenRepository(db)
	sessions := service.NewSessionService(users, postgres.NewSessionRepository(db), tokens, clk.Now)
	return NewUserHandler(service.NewUserService(users, postgres.NewIdentityRepository(db), tokens,
		postgres.NewManagementRepository(db), postgres.NewUserAdminRepository(db), sessions, clk.Now), opts...)
}

func idList[T any](xs []T, id func(T) string) []string {
	ids := make([]string, len(xs))
	for i, x := range xs {
		ids[i] = id(x)
	}
	return ids
}

func insertEvent(t *testing.T, db *gorm.DB, r timed, creator string) {
	t.Helper()
	exec(t, db, `INSERT INTO events (id, creator_id, title, status, start_time, end_time, created_at)
		VALUES (?, ?, ?, 'open', ?, ?, ?)`, r.id, creator, "活動 "+r.id[len(r.id)-3:],
		pgT0.Add(240*time.Hour), pgT0.Add(244*time.Hour), r.at)
}

// pgListRPCs is every RPC PG-01 covers: List*, GetMyOrders and GetMyRegistrations.
func pgListRPCs() []string {
	var names []string
	protoregistry.GlobalFiles.RangeFilesByPackage("buygo.v1", func(fd protoreflect.FileDescriptor) bool {
		services := fd.Services()
		for i := range services.Len() {
			methods := services.Get(i).Methods()
			for j := range methods.Len() {
				name := string(methods.Get(j).Name())
				if strings.HasPrefix(name, "List") || name == "GetMyOrders" || name == "GetMyRegistrations" {
					names = append(names, name)
				}
			}
		}
		return true
	})
	slices.Sort(names)
	return names
}

// PG-01, one row for every list RPC: several rows with the same sort time (and
// the same deadline, name or pinned flag where those come first), written in
// the opposite order of their IDs; read two at a time, every row comes once in
// the documented order with the same total, and a negative limit or offset is
// InvalidArgument. A new list RPC with no row here fails the last check.
func TestRule_PG01_ListsArePaged(t *testing.T) {
	cases := map[string]func(t *testing.T) pagedList{}

	cases["ListCosts"] = func(t *testing.T) pagedList {
		db, h, ctx := newGBHandler(t)
		gb := createGBProto(t, h, ctx, settingsProto())
		rows := pgRows(1)
		insertDescending(rows, func(r timed) {
			exec(t, db, `INSERT INTO group_buy_costs (id, group_buy_id, kind, name, amount, currency, created_at)
				VALUES (?, ?, 'customs', '費用', 10, 'TWD', ?)`, r.id, gb.Id, r.at)
		})
		return pagedList{name: "ListCosts", want: orderTimed(rows, false),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListCosts(ctx, connect.NewRequest(&v1.ListCostsRequest{GroupBuyId: gb.Id, Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Costs, func(c *v1.Cost) string { return c.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	cases["ListRateRoundingTemplates"] = func(t *testing.T) pagedList {
		db, h, ctx := newGBHandler(t)
		rows := pgRows(1)
		insertDescending(rows, func(r timed) {
			exec(t, db, `INSERT INTO rate_rounding_templates (id, name, source_currency, exchange_rate, rounding_method, rounding_digit, created_at)
				VALUES (?, '同名', 'JPY', 0.22, 'floor', 0, ?)`, r.id, r.at)
		})
		return pagedList{name: "ListRateRoundingTemplates", want: orderTimed(rows, false),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListRateRoundingTemplates(ctx, connect.NewRequest(&v1.ListRateRoundingTemplatesRequest{Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Templates, func(x *v1.RateRoundingTemplate) string { return x.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	cases["ListSpecTemplates"] = func(t *testing.T) pagedList {
		db, h, ctx := newGBHandler(t)
		rows := pgRows(1)
		insertDescending(rows, func(r timed) {
			exec(t, db, `INSERT INTO spec_templates (id, name, spec_names, created_at) VALUES (?, '同名', '{S,M}', ?)`, r.id, r.at)
		})
		return pagedList{name: "ListSpecTemplates", want: orderTimed(rows, false),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListSpecTemplates(ctx, connect.NewRequest(&v1.ListSpecTemplatesRequest{Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Templates, func(x *v1.SpecTemplate) string { return x.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	cases["ListAccessTokens"] = func(t *testing.T) pagedList {
		h, db := newUserHandler(t)
		u := mkUser(t, db, uid(900), "擁有者", user.RoleOrganizer)
		other := mkUser(t, db, uid(901), "別人", user.RoleOrganizer)
		ctx := fixtures.AuthContext(u)
		rows := pgRows(1)
		insertDescending(rows, func(r timed) {
			exec(t, db, `INSERT INTO access_tokens (id, user_id, name, token_hash, expires_at, created_at)
				VALUES (?, ?, '權杖', convert_to(?, 'UTF8'), ?, ?)`, r.id, u.ID, r.id, pgT0.Add(1000*time.Hour), r.at)
		})
		exec(t, db, `INSERT INTO access_tokens (id, user_id, name, token_hash, expires_at, created_at)
			VALUES (?, ?, 'x', convert_to('other', 'UTF8'), ?, ?)`, uid(50), other.ID, pgT0.Add(1000*time.Hour), pgT0)
		return pagedList{name: "ListAccessTokens", want: orderTimed(rows, true),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListAccessTokens(ctx, connect.NewRequest(&v1.ListAccessTokensRequest{Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Tokens, func(x *v1.AccessToken) string { return x.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	cases["ListFavoriteManagers"] = func(t *testing.T) pagedList {
		h, db := newUserHandler(t)
		owner := mkUser(t, db, uid(900), "擁有者", user.RoleOrganizer)
		ctx := fixtures.AuthContext(owner)
		names := []string{"bravo", "alpha", "bravo", "alpha", "charlie", "bravo"}
		type named struct{ id, name string }
		var rows []named
		for i := len(names) - 1; i >= 0; i-- { // the highest ID first
			u := mkUser(t, db, uid(i+1), names[i], user.RoleUser)
			fixtures.FavoriteManager(t, db, owner.ID, u.ID)
			rows = append(rows, named{u.ID, names[i]})
		}
		slices.SortFunc(rows, func(a, b named) int {
			if c := strings.Compare(a.name, b.name); c != 0 {
				return c
			}
			return strings.Compare(a.id, b.id)
		})
		return pagedList{name: "ListFavoriteManagers", want: idList(rows, func(r named) string { return r.id }),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListFavoriteManagers(ctx, connect.NewRequest(&v1.ListFavoriteManagersRequest{Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Users, func(x *v1.UserRef) string { return x.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	cases["ListFavoriteVips"] = func(t *testing.T) pagedList {
		h, db := newUserHandler(t)
		owner := mkUser(t, db, uid(900), "擁有者", user.RoleOrganizer)
		ctx := fixtures.AuthContext(owner)
		names := []string{"bravo", "alpha", "bravo", "alpha", "charlie", "bravo"}
		type named struct{ id, name string }
		var rows []named
		for i := len(names) - 1; i >= 0; i-- { // the highest ID first
			u := mkUser(t, db, uid(i+1), names[i], user.RoleUser)
			fixtures.FavoriteVip(t, db, owner.ID, u.ID)
			rows = append(rows, named{u.ID, names[i]})
		}
		slices.SortFunc(rows, func(a, b named) int {
			if c := strings.Compare(a.name, b.name); c != 0 {
				return c
			}
			return strings.Compare(a.id, b.id)
		})
		return pagedList{name: "ListFavoriteVips", want: idList(rows, func(r named) string { return r.id }),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListFavoriteVips(ctx, connect.NewRequest(&v1.ListFavoriteVipsRequest{Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Users, func(x *v1.UserRef) string { return x.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	cases["ListGroupBuyVips"] = func(t *testing.T) pagedList {
		db, h, ctx := newGBHandler(t)
		gb := createGBProto(t, h, ctx, settingsProto())
		names := []string{"bravo", "alpha", "bravo", "alpha", "charlie", "bravo"}
		type named struct{ id, name string }
		var rows []named
		for i := len(names) - 1; i >= 0; i-- { // the highest ID first
			u := mkUser(t, db, uid(i+1), names[i], user.RoleUser)
			exec(t, db, `INSERT INTO group_buy_vips (group_buy_id, user_id) VALUES (?, ?)`, gb.Id, u.ID)
			rows = append(rows, named{u.ID, names[i]})
		}
		slices.SortFunc(rows, func(a, b named) int {
			if c := strings.Compare(a.name, b.name); c != 0 {
				return c
			}
			return strings.Compare(a.id, b.id)
		})
		return pagedList{name: "ListGroupBuyVips", want: idList(rows, func(r named) string { return r.id }),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListGroupBuyVips(ctx, connect.NewRequest(&v1.ListGroupBuyVipsRequest{GroupBuyId: gb.Id, Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Users, func(x *v1.UserRef) string { return x.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	cases["ListEvents"] = func(t *testing.T) pagedList {
		db, h, _ := newEventHandler(t)
		rows := pgRows(1)
		insertDescending(rows, func(r timed) { insertEvent(t, db, r, fixtures.ID("ev-creator")) })
		return pagedList{name: "ListEvents", want: orderTimed(rows, true),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListEvents(context.Background(), connect.NewRequest(&v1.ListEventsRequest{Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Events, func(x *v1.Event) string { return x.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	cases["ListManagerEvents"] = func(t *testing.T) pagedList {
		db, h, ctx := newEventHandler(t)
		rows := pgRows(1)
		insertDescending(rows, func(r timed) { insertEvent(t, db, r, fixtures.ID("ev-creator")) })
		return pagedList{name: "ListManagerEvents", want: orderTimed(rows, true),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListManagerEvents(ctx, connect.NewRequest(&v1.ListManagerEventsRequest{Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Events, func(x *v1.ManagerEvent) string { return x.Event.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	cases["ListAllEvents"] = func(t *testing.T) pagedList {
		db, h, _ := newEventHandler(t)
		admin := fixtures.AuthContext(fixtures.User(t, db, "pg01-admin", user.RoleSysAdmin))
		rows := pgRows(1)
		insertDescending(rows, func(r timed) { insertEvent(t, db, r, fixtures.ID("ev-creator")) })
		return pagedList{name: "ListAllEvents", want: orderTimed(rows, true),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListAllEvents(admin, connect.NewRequest(&v1.ListAllEventsRequest{Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Events, func(x *v1.Event) string { return x.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	cases["GetMyRegistrations"] = func(t *testing.T) pagedList {
		db, h, _ := newEventHandler(t)
		member := mkUser(t, db, uid(900), "會員", user.RoleUser)
		rows := pgRows(1)
		// One event for each registration (a member registers once per event).
		insertDescending(rows, func(r timed) {
			evID := "e" + r.id[1:]
			insertEvent(t, db, timed{evID, pgT0}, fixtures.ID("ev-creator"))
			exec(t, db, `INSERT INTO registrations (id, event_id, user_id, contact_platform, contact_handle, checkin_code, created_at)
				VALUES (?, ?, ?, 'line', '@x', ?, ?)`, r.id, evID, member.ID, strings.ReplaceAll(r.id, "-", ""), r.at)
		})
		ctx := fixtures.AuthContext(member)
		return pagedList{name: "GetMyRegistrations", want: orderTimed(rows, true),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.GetMyRegistrations(ctx, connect.NewRequest(&v1.GetMyRegistrationsRequest{Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Registrations, func(x *v1.Registration) string { return x.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	cases["ListEventRegistrations"] = func(t *testing.T) pagedList {
		db, h, ctx := newEventHandler(t)
		eventID := uid(700)
		insertEvent(t, db, timed{eventID, pgT0}, fixtures.ID("ev-creator"))
		rows := pgRows(1)
		insertDescending(rows, func(r timed) {
			u := mkUser(t, db, uidFor(r), "報名者", user.RoleUser)
			exec(t, db, `INSERT INTO registrations (id, event_id, user_id, contact_platform, contact_handle, checkin_code, created_at)
				VALUES (?, ?, ?, 'line', '@x', ?, ?)`, r.id, eventID, u.ID, strings.ReplaceAll(r.id, "-", ""), r.at)
		})
		return pagedList{name: "ListEventRegistrations", want: orderTimed(rows, false),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListEventRegistrations(ctx, connect.NewRequest(&v1.ListEventRegistrationsRequest{EventId: eventID, Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Registrations, func(x *v1.Registration) string { return x.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	// The group buys: created through the handler, then given the times and
	// written from the highest ID to the lowest.
	groupBuys := func(t *testing.T) (*gorm.DB, *GroupBuyHandler, context.Context, []timed) {
		db, h, ctx := newGBHandler(t)
		var ids []string
		for range pgTimes {
			ids = append(ids, createGBProto(t, h, ctx, settingsProto()).Id)
		}
		rows := rewriteDescending(ids, func(id string, at time.Time) {
			exec(t, db, `UPDATE group_buys SET `+fixtures.StatusTo+`, created_at = ? WHERE id = ?`, "open", at, id)
		})
		return db, h, ctx, rows
	}

	cases["ListGroupBuys"] = func(t *testing.T) pagedList {
		_, h, _, rows := groupBuys(t)
		return pagedList{name: "ListGroupBuys", want: orderTimed(rows, true),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListGroupBuys(context.Background(), connect.NewRequest(&v1.ListGroupBuysRequest{Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.GroupBuys, func(x *v1.GroupBuy) string { return x.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	cases["ListManagerGroupBuys"] = func(t *testing.T) pagedList {
		_, h, ctx, rows := groupBuys(t)
		return pagedList{name: "ListManagerGroupBuys", want: orderTimed(rows, true),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListManagerGroupBuys(ctx, connect.NewRequest(&v1.ListManagerGroupBuysRequest{Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.GroupBuys, func(x *v1.ManagerGroupBuy) string { return x.GroupBuy.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	cases["ListAllGroupBuys"] = func(t *testing.T) pagedList {
		db, h, _, rows := groupBuys(t)
		admin := fixtures.AuthContext(fixtures.User(t, db, "pg01-admin", user.RoleSysAdmin))
		return pagedList{name: "ListAllGroupBuys", want: orderTimed(rows, true),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListAllGroupBuys(admin, connect.NewRequest(&v1.ListAllGroupBuysRequest{Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.GroupBuys, func(x *v1.GroupBuy) string { return x.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	cases["ListGroupBuyOrders"] = func(t *testing.T) pagedList {
		db, h, ctx := newGBHandler(t)
		gb := createGBProto(t, h, ctx, settingsProto())
		rows := pgRows(1)
		insertDescending(rows, func(r timed) {
			u := mkUser(t, db, uidFor(r), "買家", user.RoleUser)
			orderrow.InsertAt(t, db, r.id, gb.Id, u.ID, r.at)
		})
		return pagedList{name: "ListGroupBuyOrders", want: orderTimed(rows, false),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListGroupBuyOrders(ctx, connect.NewRequest(&v1.ListGroupBuyOrdersRequest{GroupBuyId: gb.Id, Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Orders, func(x *v1.Order) string { return x.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	cases["GetMyOrders"] = func(t *testing.T) pagedList {
		db, h, ctx := newGBHandler(t)
		member := mkUser(t, db, uid(900), "會員", user.RoleUser)
		rows := pgRows(1)
		insertDescending(rows, func(r timed) {
			gb := createGBProto(t, h, ctx, settingsProto())
			orderrow.InsertAt(t, db, r.id, gb.Id, member.ID, r.at)
		})
		mctx := fixtures.AuthContext(member)
		return pagedList{name: "GetMyOrders", want: orderTimed(rows, true),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.GetMyOrders(mctx, connect.NewRequest(&v1.GetMyOrdersRequest{Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Orders, func(x *v1.Order) string { return x.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	cases["ListAnnouncements"] = func(t *testing.T) pagedList {
		db := pgtest.New(t)
		h := newUserHandlerOn(db, WithAnnouncements(service.NewAnnouncementService(
			postgres.NewAnnouncementRepository(db), clock.New(userHandlerT0).Now)))
		admin := mkUser(t, db, uid(900), "管理員", user.RoleSysAdmin)
		type ann struct {
			id     string
			pinned bool
			starts time.Time
		}
		var rows []ann
		for n := 6; n >= 1; n-- { // the highest ID first
			a := ann{uid(n), n <= 3, userHandlerT0.Add(-time.Duration(n%2+1) * time.Hour)}
			rows = append(rows, a)
			exec(t, db, `INSERT INTO announcements (id, title, pinned, starts_at, created_by) VALUES (?, '公告', ?, ?, ?)`,
				a.id, a.pinned, a.starts, admin.ID)
		}
		slices.SortFunc(rows, func(a, b ann) int {
			if a.pinned != b.pinned {
				if a.pinned {
					return -1
				}
				return 1
			}
			if c := b.starts.Compare(a.starts); c != 0 {
				return c
			}
			return strings.Compare(a.id, b.id)
		})
		return pagedList{name: "ListAnnouncements", want: idList(rows, func(a ann) string { return a.id }),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListAnnouncements(context.Background(), connect.NewRequest(&v1.ListAnnouncementsRequest{Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Announcements, func(x *v1.Announcement) string { return x.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	cases["ListUsers"] = func(t *testing.T) pagedList {
		h, db := newUserHandler(t)
		// Every user has the same created_at, so only the ID orders them.
		var want []string
		var admin *user.User
		for n := 6; n >= 0; n-- { // the highest ID first; uid(0) is the sysadmin
			role := user.RoleUser
			if n == 0 {
				role = user.RoleSysAdmin
			}
			u := mkUser(t, db, uid(n), fmt.Sprintf("使用者%d", n), role)
			if n == 0 {
				admin = u
			}
			want = append([]string{u.ID}, want...)
		}
		ctx := fixtures.AuthContext(admin)
		return pagedList{name: "ListUsers", want: want,
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListUsers(ctx, connect.NewRequest(&v1.ListUsersRequest{Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Users, func(x *v1.AdminUser) string { return x.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	// A member's proposals, and every proposal of a group buy: the waiting
	// ones oldest first, then the decided ones newest first.
	proposals := func(t *testing.T, decided int) (*GroupBuyHandler, context.Context, context.Context, string, []timed) {
		db, h, ctx := newGBHandler(t)
		gb := createGBProto(t, h, ctx, settingsProto())
		setGBStatus(t, db, gb.Id, "open")
		member := mkUser(t, db, uid(900), "提出者", user.RoleUser)
		rows := pgRows(1)
		isDecided := map[string]bool{}
		for _, r := range rows[:decided] {
			isDecided[r.id] = true
		}
		insertDescending(rows, func(r timed) {
			status, by, at := "pending", any(nil), any(nil)
			if isDecided[r.id] {
				status, by, at = "rejected", member.ID, r.at
			}
			require.NoError(t, db.Exec(`INSERT INTO proposals (id, group_buy_id, user_id, name, price_original, source_currency,
					quantity, status, decided_by, decided_at, created_at, updated_at)
				VALUES (?, ?, ?, 'n', 1, 'JPY', 1, ?, ?, ?, ?, ?)`, r.id, gb.Id, member.ID, status, by, at, r.at, r.at).Error)
		})
		return h, ctx, fixtures.AuthContext(member), gb.Id, rows
	}
	cases["ListMyProposals"] = func(t *testing.T) pagedList {
		h, _, member, id, rows := proposals(t, 0)
		return pagedList{name: "ListMyProposals", want: orderTimed(rows, true),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListMyProposals(member, connect.NewRequest(&v1.ListMyProposalsRequest{GroupBuyId: id, Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Proposals, func(x *v1.Proposal) string { return x.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}
	cases["ListProposals"] = func(t *testing.T) pagedList {
		h, org, _, id, rows := proposals(t, 3)
		return pagedList{name: "ListProposals", want: append(orderTimed(rows[3:], false), orderTimed(rows[:3], true)...),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListProposals(org, connect.NewRequest(&v1.ListProposalsRequest{GroupBuyId: id, Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Proposals, func(x *v1.Proposal) string { return x.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	cases["ListPastBundles"] = func(t *testing.T) pagedList {
		db, h, ctx := newGBHandler(t)
		creator := createGBProto(t, h, ctx, settingsProto()) // has no bundle of its own
		rows := pgRows(1)
		insertDescending(rows, func(r timed) {
			exec(t, db, `INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate, created_at)
				SELECT ?, creator_id, 'g', 'JPY', 0.2, ? FROM group_buys WHERE id = ?`, r.id, r.at, creator.Id)
			exec(t, db, `INSERT INTO products (id, group_buy_id, name, price_original, price_final, bundle_opening, bundle_max)
				VALUES (?, ?, '盒玩', 1, 1, 'members', 1)`, r.id, r.id)
		})
		return pagedList{name: "ListPastBundles", want: orderTimed(rows, true),
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListPastBundles(ctx, connect.NewRequest(&v1.ListPastBundlesRequest{Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Bundles, func(x *v1.PastBundle) string { return x.ProductId }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	// Bundles go by their product's place, then by number: the numbers here
	// run against the IDs, and the second product's come last.
	cases["ListBundles"] = func(t *testing.T) pagedList {
		db, h, ctx := newGBHandler(t)
		gb := createGBProto(t, h, ctx, settingsProto())
		owner := mkUser(t, db, uid(900), "owner", user.RoleUser)
		var want []string
		for place, productID := range []string{uid(802), uid(801)} {
			exec(t, db, `INSERT INTO products (id, group_buy_id, name, price_original, price_final, bundle_opening, bundle_max, sort_order)
				VALUES (?, ?, ?, 1, 1, 'members', 9, ?)`, productID, gb.Id, productID, place)
			for n := 1; n <= 3; n++ {
				id := uid(810 + place*10 + 4 - n)
				exec(t, db, `INSERT INTO bundles (id, product_id, number, owner_id, self_opened, created_at) VALUES (?, ?, ?, ?, false, now())`, id, productID, n, owner.ID)
				want = append(want, id)
			}
		}
		return pagedList{name: "ListBundles", want: want,
			read: func(p *v1.Page) ([]string, int32, error) {
				r, err := h.ListBundles(ctx, connect.NewRequest(&v1.ListBundlesRequest{GroupBuyId: gb.Id, Page: p}))
				if err != nil {
					return nil, 0, err
				}
				return idList(r.Msg.Bundles, func(x *v1.Bundle) string { return x.Id }), r.Msg.PageInfo.GetTotal(), nil
			}}
	}

	for _, name := range pgListRPCs() {
		build, ok := cases[name]
		if !assert.True(t, ok, "%s is a list RPC with no row in TestRule_PG01_ListsArePaged", name) {
			continue
		}
		t.Run(name, func(t *testing.T) { checkPaged(t, build(t)) })
	}
	for name := range cases {
		assert.Contains(t, pgListRPCs(), name, "a row for an RPC that is not a list RPC")
	}

	// No limit is 50 rows and the cap is 200 (common.proto Page).
	t.Run("default limit and cap", func(t *testing.T) {
		db, h, ctx := newGBHandler(t)
		exec(t, db, `INSERT INTO spec_templates (id, name, spec_names, created_at)
			SELECT gen_random_uuid(), 'bulk ' || g, '{x}', ? FROM generate_series(1, 205) g`, pgT0)
		for _, c := range []struct {
			page *v1.Page
			want int
		}{
			{nil, 50}, {&v1.Page{}, 50}, {&v1.Page{Limit: 7}, 7}, {&v1.Page{Limit: 200}, 200},
			{&v1.Page{Limit: 1000}, 200}, {&v1.Page{Limit: 1000, Offset: 200}, 5},
		} {
			r, err := h.ListSpecTemplates(ctx, connect.NewRequest(&v1.ListSpecTemplatesRequest{Page: c.page}))
			require.NoError(t, err)
			assert.Len(t, r.Msg.Templates, c.want, "page %v", c.page)
			assert.Equal(t, int32(205), r.Msg.PageInfo.GetTotal(), "page %v", c.page)
		}
	})
}

// GetMyOrders sorts the orders again, so it cannot show the order of
// ListUserOrders; GetMyTodos lists in that order ("newest order first, then by
// order ID", A-15) and shows it.
func TestRule_PG01_MyOrdersOrderIsNewestThenID(t *testing.T) {
	db, h, ctx := newGBHandler(t)
	member := mkUser(t, db, uid(900), "會員", user.RoleUser)
	rows := pgRows(1)
	gbOf := map[string]string{}
	insertDescending(rows, func(r timed) {
		settings := settingsProto()
		settings.PickupTiming = v1.PickupTiming_PICKUP_TIMING_AT_ORDER // no pickup chosen: a todo each
		gb := createGBProto(t, h, ctx, settings)
		setGBStatus(t, db, gb.Id, "open")
		gbOf[r.id] = gb.Id
		orderrow.InsertAt(t, db, r.id, gb.Id, member.ID, r.at)
	})
	uh := newUserHandlerOn(db, WithHome(service.NewHomeService(service.NewGroupBuyService(
		postgres.NewGroupBuyRepository(db), clock.New(handlerT0).Now), nil), testImages))
	resp, err := uh.GetMyTodos(fixtures.AuthContext(member), connect.NewRequest(&v1.GetMyTodosRequest{}))
	require.NoError(t, err)
	var want []string
	for _, id := range orderTimed(rows, true) {
		want = append(want, gbOf[id])
	}
	got := idList(resp.Msg.Todos, func(x *v1.Todo) string { return x.GroupBuyId })
	assert.Equal(t, want, got, "one todo per order, newest first, then by order ID")
}

// Every list RPC takes a Page and returns a PageInfo (PG-01): a new List* RPC
// without them fails here.
func TestRule_PG01_EveryListRPCHasPageAndPageInfo(t *testing.T) {
	var checked []string
	protoregistry.GlobalFiles.RangeFilesByPackage("buygo.v1", func(fd protoreflect.FileDescriptor) bool {
		services := fd.Services()
		for i := range services.Len() {
			methods := services.Get(i).Methods()
			for j := range methods.Len() {
				m := methods.Get(j)
				name := string(m.Name())
				if !strings.HasPrefix(name, "List") && name != "GetMyOrders" && name != "GetMyRegistrations" {
					continue
				}
				checked = append(checked, name)
				page := m.Input().Fields().ByName("page")
				if assert.NotNil(t, page, "%s: the request has no page field", name) {
					assert.Equal(t, protoreflect.FullName("buygo.v1.Page"), page.Message().FullName(), "%s: page", name)
				}
				info := m.Output().Fields().ByName("page_info")
				if assert.NotNil(t, info, "%s: the response has no page_info field", name) {
					assert.Equal(t, protoreflect.FullName("buygo.v1.PageInfo"), info.Message().FullName(), "%s: page_info", name)
				}
			}
		}
		return true
	})
	assert.Len(t, checked, 23, "the RPCs found: %v", checked)
}
