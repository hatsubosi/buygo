package service_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/account"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/orderrow"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// accEnv is an open shop and an event service on one database, with the
// account service under test.
type accEnv struct {
	*shop
	events   *service.EventService
	accounts *service.AccountService
	users    *postgres.UserRepository
	logins   *service.IdentityLoginService
	svcUsers *service.UserService
	admin    *user.User
}

func newAccEnv(t *testing.T) *accEnv {
	t.Helper()
	sh := newShop(t)
	users := postgres.NewUserRepository(sh.db)
	identities := postgres.NewIdentityRepository(sh.db)
	tokens := postgres.NewAccessTokenRepository(sh.db)
	sessions := service.NewSessionService(users, postgres.NewSessionRepository(sh.db), tokens, sh.clk.Now)
	return &accEnv{
		shop:     sh,
		events:   service.NewEventService(postgres.NewEventRepository(sh.db), sh.clk.Now),
		accounts: service.NewAccountService(postgres.NewAccountRepository(sh.db), sh.clk.Now),
		users:    users,
		logins:   service.NewIdentityLoginService(users, identities, sh.clk.Now),
		svcUsers: service.NewUserService(users, identities, tokens, postgres.NewManagementRepository(sh.db),
			postgres.NewUserAdminRepository(sh.db), sessions, sh.clk.Now),
		admin: fixtures.User(t, sh.db, "acc-admin", user.RoleSysAdmin),
	}
}

func (e *accEnv) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	require.NoError(t, e.db.Exec(sql, args...).Error)
}

func (e *accEnv) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, e.db.Raw(sql, args...).Scan(&n).Error)
	return n
}

// settle makes the order delivered and paid in full.
func (e *accEnv) settle(t *testing.T, ctx context.Context, orderID string) {
	t.Helper()
	e.exec(t, `UPDATE order_items SET status = 'delivered' WHERE order_id = ?`, orderID)
	v, err := e.svc.GetMyGroupBuyOrder(ctx, e.gb.ID)
	require.NoError(t, err)
	fixtures.Payment(t, e.db, uuid.NewString(), fixtures.PaymentRow{OrderID: orderID, Method: orderrow.MethodTransfer, AccountLast5: "40213",
		Status: orderrow.PaymentConfirmed, Amount: v.Amounts.Summary.Payable, RecordedBy: v.Order.UserID, ConfirmedBy: e.org.ID})
}

// openEvent creates an open event of org that ends a month from now.
func (e *accEnv) openEvent(t *testing.T, ctx context.Context) string {
	t.Helper()
	v, err := e.events.CreateEvent(ctx, withEvent(func(in *service.EventInput) {
		in.Settings.StartTime = e.clk.Now().Add(30 * 24 * time.Hour)
		in.Settings.EndTime = in.Settings.StartTime.Add(time.Hour)
	}))
	require.NoError(t, err)
	e.exec(t, `UPDATE events SET `+fixtures.StatusTo+` WHERE id = ?`, lifecycle.Open.Text(), v.Event.ID)
	return v.Event.ID
}

func (e *accEnv) register(t *testing.T, ctx context.Context, eventID string) *service.RegistrationView {
	t.Helper()
	ev, err := e.events.GetEvent(ctx, eventID)
	require.NoError(t, err)
	v, _, err := e.events.SaveMyRegistration(ctx, service.SaveMyRegistrationInput{EventID: eventID, NoticeAgreed: true,
		Items:   []service.RegistrationItemInput{{EventItemID: ev.Event.Items[1].ID, Quantity: 1}},
		Contact: service.ContactInput{Platform: "discord", Handle: "member#1", Note: "坐前面"}})
	require.NoError(t, err)
	return v
}

func (e *accEnv) blockers(t *testing.T, ctx context.Context) []account.Blocker {
	t.Helper()
	got, err := e.accounts.GetMyDeletionBlockers(ctx)
	require.NoError(t, err)
	return got
}

// without is every column of the row but the named ones, as JSON.
const without = `SELECT COALESCE(jsonb_agg(to_jsonb(r) - ?::text[] ORDER BY r.id), '[]')::text FROM `

func TestRule_AU15_DeleteMeClearsPersonalData(t *testing.T) {
	e := newAccEnv(t)
	me, ctx := e.buyer(t)
	bystander, bystanderCtx := e.buyer(t)
	e.exec(t, `UPDATE users SET role = 'organizer', email = 'me@example.com', avatar_url = 'https://img.example/me.png',
		default_contact_platform = 'line', default_contact_handle = '@me' WHERE id = ?`, me.ID)
	me.Role = user.RoleOrganizer
	ctx = fixtures.AuthContext(me)

	// An order, delivered and paid, and the bystander's beside it.
	in := e.order(want(e.s, 2))
	in.Pickup = &service.PickupInput{Type: groupbuy.PickupTypeHome, RecipientName: "王小明", RecipientPhone: "0912345678", Address: "台北市中山區 1 號"}
	in.Contact.Note = "請放管理室"
	orderID := e.save(t, ctx, in).Order.ID
	e.exec(t, `UPDATE orders SET store_brand = '7-ELEVEN', store_name = '松江門市', pickup_external_url = 'https://store.example/1' WHERE id = ?`, orderID)
	e.exec(t, `INSERT INTO order_adjustments (id, order_id, label, amount, created_by) VALUES (?, ?, '運費補差額', 30, ?)`, uuid.NewString(), orderID, e.org.ID)
	e.settle(t, ctx, orderID)
	otherID := e.save(t, bystanderCtx, in).Order.ID
	e.settle(t, bystanderCtx, otherID)
	// Payments the organizer turned down, each with the sentence written to the person.
	fixtures.Payment(t, e.db, "my-rejected", fixtures.PaymentRow{OrderID: orderID, Status: orderrow.PaymentRejected, Method: orderrow.MethodTransfer,
		AccountLast5: "11111", Amount: 100, RecordedBy: me.ID, ConfirmedBy: e.org.ID, RejectReason: "查無這筆匯款"})
	fixtures.Payment(t, e.db, "other-rejected", fixtures.PaymentRow{OrderID: otherID, Status: orderrow.PaymentRejected, Method: orderrow.MethodTransfer,
		AccountLast5: "22222", Amount: 100, RecordedBy: bystander.ID, ConfirmedBy: e.org.ID, RejectReason: "金額不符"})

	// A registration of an event that is over.
	orgEvent := e.openEvent(t, e.orgCtx)
	reg := e.register(t, ctx, orgEvent).Registration
	fixtures.RegistrationPayment(t, e.db, "reg-pay", reg.ID, fixtures.PaymentRow{Status: "confirmed", Method: "transfer", AccountLast5: "77777",
		Amount: 500, RecordedBy: me.ID, ConfirmedBy: e.org.ID, PaidAt: e.clk.Now()})
	fixtures.RegistrationPayment(t, e.db, "reg-rejected", reg.ID, fixtures.PaymentRow{Status: orderrow.PaymentRejected, Method: orderrow.MethodTransfer,
		AccountLast5: "33333", Amount: 500, RecordedBy: me.ID, ConfirmedBy: e.org.ID, RejectReason: "請重新匯款"})

	// What they ran, archived, with their own bank account in it.
	mine := newShopIn(t, e.db, "mine")
	e.exec(t, `UPDATE group_buys SET creator_id = ?, organizer_contacts = '[{"label":"我","platform":"line","handle":"@me"}]',
		transfer_instructions = '郵局 700', payment_transfer_enabled = true WHERE id = ?`, me.ID, mine.gb.ID)
	e.exec(t, `UPDATE group_buys SET `+fixtures.StatusTo+` WHERE id = ?`, "archived", mine.gb.ID)
	myEvent := e.openEvent(t, ctx)
	e.exec(t, `UPDATE events SET organizer_contacts = '[{"label":"我","platform":"line","handle":"@me"}]' WHERE id = ?`, myEvent)
	e.exec(t, `UPDATE events SET `+fixtures.StatusTo+` WHERE id = ?`, "archived", myEvent)

	// Logins, sessions, tokens, manager seats, favourite lists both ways.
	e.exec(t, `INSERT INTO user_identities (id, user_id, provider, subject) VALUES (?, ?, 'google', 'g-1')`, uuid.NewString(), me.ID)
	e.exec(t, `INSERT INTO sessions (id, token_hash, user_id, created_at, last_seen_at, expires_at) VALUES (?, 'h', ?, now(), now(), now())`, uuid.NewString(), me.ID)
	e.exec(t, `INSERT INTO access_tokens (id, user_id, name, token_hash, expires_at) VALUES (?, ?, 'ai', 'h', now())`, uuid.NewString(), me.ID)
	fixtures.GroupBuyManager(t, e.db, e.gb.ID, me.ID)
	fixtures.EventManager(t, e.db, orgEvent, me.ID)
	fixtures.FavoriteManager(t, e.db, me.ID, bystander.ID)
	fixtures.FavoriteManager(t, e.db, e.org.ID, me.ID)
	fixtures.FavoriteManager(t, e.db, e.org.ID, bystander.ID)

	// Tracking numbers: an overseas one and the bystander's stay (TN-07); mine go.
	e.addTN(t, e.overseasTN(), "JP-1", "第 1 箱")
	e.addTN(t, domesticTN(orderID), "TW-MINE", "黑貓")
	e.addTN(t, domesticTN(otherID), "TW-THEIRS", "黑貓")

	clearedOrder := `{contact_platform,contact_handle,note,recipient_name,recipient_phone,address,store_brand,store_name,pickup_external_url}`
	kept := func() []string {
		return []string{
			rowsJSON(t, e.db, without+`orders r WHERE id = ?`, clearedOrder, orderID),
			rowsJSON(t, e.db, without+`orders r WHERE id = ?`, "{}", otherID),
			rowsJSON(t, e.db, without+`order_items r`, "{}"),
			rowsJSON(t, e.db, without+`payments r WHERE recorded_by = ?`, "{account_last5,reject_reason}", me.ID),
			rowsJSON(t, e.db, without+`order_adjustments r`, "{}"),
			rowsJSON(t, e.db, without+`tracking_numbers r WHERE order_id IS NULL OR order_id = ?`, "{}", otherID),
			rowsJSON(t, e.db, without+`payments r WHERE recorded_by = ?`, "{}", bystander.ID),
			rowsJSON(t, e.db, without+`registrations r`, `{contact_platform,contact_handle,note}`),
			rowsJSON(t, e.db, without+`group_buys r`, `{organizer_contacts,transfer_instructions}`),
			rowsJSON(t, e.db, without+`group_buys r WHERE id = ?`, "{}", e.gb.ID),
			rowsJSON(t, e.db, without+`events r`, `{organizer_contacts,transfer_instructions}`),
			rowsJSON(t, e.db, without+`events r WHERE id = ?`, "{}", orgEvent),
			rowsJSON(t, e.db, without+`users r WHERE id <> ?`, "{}", me.ID),
		}
	}
	before := kept()

	e.clk.Advance(60 * 24 * time.Hour)
	require.Empty(t, e.blockers(t, ctx))
	require.NoError(t, e.accounts.DeleteMe(ctx, me.DisplayName))

	assert.Equal(t, before, kept(), "everything else stays as it was")

	var u struct {
		DisplayName, Role                                              string
		AvatarURL, Email, DefaultContactPlatform, DefaultContactHandle *string
		DeletedAt                                                      *time.Time
	}
	require.NoError(t, e.db.Raw(`SELECT * FROM users WHERE id = ?`, me.ID).Scan(&u).Error)
	assert.Equal(t, "已刪除的使用者", u.DisplayName)
	assert.Equal(t, "user", u.Role)
	assert.Nil(t, u.AvatarURL)
	assert.Nil(t, u.Email)
	assert.Nil(t, u.DefaultContactPlatform)
	assert.Nil(t, u.DefaultContactHandle)
	require.NotNil(t, u.DeletedAt)
	assert.True(t, u.DeletedAt.Equal(e.clk.Now()), "the time comes from the injected clock")

	assert.Equal(t, 1, e.count(t, `SELECT count(*) FROM orders WHERE id = ? AND contact_platform = 'other' AND contact_handle = '已刪除' AND note IS NULL
		AND recipient_name IS NULL AND recipient_phone IS NULL AND address IS NULL AND store_brand IS NULL AND store_name IS NULL AND pickup_external_url IS NULL`, orderID))
	assert.Equal(t, 1, e.count(t, `SELECT count(*) FROM registrations WHERE id = ? AND contact_platform = 'other' AND contact_handle = '已刪除' AND note IS NULL`, reg.ID))
	assert.Zero(t, e.count(t, `SELECT count(*) FROM payments WHERE (order_id = ? OR registration_id = ?) AND account_last5 IS NOT NULL`, orderID, reg.ID))
	assert.Zero(t, e.count(t, `SELECT count(*) FROM payments WHERE (order_id = ? OR registration_id = ?) AND reject_reason IS NOT NULL`, orderID, reg.ID), "the sentences to the person are cleared")
	assert.Equal(t, 2, e.count(t, `SELECT count(*) FROM payments WHERE status = 'rejected' AND recorded_by = ?`, me.ID), "the rejected payments themselves stay")
	assert.Equal(t, 1, e.count(t, `SELECT count(*) FROM payments WHERE order_id = ? AND reject_reason = '金額不符'`, otherID), "another person's reason is untouched")
	assert.Zero(t, e.count(t, `SELECT count(*) FROM tracking_numbers WHERE order_id = ?`, orderID), "my domestic numbers go with my recipient data")
	assert.Equal(t, 1, e.count(t, `SELECT count(*) FROM order_adjustments WHERE order_id = ? AND label = '運費補差額' AND amount = 30`, orderID), "the adjustment's label stays with its amount")
	for _, table := range []string{"group_buys", "events"} {
		assert.Equal(t, 1, e.count(t, `SELECT count(*) FROM `+table+` WHERE creator_id = ? AND organizer_contacts = '[]' AND transfer_instructions IS NULL`, me.ID), table)
	}
	for _, table := range []string{"user_identities", "sessions", "access_tokens", "group_buy_managers", "event_managers", "favorite_managers"} {
		assert.Zero(t, e.count(t, `SELECT count(*) FROM `+table+` WHERE user_id = ?`, me.ID), table)
	}
	assert.Zero(t, e.count(t, `SELECT count(*) FROM favorite_managers WHERE owner_id = ?`, me.ID))
	assert.Equal(t, 1, e.count(t, `SELECT count(*) FROM favorite_managers WHERE owner_id = ?`, e.org.ID), "other people's lists keep their other entries")
}

func TestRule_AU16_DeletionBlockedByOpenBusiness(t *testing.T) {
	e := newAccEnv(t)
	me, ctx := e.buyer(t)
	require.Empty(t, e.blockers(t, ctx), "nothing yet")

	blockedBy := func(want ...account.Blocker) {
		t.Helper()
		assert.Equal(t, want, e.blockers(t, ctx))
		requireReason(t, e.accounts.DeleteMe(ctx, me.DisplayName), service.ErrFailedPrecondition, domainerr.ReasonDeletionBlocked)
		assert.Equal(t, 1, e.count(t, `SELECT count(*) FROM users WHERE id = ? AND deleted_at IS NULL`, me.ID))
	}
	notReceived := account.Blocker{Kind: account.OrderNotReceived, GroupBuyID: e.gb.ID, Title: e.gb.Title}
	notPaid := account.Blocker{Kind: account.OrderNotPaid, GroupBuyID: e.gb.ID, Title: e.gb.Title}

	orderID := e.save(t, ctx, e.order(want(e.s, 1), want(e.m, 1))).Order.ID
	blockedBy(notReceived, notPaid)

	// Delivered or failed is done; what is owed is the delivered item.
	e.setItemStatus(t, orderID, e.s.ID, "delivered")
	e.setItemStatus(t, orderID, e.m.ID, "failed")
	blockedBy(notPaid)

	v, err := e.svc.GetMyGroupBuyOrder(ctx, e.gb.ID)
	require.NoError(t, err)
	pay := func(name, status string, amount int64) {
		fixtures.Payment(t, e.db, name, fixtures.PaymentRow{OrderID: orderID, Status: status, Amount: amount, RecordedBy: me.ID,
			ConfirmedBy: map[string]string{"confirmed": e.org.ID}[status]})
	}
	pay("part", "confirmed", v.Amounts.Summary.Payable-1)
	pay("reported", "pending", 1)
	blockedBy(notPaid) // reported is not confirmed yet
	pay("rest", "confirmed", 1)
	assert.Empty(t, e.blockers(t, ctx))
	pay("too-much", "confirmed", 50)
	assert.Empty(t, e.blockers(t, ctx), "overpaid does not block")

	// An unpaid order of an archived group buy does not block for ever.
	e.exec(t, `DELETE FROM payments WHERE order_id = ?`, orderID)
	e.setItemStatus(t, orderID, e.s.ID, "unordered")
	blockedBy(notReceived, notPaid)
	e.exec(t, `UPDATE group_buys SET `+fixtures.StatusTo+` WHERE id = ?`, "archived", e.gb.ID)
	assert.Empty(t, e.blockers(t, ctx))

	// A registration blocks until the event ends, or is archived.
	evID := e.openEvent(t, e.orgCtx)
	e.register(t, ctx, evID)
	notEnded := account.Blocker{Kind: account.RegistrationNotEnded, EventID: evID, Title: "春季講座"}
	blockedBy(notEnded)
	start := e.clk.Now()
	e.clk.Set(start.Add(30*24*time.Hour + time.Hour - time.Second))
	blockedBy(notEnded)
	e.clk.Set(start.Add(30*24*time.Hour + time.Hour))
	assert.Empty(t, e.blockers(t, ctx), "the end itself is over")
	e.clk.Set(start)
	e.exec(t, `UPDATE events SET `+fixtures.StatusTo+` WHERE id = ?`, "archived", evID)
	assert.Empty(t, e.blockers(t, ctx))

	// What they run blocks in every status but archived.
	e.exec(t, `UPDATE group_buys SET creator_id = ? WHERE id = ?`, me.ID, e.gb.ID)
	e.exec(t, `UPDATE events SET creator_id = ? WHERE id = ?`, me.ID, evID)
	assert.Empty(t, e.blockers(t, ctx))
	e.exec(t, `DELETE FROM orders`)
	e.exec(t, `DELETE FROM registrations`)
	ownGB := account.Blocker{Kind: account.GroupBuyNotArchived, GroupBuyID: e.gb.ID, Title: e.gb.Title}
	ownEvent := account.Blocker{Kind: account.EventNotArchived, EventID: evID, Title: "春季講座"}
	for _, st := range []string{"draft", "open", "closed"} {
		e.exec(t, `UPDATE group_buys SET `+fixtures.StatusTo+` WHERE id = ?`, st, e.gb.ID)
		e.exec(t, `UPDATE events SET `+fixtures.StatusTo+` WHERE id = ?`, st, evID)
		blockedBy(ownGB, ownEvent)
	}

	// Managing someone else's does not block.
	e.exec(t, `UPDATE group_buys SET creator_id = ?`, e.org.ID)
	e.exec(t, `UPDATE events SET creator_id = ?`, e.org.ID)
	fixtures.GroupBuyManager(t, e.db, e.gb.ID, me.ID)
	fixtures.EventManager(t, e.db, evID, me.ID)
	assert.Empty(t, e.blockers(t, ctx))
	assert.NoError(t, e.accounts.DeleteMe(ctx, me.DisplayName))
}

func TestRule_AU17_WhoCanDeleteThemselves(t *testing.T) {
	e := newAccEnv(t)
	me, ctx := e.buyer(t)
	alive := func(u *user.User) {
		t.Helper()
		assert.Equal(t, 1, e.count(t, `SELECT count(*) FROM users WHERE id = ? AND deleted_at IS NULL`, u.ID))
	}

	_, err := e.accounts.GetMyDeletionBlockers(context.Background())
	assert.ErrorIs(t, err, service.ErrUnauthorized)
	assert.ErrorIs(t, e.accounts.DeleteMe(context.Background(), me.DisplayName), service.ErrUnauthorized)

	for _, name := range []string{"", me.DisplayName + "x", "已刪除的使用者"} {
		assert.ErrorIs(t, e.accounts.DeleteMe(ctx, name), service.ErrInvalidArgument, "%q", name)
	}
	alive(me)

	token := auth.NewContext(context.Background(), auth.Identity{UserID: me.ID, Role: user.RoleUser, ViaToken: true})
	assert.ErrorIs(t, e.accounts.DeleteMe(token, me.DisplayName), service.ErrPermissionDenied)
	alive(me)

	adminCtx := fixtures.AuthContext(e.admin)
	assert.Equal(t, []account.Blocker{{Kind: account.Sysadmin}}, e.blockers(t, adminCtx))
	requireReason(t, e.accounts.DeleteMe(adminCtx, e.admin.DisplayName), service.ErrFailedPrecondition, domainerr.ReasonDeletionBlocked)
	alive(e.admin)
	// The stored role decides, not the one the request came in with.
	stale := *e.admin
	stale.Role = user.RoleUser
	requireReason(t, e.accounts.DeleteMe(fixtures.AuthContext(&stale), e.admin.DisplayName), service.ErrFailedPrecondition, domainerr.ReasonDeletionBlocked)
	alive(e.admin)

	require.NoError(t, e.users.Suspend(context.Background(), me.ID, e.clk.Now()))
	assert.ErrorIs(t, e.accounts.DeleteMe(ctx, me.DisplayName), service.ErrPermissionDenied)
	alive(me)
	require.NoError(t, e.users.Unsuspend(context.Background(), me.ID))

	require.NoError(t, e.accounts.DeleteMe(ctx, "  "+me.DisplayName+" "))
	assert.ErrorIs(t, e.accounts.DeleteMe(ctx, "已刪除的使用者"), service.ErrUnauthorized, "only once")
}

func TestRule_AU18_DeletedUserIsGone(t *testing.T) {
	e := newAccEnv(t)
	bg := context.Background()
	profile := service.ExternalProfile{Subject: "g-1", DisplayName: "小明", Email: "me@example.com"}
	me, err := e.logins.Login(bg, user.ProviderGoogle, profile)
	require.NoError(t, err)
	ctx := fixtures.AuthContext(me)
	orderID := e.save(t, ctx, e.order(want(e.s, 1))).Order.ID
	e.settle(t, ctx, orderID)
	token, err := service.NewSessionService(e.users, postgres.NewSessionRepository(e.db), postgres.NewAccessTokenRepository(e.db), e.clk.Now).
		CreateSession(bg, me.ID)
	require.NoError(t, err)
	require.NoError(t, e.accounts.DeleteMe(ctx, "小明"))

	sessions := service.NewSessionService(e.users, postgres.NewSessionRepository(e.db), postgres.NewAccessTokenRepository(e.db), e.clk.Now)
	got, err := sessions.AuthenticateSession(bg, token)
	require.NoError(t, err)
	assert.Nil(t, got, "the old cookie signs nobody in")

	again, err := e.logins.Login(bg, user.ProviderGoogle, profile)
	require.NoError(t, err)
	assert.NotEqual(t, me.ID, again.ID, "the same login is a new user")
	assert.Equal(t, "小明", again.DisplayName)
	mine, _, err := e.svc.GetMyOrders(fixtures.AuthContext(again), 0, 0)
	require.NoError(t, err)
	assert.Empty(t, mine)

	// For everyone else the old ID is nobody.
	_, err = e.svcUsers.LookupUser(e.orgCtx, me.ID)
	assert.ErrorIs(t, err, service.ErrNotFound)
	adminCtx := fixtures.AuthContext(e.admin)
	all, total, err := e.svcUsers.ListUsers(adminCtx, service.ListUsersQuery{Limit: 200})
	require.NoError(t, err)
	assert.Len(t, all, total)
	for _, u := range all {
		assert.NotEqual(t, me.ID, u.User.ID)
	}
	_, err = e.svcUsers.UpdateUserRole(adminCtx, me.ID, user.RoleSysAdmin)
	assert.ErrorIs(t, err, service.ErrNotFound)
	_, err = e.svcUsers.SetUserSuspended(adminCtx, me.ID, true)
	assert.ErrorIs(t, err, service.ErrNotFound)
	assert.ErrorIs(t, e.users.SetRole(bg, me.ID, user.RoleSysAdmin), user.ErrNotFound, "cmd/admin promote")
	_, err = e.svc.TransferGroupBuy(e.orgCtx, e.gb.ID, me.ID)
	assert.ErrorIs(t, err, service.ErrNotFound)
	evID := e.openEvent(t, e.orgCtx)
	_, err = e.events.TransferEvent(e.orgCtx, evID, me.ID)
	assert.ErrorIs(t, err, service.ErrNotFound)
	second := newShopIn(t, e.db, "second")
	contact := lineContact
	_, _, err = second.svc.AdjustOrder(second.orgCtx, service.AdjustOrderInput{GroupBuyID: second.gb.ID, UserID: me.ID,
		Items: []service.DesiredQuantity{want(second.s, 1)}, Contact: &contact})
	assert.ErrorIs(t, err, service.ErrNotFound)
	ev, err := e.events.GetEvent(e.orgCtx, evID)
	require.NoError(t, err)
	_, err = e.events.AdjustRegistration(e.orgCtx, service.AdjustRegistrationInput{EventID: evID, UserID: me.ID, Contact: &contact,
		Items: []service.RegistrationItemInput{{EventItemID: ev.Event.Items[1].ID, Quantity: 1}}})
	assert.ErrorIs(t, err, service.ErrNotFound)

	// The organizer still has the order, without the person.
	_, orders, _, err := postgres.NewGroupBuyRepository(e.db).ListOrdersForManager(bg, e.gb.ID, func(*groupbuy.GroupBuy) error { return nil })
	require.NoError(t, err)
	require.Len(t, orders, 1)
	assert.Equal(t, "已刪除的使用者", orders[0].User.DisplayName)
	assert.Equal(t, "other", orders[0].ContactPlatform)
}

// TestRule_AU19_DeletionVersusConcurrentWrites runs the deletion against one
// write of the same user at a time. Whichever wins, nothing personal is left
// behind a deleted user, and a write that lost says so.
func TestRule_AU19_DeletionVersusConcurrentWrites(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	e := newAccEnv(t)
	evID := e.openEvent(t, e.orgCtx)
	ev, err := e.events.GetEvent(e.orgCtx, evID)
	require.NoError(t, err)
	seatID := ev.Event.Items[1].ID
	repo := postgres.NewManagementRepository(e.db)
	// An event that is over but still takes registrations.
	overID := e.openEvent(t, e.orgCtx)
	ev, err = e.events.GetEvent(e.orgCtx, overID)
	require.NoError(t, err)
	overSeat := ev.Event.Items[1].ID
	helper, _ := e.buyer(t)
	sessions := service.NewSessionService(e.users, postgres.NewSessionRepository(e.db), postgres.NewAccessTokenRepository(e.db), e.clk.Now)

	writes := map[string]struct {
		prepare func(t *testing.T, u *user.User, ctx context.Context) string
		write   func(u *user.User, ctx context.Context, id string) error
	}{
		"first order": {write: func(_ *user.User, ctx context.Context, _ string) error {
			_, _, err := e.svc.SaveMyOrder(ctx, e.order(want(e.m, 1)))
			return err
		}},
		"order contact": {
			prepare: func(t *testing.T, _ *user.User, ctx context.Context) string { return e.settledOrder(t, ctx) },
			write: func(_ *user.User, ctx context.Context, _ string) error {
				_, _, err := e.svc.SaveMyOrder(ctx, e.change(want(e.m, 1)))
				return err
			}},
		"payment": {
			prepare: func(t *testing.T, _ *user.User, ctx context.Context) string { return e.settledOrder(t, ctx) },
			write: func(_ *user.User, ctx context.Context, id string) error {
				_, err := e.svc.AddMyPayment(ctx, id, service.PaymentInput{Method: "cash", Amount: 1, PaidAt: ptr(e.clk.Now())})
				return err
			}},
		"registration": {write: func(_ *user.User, ctx context.Context, _ string) error {
			_, _, err := e.events.SaveMyRegistration(ctx, service.SaveMyRegistrationInput{EventID: evID, NoticeAgreed: true, Contact: lineContact,
				Items: []service.RegistrationItemInput{{EventItemID: seatID, Quantity: 1}}})
			return err
		}},
		"login method": {write: func(u *user.User, _ context.Context, _ string) error {
			return e.logins.Link(context.Background(), u.ID, user.ProviderLine, "line-"+u.ID)
		}},
		"profile": {write: func(_ *user.User, ctx context.Context, _ string) error {
			_, err := e.svcUsers.UpdateMe(ctx, "新名字", "line", "@new")
			return err
		}},
		"manager invite": {
			prepare: func(t *testing.T, _ *user.User, _ context.Context) string {
				_, secret, err := e.svc.CreateManagerInvite(e.orgCtx, e.gb.ID, nil)
				require.NoError(t, err)
				return secret
			},
			write: func(u *user.User, _ context.Context, secret string) error {
				_, err := repo.AcceptManagerInvite(context.Background(), auth.HashSecret(secret), u.ID, e.clk.Now())
				return err
			}},
		"pickup": {
			prepare: func(t *testing.T, u *user.User, ctx context.Context) string {
				id := e.settledOrder(t, ctx)
				e.exec(t, `UPDATE order_items SET status = 'failed' WHERE order_id = ?`, id)
				return id
			},
			write: func(_ *user.User, ctx context.Context, id string) error {
				_, err := e.svc.UpdateMyPickup(ctx, service.UpdateMyPickupInput{OrderID: id, Pickup: &service.PickupInput{
					Type: groupbuy.PickupTypeHome, RecipientName: "王", RecipientPhone: "09", Address: "台北"}})
				return err
			}},
		"registration change": {
			prepare: func(t *testing.T, _ *user.User, ctx context.Context) string {
				e.register(t, ctx, overID)
				e.exec(t, `UPDATE events SET start_time = ?, end_time = ? WHERE id = ?`, e.clk.Now(), e.clk.Now(), overID)
				return ""
			},
			write: func(_ *user.User, ctx context.Context, _ string) error {
				_, _, err := e.events.SaveMyRegistration(ctx, service.SaveMyRegistrationInput{EventID: overID, NoticeAgreed: true, Contact: lineContact,
					Items: []service.RegistrationItemInput{{EventItemID: overSeat, Quantity: 1}}})
				return err
			}},
		"registration payment": {
			prepare: func(t *testing.T, _ *user.User, ctx context.Context) string {
				id := e.register(t, ctx, overID).Registration.ID
				e.exec(t, `UPDATE events SET start_time = ?, end_time = ? WHERE id = ?`, e.clk.Now(), e.clk.Now(), overID)
				return id
			},
			write: func(_ *user.User, ctx context.Context, id string) error {
				_, err := e.events.AddMyRegistrationPayment(ctx, id, service.PaymentInput{Method: "transfer", AccountLast5: "12345", Amount: 1, PaidAt: ptr(e.clk.Now())})
				return err
			}},
		"new group buy": {write: func(_ *user.User, ctx context.Context, _ string) error {
			id, _ := auth.FromContext(ctx)
			_, err := e.svc.CreateGroupBuy(auth.NewContext(ctx, auth.Identity{UserID: id.UserID, Role: user.RoleOrganizer}),
				service.GroupBuySettingsInput{Title: "晚了", SourceCurrency: "JPY", ExchangeRate: "0.23"})
			return err
		}},
		"new event": {write: func(_ *user.User, ctx context.Context, _ string) error {
			id, _ := auth.FromContext(ctx)
			_, err := e.events.CreateEvent(auth.NewContext(ctx, auth.Identity{UserID: id.UserID, Role: user.RoleOrganizer}), evInput())
			return err
		}},
		"create invite": {
			prepare: func(t *testing.T, u *user.User, _ context.Context) string {
				own := newShopIn(t, e.db, "inv-"+u.ID[:8])
				e.exec(t, `UPDATE group_buys SET creator_id = ? WHERE id = ?`, u.ID, own.gb.ID)
				e.exec(t, `UPDATE group_buys SET `+fixtures.StatusTo+` WHERE id = ?`, "archived", own.gb.ID)
				return own.gb.ID
			},
			write: func(_ *user.User, ctx context.Context, id string) error {
				_, _, err := e.svc.CreateManagerInvite(ctx, id, nil)
				return err
			}},
		"from favourites": {
			prepare: func(t *testing.T, u *user.User, _ context.Context) string {
				fixtures.FavoriteManager(t, e.db, e.org.ID, u.ID)
				return ""
			},
			write: func(u *user.User, _ context.Context, _ string) error {
				_, err := e.svc.AddManagersFromFavorites(e.orgCtx, e.gb.ID, []string{u.ID})
				return err
			}},
		"own favourites": {
			prepare: func(t *testing.T, u *user.User, _ context.Context) string {
				own := newShopIn(t, e.db, "fav-"+u.ID[:8])
				e.exec(t, `UPDATE group_buys SET creator_id = ? WHERE id = ?`, u.ID, own.gb.ID)
				e.exec(t, `UPDATE group_buys SET `+fixtures.StatusTo+` WHERE id = ?`, "archived", own.gb.ID)
				fixtures.GroupBuyManager(t, e.db, own.gb.ID, helper.ID)
				return helper.ID
			},
			write: func(_ *user.User, ctx context.Context, id string) error {
				return e.svcUsers.AddFavoriteManager(ctx, id)
			}},
		"session": {write: func(u *user.User, _ context.Context, _ string) error {
			_, err := sessions.CreateSession(context.Background(), u.ID)
			return err
		}},
		"access token": {write: func(u *user.User, _ context.Context, _ string) error {
			_, err := sessions.CreateAccessToken(context.Background(), u.ID, "我的工具", e.clk.Now().Add(time.Hour))
			return err
		}},
		"transfer to them": {write: func(u *user.User, _ context.Context, _ string) error {
			gb := newShopIn(t, e.db, "tr-"+u.ID[:8])
			_, err := gb.svc.TransferGroupBuy(gb.orgCtx, gb.gb.ID, u.ID)
			return err
		}},
	}
	// The order a race rarely gives: the request was let in before the
	// deletion and writes after it.
	for name, w := range writes {
		t.Run(name+" let in before", func(t *testing.T) {
			u := fixtures.User(t, e.db, name+"-late", user.RoleUser)
			ctx := fixtures.AuthContext(u)
			id := ""
			if w.prepare != nil {
				id = w.prepare(t, u, ctx)
			}
			require.NoError(t, e.accounts.DeleteMe(ctx, u.DisplayName))
			assert.Error(t, w.write(u, ctx, id))
			e.assertNothingLeft(t, u.ID)
		})
	}
	// UpdateMe read the user before the deletion and writes them back after.
	late := fixtures.User(t, e.db, "read-before", user.RoleUser)
	require.NoError(t, e.accounts.DeleteMe(fixtures.AuthContext(late), late.DisplayName))
	assert.ErrorIs(t, e.users.Update(context.Background(), late), user.ErrNotFound)
	e.assertNothingLeft(t, late.ID)

	for name, w := range writes {
		t.Run(name, func(t *testing.T) {
			deleted := 0
			for i := range 12 {
				u := fixtures.User(t, e.db, fmt.Sprintf("%s-%d", name, i), user.RoleUser)
				ctx := fixtures.AuthContext(u)
				id := ""
				if w.prepare != nil {
					id = w.prepare(t, u, ctx)
				}
				var delErr, writeErr error
				start := make(chan struct{})
				var wg sync.WaitGroup
				wg.Go(func() { <-start; delErr = e.accounts.DeleteMe(ctx, u.DisplayName) })
				wg.Go(func() { <-start; writeErr = w.write(u, ctx, id) })
				close(start)
				wg.Wait()

				for _, err := range []error{delErr, writeErr} {
					known := err == nil
					for _, want := range []error{service.ErrFailedPrecondition, service.ErrAborted, service.ErrNotFound, service.ErrUnauthorized, service.ErrInvalidArgument, user.ErrNotFound} {
						known = known || errors.Is(err, want)
					}
					assert.True(t, known, "unexpected error: %v", err)
				}
				if delErr != nil {
					continue
				}
				deleted++
				e.assertNothingLeft(t, u.ID)
			}
			t.Logf("deleted %d of 12", deleted)
		})
	}
}

// settledOrder is an order of ctx's user, delivered and paid.
func (e *accEnv) settledOrder(t *testing.T, ctx context.Context) string {
	t.Helper()
	id := e.save(t, ctx, e.order(want(e.m, 1))).Order.ID
	e.settle(t, ctx, id)
	return id
}

func (e *accEnv) assertNothingLeft(t *testing.T, userID string) {
	t.Helper()
	for what, sql := range map[string]string{
		"user":         `SELECT count(*) FROM users WHERE id = ? AND (deleted_at IS NULL OR display_name <> '已刪除的使用者' OR default_contact_handle IS NOT NULL)`,
		"orders":       `SELECT count(*) FROM orders WHERE user_id = ? AND (contact_handle <> '已刪除' OR address IS NOT NULL)`,
		"registration": `SELECT count(*) FROM registrations WHERE user_id = ? AND contact_handle <> '已刪除'`,
		"last5": `SELECT count(*) FROM payments p LEFT JOIN orders o ON o.id = p.order_id LEFT JOIN registrations r ON r.id = p.registration_id
			WHERE COALESCE(o.user_id, r.user_id) = ? AND p.account_last5 IS NOT NULL`,
		"event creator": `SELECT count(*) FROM events WHERE creator_id = ? AND status <> 'archived'`,
		"identity":      `SELECT count(*) FROM user_identities WHERE user_id = ?`,
		"session":       `SELECT count(*) FROM sessions WHERE user_id = ?`,
		"token":         `SELECT count(*) FROM access_tokens WHERE user_id = ?`,
		"favourites":    `SELECT count(*) FROM favorite_managers WHERE owner_id = ?`,
		"favourite of":  `SELECT count(*) FROM favorite_managers WHERE user_id = ?`,
		"manager":       `SELECT count(*) FROM group_buy_managers WHERE user_id = ?`,
		"invites":       `SELECT count(*) FROM manager_invites WHERE created_by = ? AND used_at IS NULL AND revoked_at IS NULL`,
		"creator":       `SELECT count(*) FROM group_buys WHERE creator_id = ? AND status <> 'archived'`,
	} {
		assert.Zero(t, e.count(t, sql, userID), what)
	}
}

// blockedCall runs call while tx is open, waits until it is blocked on a
// lock, commits tx, and returns what call returned.
func (e *accEnv) blockedCall(t *testing.T, tx *gorm.DB, call func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- call() }()
	require.Eventually(t, func() bool {
		return e.count(t, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`) > 0
	}, 5*time.Second, 5*time.Millisecond, "the call never waited")
	require.NoError(t, tx.Commit().Error)
	return <-done
}

// An organizer's new order for someone who deletes themselves between the
// check that they exist and the insert.
func TestRule_AU19_OrderForSomeoneBeingDeleted(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	e := newAccEnv(t)
	me, _ := e.buyer(t)
	tx := e.db.Begin()
	require.NoError(t, tx.Exec(`UPDATE users SET display_name = '已刪除的使用者', email = NULL, notify_activity = false, notify_deadline = false, deleted_at = now() WHERE id = ?`, me.ID).Error)
	// Only a lock that conflicts with the insert's foreign key makes it wait.
	require.NoError(t, tx.Exec(`SELECT id FROM users WHERE id = ? FOR UPDATE`, me.ID).Error)
	contact := lineContact
	err := e.blockedCall(t, tx, func() error {
		_, _, err := e.svc.AdjustOrder(e.orgCtx, service.AdjustOrderInput{GroupBuyID: e.gb.ID, UserID: me.ID,
			Items: []service.DesiredQuantity{want(e.m, 1)}, Contact: &contact})
		return err
	})
	assert.ErrorIs(t, err, service.ErrNotFound)
	e.assertNothingLeft(t, me.ID)
}

// An order that commits while the deletion waits for the user's row was not
// locked with the others: the deletion gives up instead of deciding on it.
func TestRule_AU19_OrderAppearsDuringDeletion(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	e := newAccEnv(t)
	me, ctx := e.buyer(t)
	tx := e.db.Begin()
	require.NoError(t, tx.Exec(`INSERT INTO orders (id, group_buy_id, user_id, contact_platform, contact_handle, pickup_code, created_at)
		VALUES (?, ?, ?, 'line', '@me', 'me-pickup-code-0123456789', now())`, uuid.NewString(), e.gb.ID, me.ID).Error)
	err := e.blockedCall(t, tx, func() error { return e.accounts.DeleteMe(ctx, me.DisplayName) })
	requireReason(t, err, service.ErrAborted, domainerr.ReasonConflict)
	assert.Equal(t, 1, e.count(t, `SELECT count(*) FROM orders WHERE user_id = ? AND contact_handle = '@me'`, me.ID))
	assert.NoError(t, e.accounts.DeleteMe(ctx, me.DisplayName), "an order without items holds nothing up")
}

// A sysadmin hands on what a deleted user left: the old creator does not
// become a manager (GB-11 makes one of a creator who is still here).
func TestRule_AU18_TransferFromDeletedCreator(t *testing.T) {
	e := newAccEnv(t)
	me, ctx := e.buyer(t)
	evID := e.openEvent(t, e.orgCtx)
	for table, id := range map[string]string{"group_buys": e.gb.ID, "events": evID} {
		e.exec(t, `UPDATE `+table+` SET creator_id = ? WHERE id = ?`, me.ID, id)
		e.exec(t, `UPDATE `+table+` SET `+fixtures.StatusTo+` WHERE id = ?`, "archived", id)
	}
	require.NoError(t, e.accounts.DeleteMe(ctx, me.DisplayName))

	adminCtx := fixtures.AuthContext(e.admin)
	gb, err := e.svc.TransferGroupBuy(adminCtx, e.gb.ID, e.org.ID)
	require.NoError(t, err)
	assert.Equal(t, e.org.ID, gb.GroupBuy.CreatorID)
	_, err = e.events.TransferEvent(adminCtx, evID, e.org.ID)
	require.NoError(t, err)
	assert.Zero(t, e.count(t, `SELECT count(*) FROM group_buy_managers WHERE user_id = ?`, me.ID))
	assert.Zero(t, e.count(t, `SELECT count(*) FROM event_managers WHERE user_id = ?`, me.ID))
}

func TestRule_GB24_DeleteMeRevokesEveryUnusedInvite(t *testing.T) {
	e := newAccEnv(t)
	evID := e.openEvent(t, e.orgCtx)
	// b made invites as the creator of a group buy and an event, then handed
	// both to the organizer and stayed on as a manager.
	b := fixtures.User(t, e.db, "gb24-del-b", user.RoleOrganizer)
	bCtx := fixtures.AuthContext(b)
	gb := newShopIn(t, e.db, "gb24-del")
	e.exec(t, `UPDATE group_buys SET creator_id = ? WHERE id = ?`, b.ID, gb.gb.ID)
	e.exec(t, `UPDATE events SET creator_id = ? WHERE id = ?`, b.ID, evID)
	_, gbToken, err := gb.svc.CreateManagerInvite(bCtx, gb.gb.ID, nil)
	require.NoError(t, err)
	_, _, err = e.events.CreateEventManagerInvite(bCtx, evID, nil)
	require.NoError(t, err)
	_, usedToken, err := gb.svc.CreateManagerInvite(bCtx, gb.gb.ID, nil)
	require.NoError(t, err)
	_, err = e.svcUsers.AcceptManagerInvite(fixtures.AuthContext(fixtures.User(t, e.db, "gb24-del-joiner", user.RoleUser)), usedToken)
	require.NoError(t, err)
	_, err = gb.svc.TransferGroupBuy(bCtx, gb.gb.ID, gb.org.ID)
	require.NoError(t, err)
	_, err = e.events.TransferEvent(bCtx, evID, e.org.ID)
	require.NoError(t, err)
	_, _, err = gb.svc.CreateManagerInvite(gb.orgCtx, gb.gb.ID, nil)
	require.NoError(t, err)

	open := func(who string) int {
		return e.count(t, `SELECT count(*) FROM manager_invites WHERE created_by = ? AND used_at IS NULL AND revoked_at IS NULL`, who)
	}
	require.Equal(t, 2, open(b.ID))
	require.NoError(t, e.accounts.DeleteMe(bCtx, b.DisplayName))

	assert.Zero(t, open(b.ID), "both unused invites, in the group buy and in the event")
	assert.Equal(t, 1, e.count(t, `SELECT count(*) FROM manager_invites WHERE created_by = ? AND used_at IS NOT NULL AND revoked_at IS NULL`, b.ID), "the used one stays")
	assert.Equal(t, 1, open(gb.org.ID), "the creator's invite")

	other := fixtures.User(t, e.db, "gb24-del-late", user.RoleUser)
	_, err = e.svcUsers.AcceptManagerInvite(fixtures.AuthContext(other), gbToken)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Equal(t, "INVITE_UNUSABLE", reasonOf(err))
	_, err = e.svcUsers.GetManagerInvite(fixtures.AuthContext(other), gbToken)
	require.ErrorIs(t, err, service.ErrNotFound)
}
