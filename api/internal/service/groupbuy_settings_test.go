package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/s3test"
)

var gbStart = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// gbEnv is a database with one organizer and a group buy service on a fake
// clock that reads gbStart.
type gbEnv struct {
	db     *gorm.DB
	clk    *clock.Fake
	bucket *s3test.Bucket
	svc    *service.GroupBuyService
	org    *user.User
	orgCtx context.Context
}

// upload stores a small image as if the organizer had uploaded it, and
// returns its key.
func (e *gbEnv) upload(t *testing.T, purpose image.Purpose) string {
	t.Helper()
	key := image.NewKey(purpose, e.org.ID, uuid.NewString())
	e.bucket.Put(t, key)
	return key
}

func newGBEnv(t *testing.T) *gbEnv {
	t.Helper()
	db := pgtest.New(t)
	clk := clock.New(gbStart)
	bucket := s3test.New(t)
	org := fixtures.User(t, db, "organizer", user.RoleOrganizer)
	return &gbEnv{
		db:     db,
		clk:    clk,
		bucket: bucket,
		svc:    service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), clk.Now, service.WithImageStore(bucket.Store)),
		org:    org,
		orgCtx: fixtures.AuthContext(org),
	}
}

// fullSettings is a complete, valid settings input: every pickup type and
// both payment methods on, all private settings filled in.
func fullSettings() service.GroupBuySettingsInput {
	return service.GroupBuySettingsInput{
		Title:              "東京代購",
		SourceCurrency:     "JPY",
		ExchangeRate:       "0.23",
		ActualExchangeRate: "0.22",
		Rounding:           &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil},
		PricingMode:        groupbuy.PricingModePerItem,
		PickupTiming:       groupbuy.PickupTimingAtOrder,
		PaymentTiming:      groupbuy.PaymentTimingAtOrder,
		Payment: &service.PaymentSettingsInput{
			CashEnabled: true, TransferEnabled: true, TransferInstructions: "台銀 004-123",
		},
		PickupOptions: []service.PickupOptionInput{
			{Type: groupbuy.PickupTypeSelf, Fee: 0, Note: "面交（限雙北）"},
			{Type: groupbuy.PickupTypeHome, Fee: 100},
			{Type: groupbuy.PickupTypeStore, Fee: 60, InfoMode: groupbuy.PickupInfoModeExternalLink, ExternalURL: "https://store.example.com/form"},
		},
	}
}

func withSettings(change func(*service.GroupBuySettingsInput)) service.GroupBuySettingsInput {
	in := fullSettings()
	if change != nil {
		change(&in)
	}
	return in
}

// create makes a group buy from fullSettings changed by change, as the
// organizer, and returns its ID.
func (e *gbEnv) create(t *testing.T, change func(*service.GroupBuySettingsInput)) string {
	t.Helper()
	v, err := e.svc.CreateGroupBuy(e.orgCtx, withSettings(change))
	require.NoError(t, err)
	return v.GroupBuy.ID
}

// setStatus moves a group buy straight to status; the status RPC is not under test here.
func (e *gbEnv) setStatus(t *testing.T, id string, status groupbuy.GroupBuyStatus) {
	t.Helper()
	require.NoError(t, e.db.Exec(`UPDATE group_buys SET `+fixtures.StatusTo+` WHERE id = ?`, model.GroupBuyStatusText(status), id).Error)
}

func (e *gbEnv) update(id string, change func(*service.GroupBuySettingsInput)) (*service.GroupBuyView, []*groupbuy.Product, error) {
	return e.svc.UpdateGroupBuy(e.orgCtx, id, withSettings(change))
}

// snapshot reads the group buy as its organizer.
func (e *gbEnv) snapshot(t *testing.T, id string) *groupbuy.GroupBuy {
	t.Helper()
	v, err := e.svc.GetGroupBuy(e.orgCtx, id)
	require.NoError(t, err)
	return v.GroupBuy
}

func pickupOptionID(t *testing.T, db *gorm.DB, gbID string, pt groupbuy.PickupType) string {
	t.Helper()
	var id string
	require.NoError(t, db.Raw(`SELECT id FROM pickup_options WHERE group_buy_id = ? AND type = ?`, gbID, model.PickupTypeText(pt)).Scan(&id).Error)
	require.NotEmpty(t, id)
	return id
}

func dropPickup(t groupbuy.PickupType) func(*service.GroupBuySettingsInput) {
	return func(in *service.GroupBuySettingsInput) {
		var kept []service.PickupOptionInput
		for _, o := range in.PickupOptions {
			if o.Type != t {
				kept = append(kept, o)
			}
		}
		in.PickupOptions = kept
	}
}

func TestRule_GB01_OnlyOrganizerCreatesGroupBuy(t *testing.T) {
	e := newGBEnv(t)
	member := fixtures.User(t, e.db, "member", user.RoleUser)
	admin := fixtures.User(t, e.db, "admin", user.RoleSysAdmin)

	_, err := e.svc.CreateGroupBuy(fixtures.AuthContext(member), fullSettings())
	require.ErrorIs(t, err, service.ErrPermissionDenied)
	_, err = e.svc.CreateGroupBuy(context.Background(), fullSettings())
	require.ErrorIs(t, err, service.ErrUnauthorized)

	for _, ctx := range []context.Context{e.orgCtx, fixtures.AuthContext(admin)} {
		v, err := e.svc.CreateGroupBuy(ctx, fullSettings())
		require.NoError(t, err)
		assert.Equal(t, groupbuy.GroupBuyStatusDraft, v.GroupBuy.Status)
		assert.True(t, v.CanManage)
		assert.True(t, v.IsCreator)
	}
}

func TestCreateGroupBuy_UnspecifiedSettingsTakeTableDefaults(t *testing.T) {
	e := newGBEnv(t)
	v, err := e.svc.CreateGroupBuy(e.orgCtx, service.GroupBuySettingsInput{
		Title: "最少設定", SourceCurrency: "JPY", ExchangeRate: "0.23",
	})
	require.NoError(t, err)
	gb := v.GroupBuy
	assert.Equal(t, groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil}, *gb.Rounding)
	assert.Equal(t, groupbuy.PricingModePerItem, gb.PricingMode)
	assert.Equal(t, groupbuy.PickupTimingAtOrder, gb.PickupTiming)
	assert.Equal(t, groupbuy.PaymentTimingAtOrder, gb.PaymentTiming)
	assert.True(t, gb.CashEnabled)
	assert.False(t, gb.TransferEnabled)
	assert.Empty(t, gb.PickupOptions)
}

func TestUpdateGroupBuy_UnspecifiedEnumIsInvalid(t *testing.T) {
	e := newGBEnv(t)
	id := e.create(t, nil)
	for name, change := range map[string]func(*service.GroupBuySettingsInput){
		"rounding":       func(in *service.GroupBuySettingsInput) { in.Rounding = nil },
		"pricing_mode":   func(in *service.GroupBuySettingsInput) { in.PricingMode = 0 },
		"pickup_timing":  func(in *service.GroupBuySettingsInput) { in.PickupTiming = 0 },
		"payment_timing": func(in *service.GroupBuySettingsInput) { in.PaymentTiming = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := e.update(id, change)
			require.ErrorIs(t, err, service.ErrInvalidArgument)
		})
	}
}

func TestRule_GB03_DeadlinePassedCountsAsClosed(t *testing.T) {
	e := newGBEnv(t)
	deadline := gbStart.Add(time.Hour)
	id := e.create(t, func(in *service.GroupBuySettingsInput) { in.Deadline = &deadline })
	e.setStatus(t, id, groupbuy.GroupBuyStatusActive)

	v, err := e.svc.GetGroupBuy(context.Background(), id)
	require.NoError(t, err)
	assert.Equal(t, groupbuy.GroupBuyStatusActive, v.EffectiveStatus)

	e.clk.Set(deadline)
	v, err = e.svc.GetGroupBuy(context.Background(), id)
	require.NoError(t, err)
	assert.Equal(t, groupbuy.GroupBuyStatusActive, v.GroupBuy.Status, "nothing rewrites the stored status")
	assert.Equal(t, groupbuy.GroupBuyStatusEnded, v.EffectiveStatus)
}

func TestRule_GB05_DraftHiddenFromOthers(t *testing.T) {
	e := newGBEnv(t)
	id := e.create(t, nil)
	other := fixtures.User(t, e.db, "other-organizer", user.RoleOrganizer)

	for name, ctx := range map[string]context.Context{
		"guest":           context.Background(),
		"other organizer": fixtures.AuthContext(other),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := e.svc.GetGroupBuy(ctx, id)
			require.ErrorIs(t, err, service.ErrNotFound)
			list, _, err := e.svc.ListGroupBuys(ctx, 0, 0)
			require.NoError(t, err)
			assert.Empty(t, list)
		})
	}
	_, _, err := e.svc.UpdateGroupBuy(fixtures.AuthContext(other), id, fullSettings())
	require.ErrorIs(t, err, service.ErrNotFound, "a draft's existence is not revealed")

	_, err = e.svc.GetGroupBuy(e.orgCtx, id)
	require.NoError(t, err)
}

func TestRule_GB06_GuestSeesOpenAndClosedOnly(t *testing.T) {
	e := newGBEnv(t)
	ids := map[groupbuy.GroupBuyStatus]string{}
	for _, st := range []groupbuy.GroupBuyStatus{groupbuy.GroupBuyStatusActive, groupbuy.GroupBuyStatusEnded, groupbuy.GroupBuyStatusArchived} {
		ids[st] = e.create(t, nil)
		e.setStatus(t, ids[st], st)
	}
	guest := context.Background()

	for _, st := range []groupbuy.GroupBuyStatus{groupbuy.GroupBuyStatusActive, groupbuy.GroupBuyStatusEnded} {
		v, err := e.svc.GetGroupBuy(guest, ids[st])
		require.NoError(t, err)
		assert.False(t, v.CanManage)
	}
	_, err := e.svc.GetGroupBuy(guest, ids[groupbuy.GroupBuyStatusArchived])
	require.ErrorIs(t, err, service.ErrNotFound)

	list, total, err := e.svc.ListGroupBuys(guest, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	var got []string
	for _, v := range list {
		got = append(got, v.GroupBuy.ID)
	}
	assert.ElementsMatch(t, []string{ids[groupbuy.GroupBuyStatusActive], ids[groupbuy.GroupBuyStatusEnded]}, got)

	v, err := e.svc.GetGroupBuy(e.orgCtx, ids[groupbuy.GroupBuyStatusArchived])
	require.NoError(t, err)
	assert.True(t, v.CanManage)
}

// GB-06: once archived, those with an order or a registration still read it,
// as members do (A-1b); everyone else gets NotFound.
func TestRule_GB06_ArchivedReadableByMembers(t *testing.T) {
	t.Run("group buy", func(t *testing.T) {
		sh := newShop(t)
		_, ctx := sh.buyer(t)
		sh.save(t, ctx, sh.order(want(sh.s, 1)))
		_, other := sh.buyer(t)
		sh.setStatus(t, "archived")
		require.NoError(t, sh.db.Exec(`UPDATE group_buys SET transfer_instructions = '台銀 004-123', actual_exchange_rate = 0.22 WHERE id = ?`, sh.gb.ID).Error)

		v, err := sh.svc.GetGroupBuy(ctx, sh.gb.ID)
		require.NoError(t, err)
		assert.Equal(t, "台銀 004-123", v.GroupBuy.TransferInstructions, "redacted as for a member (GB-19)")
		assert.Nil(t, v.GroupBuy.ActualExchangeRate)
		assert.False(t, v.CanManage)
		assert.Equal(t, groupbuy.GroupBuyStatusArchived, v.GroupBuy.Status)
		for _, c := range []context.Context{context.Background(), other} {
			_, err = sh.svc.GetGroupBuy(c, sh.gb.ID)
			require.ErrorIs(t, err, service.ErrNotFound)
		}
		list, _, err := sh.svc.ListGroupBuys(ctx, 0, 0)
		require.NoError(t, err)
		assert.Empty(t, list, "not listed, even for the member")
		_, _, err = sh.svc.UpdateGroupBuy(ctx, sh.gb.ID, withSettings(nil))
		require.ErrorIs(t, err, service.ErrNotFound, "reading only")
	})
	t.Run("event", func(t *testing.T) {
		e := newRegEnv(t, nil)
		ctx, _ := e.registered(t)
		_, other := e.member(t)
		require.NoError(t, e.db.Exec(`UPDATE events SET `+fixtures.StatusTo+` WHERE id = ?`, "archived", e.evID).Error)

		v, err := e.events.GetEvent(ctx, e.evID)
		require.NoError(t, err)
		assert.False(t, v.CanManage)
		for _, c := range []context.Context{context.Background(), other} {
			_, err = e.events.GetEvent(c, e.evID)
			require.ErrorIs(t, err, service.ErrNotFound)
		}
		_, _, err = e.events.SaveMyRegistration(ctx, e.registration(seat(e.items[0], 1)))
		require.ErrorIs(t, err, service.ErrNotFound, "reading only")
	})
	t.Run("a draft has no such exception", func(t *testing.T) {
		e := newRegEnv(t, nil)
		ctx, _ := e.registered(t)
		require.NoError(t, e.db.Exec(`UPDATE events SET `+fixtures.StatusTo+` WHERE id = ?`, "draft", e.evID).Error)
		_, err := e.events.GetEvent(ctx, e.evID)
		require.ErrorIs(t, err, service.ErrNotFound)
	})
}

func TestRule_GB12_SysadminActsAsCreator(t *testing.T) {
	e := newGBEnv(t)
	id := e.create(t, nil)
	admin := fixtures.AuthContext(fixtures.User(t, e.db, "admin", user.RoleSysAdmin))

	v, err := e.svc.GetGroupBuy(admin, id)
	require.NoError(t, err, "a sysadmin reads drafts")
	assert.True(t, v.CanManage)
	assert.True(t, v.IsCreator)
	assert.Equal(t, "0.22", v.GroupBuy.ActualExchangeRate.String(), "and the private settings")

	v, _, err = e.svc.UpdateGroupBuy(admin, id, withSettings(func(in *service.GroupBuySettingsInput) { in.Title = "管理員改的" }))
	require.NoError(t, err)
	assert.Equal(t, "管理員改的", v.GroupBuy.Title)

	all, total, err := e.svc.ListAllGroupBuys(admin, "", 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	assert.Len(t, all, 1)
	_, _, err = e.svc.ListAllGroupBuys(e.orgCtx, "", 0, 0)
	require.ErrorIs(t, err, service.ErrPermissionDenied)
}

func TestRule_GB13_DemotedOrganizerKeepsExisting(t *testing.T) {
	e := newGBEnv(t)
	id := e.create(t, nil)
	require.NoError(t, e.db.Exec(`UPDATE users SET role = ? WHERE id = ?`, string(user.RoleUser), e.org.ID).Error)
	demoted := *e.org
	demoted.Role = user.RoleUser
	ctx := fixtures.AuthContext(&demoted)

	v, _, err := e.svc.UpdateGroupBuy(ctx, id, withSettings(func(in *service.GroupBuySettingsInput) { in.Title = "照樣經營" }))
	require.NoError(t, err)
	assert.Equal(t, "照樣經營", v.GroupBuy.Title)

	mine, total, err := e.svc.ListManagerGroupBuys(ctx, false, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	assert.Len(t, mine, 1)

	_, err = e.svc.CreateGroupBuy(ctx, fullSettings())
	require.ErrorIs(t, err, service.ErrPermissionDenied)
}

func TestRule_GB14_PaymentTimingChangeRecorded(t *testing.T) {
	e := newGBEnv(t)
	id := e.create(t, nil)
	assert.Nil(t, e.snapshot(t, id).PaymentTimingChangedAt)

	e.clk.Advance(time.Hour)
	v, _, err := e.update(id, func(in *service.GroupBuySettingsInput) { in.PaymentTiming = groupbuy.PaymentTimingAtDelivery })
	require.NoError(t, err)
	require.NotNil(t, v.GroupBuy.PaymentTimingChangedAt)
	changed := gbStart.Add(time.Hour)
	assert.True(t, v.GroupBuy.PaymentTimingChangedAt.Equal(changed))

	e.clk.Advance(time.Hour)
	v, _, err = e.update(id, func(in *service.GroupBuySettingsInput) {
		in.PaymentTiming = groupbuy.PaymentTimingAtDelivery
		in.Title = "只改標題"
	})
	require.NoError(t, err)
	assert.True(t, v.GroupBuy.PaymentTimingChangedAt.Equal(changed), "other edits leave the time alone")
}

func TestRule_GB17_PricingModeAndCurrencyLockedOnceOrdered(t *testing.T) {
	e := newGBEnv(t)
	id := e.create(t, nil)
	p, err := e.svc.AddProduct(e.orgCtx, id, service.ProductInput{Name: "抹茶", PriceOriginal: "300"})
	require.NoError(t, err)
	member := fixtures.User(t, e.db, "member", user.RoleUser)

	// An order without items does not lock anything.
	empty := fixtures.Order(t, e.db, "empty-order", id, member.ID)
	_ = empty
	_, _, err = e.update(id, func(in *service.GroupBuySettingsInput) { in.SourceCurrency = "KRW" })
	require.NoError(t, err)
	_, _, err = e.update(id, nil)
	require.NoError(t, err)

	// One order per member and group buy (orders_group_buy_id_user_id_key).
	buyer := fixtures.User(t, e.db, "buyer", user.RoleUser)
	fixtures.Order(t, e.db, "order", id, buyer.ID, fixtures.OrderLine{ProductID: p.ID, Quantity: 1})
	before := e.snapshot(t, id)
	for name, change := range map[string]func(*service.GroupBuySettingsInput){
		"currency":     func(in *service.GroupBuySettingsInput) { in.SourceCurrency = "KRW" },
		"pricing mode": func(in *service.GroupBuySettingsInput) { in.PricingMode = groupbuy.PricingModeWholeOrder },
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := e.update(id, change)
			require.ErrorIs(t, err, service.ErrFailedPrecondition)
			assert.Equal(t, before, e.snapshot(t, id))
		})
	}
	_, _, err = e.update(id, func(in *service.GroupBuySettingsInput) { in.ExchangeRate = "0.24" })
	require.NoError(t, err, "the rate can still change")
}

func TestRule_GB18_DeadlineEditCannotSilentlyReopen(t *testing.T) {
	e := newGBEnv(t)
	deadline := gbStart.Add(time.Hour)
	id := e.create(t, func(in *service.GroupBuySettingsInput) { in.Deadline = &deadline })
	e.setStatus(t, id, groupbuy.GroupBuyStatusActive)
	e.clk.Set(deadline.Add(time.Minute)) // now closed by its deadline

	later := deadline.Add(24 * time.Hour)
	for name, d := range map[string]*time.Time{"future deadline": &later, "no deadline": nil} {
		t.Run(name, func(t *testing.T) {
			_, _, err := e.update(id, func(in *service.GroupBuySettingsInput) { in.Deadline = d })
			require.ErrorIs(t, err, service.ErrFailedPrecondition)
		})
	}

	earlier := deadline.Add(-time.Minute)
	v, _, err := e.update(id, func(in *service.GroupBuySettingsInput) { in.Deadline = &earlier })
	require.NoError(t, err, "a deadline that stays past is fine")
	assert.Equal(t, groupbuy.GroupBuyStatusEnded, v.EffectiveStatus)

	// An open group buy whose deadline has not passed may move it freely.
	id2 := e.create(t, func(in *service.GroupBuySettingsInput) { in.Deadline = &later })
	e.setStatus(t, id2, groupbuy.GroupBuyStatusActive)
	_, _, err = e.update(id2, func(in *service.GroupBuySettingsInput) { in.Deadline = nil })
	require.NoError(t, err)
}

func TestRule_GB19_PublicViewHidesPrivateSettings(t *testing.T) {
	e := newGBEnv(t)
	id := e.create(t, nil)
	e.setStatus(t, id, groupbuy.GroupBuyStatusActive)
	buyer := fixtures.User(t, e.db, "buyer", user.RoleUser)
	fixtures.Order(t, e.db, "buyer-order", id, buyer.ID)
	stranger := fixtures.User(t, e.db, "stranger", user.RoleUser)

	storeURL := func(gb *groupbuy.GroupBuy) string { return gb.PickupOption(groupbuy.PickupTypeStore).ExternalURL }

	t.Run("manager sees everything", func(t *testing.T) {
		gb := e.snapshot(t, id)
		require.NotNil(t, gb.ActualExchangeRate)
		assert.Equal(t, "0.22", gb.ActualExchangeRate.String())
		assert.Equal(t, "台銀 004-123", gb.TransferInstructions)
		assert.Equal(t, "https://store.example.com/form", storeURL(gb))
	})
	t.Run("member with an order sees transfer and store link", func(t *testing.T) {
		v, err := e.svc.GetGroupBuy(fixtures.AuthContext(buyer), id)
		require.NoError(t, err)
		assert.Nil(t, v.GroupBuy.ActualExchangeRate)
		assert.Equal(t, "台銀 004-123", v.GroupBuy.TransferInstructions)
		assert.Equal(t, "https://store.example.com/form", storeURL(v.GroupBuy))
		assert.Empty(t, v.Invites)
		assert.Zero(t, v.OrderCount)
	})
	for name, ctx := range map[string]context.Context{"guest": context.Background(), "member without an order": fixtures.AuthContext(stranger)} {
		t.Run(name+" sees none", func(t *testing.T) {
			v, err := e.svc.GetGroupBuy(ctx, id)
			require.NoError(t, err)
			gb := v.GroupBuy
			assert.Nil(t, gb.ActualExchangeRate)
			assert.Empty(t, gb.TransferInstructions)
			assert.Empty(t, storeURL(gb))
			assert.True(t, gb.CashEnabled && gb.TransferEnabled, "which payment methods are on stays public")
		})
	}
	t.Run("lists never carry them", func(t *testing.T) {
		list, _, err := e.svc.ListGroupBuys(e.orgCtx, 0, 0)
		require.NoError(t, err)
		require.Len(t, list, 1)
		gb := list[0].GroupBuy
		assert.Nil(t, gb.ActualExchangeRate)
		assert.Empty(t, gb.TransferInstructions)
		assert.Empty(t, storeURL(gb))
	})
}

func TestRule_GB20_CannotRemovePickupOptionInUse(t *testing.T) {
	e := newGBEnv(t)
	id := e.create(t, nil)
	e.setStatus(t, id, groupbuy.GroupBuyStatusActive)
	home := pickupOptionID(t, e.db, id, groupbuy.PickupTypeHome)
	for _, name := range []string{"a", "b"} {
		u := fixtures.User(t, e.db, "member-"+name, user.RoleUser)
		fixtures.OrderPickup(t, e.db, fixtures.Order(t, e.db, "order-"+name, id, u.ID), groupbuy.PickupTypeHome)
	}
	before := e.snapshot(t, id)

	_, _, err := e.update(id, dropPickup(groupbuy.PickupTypeHome))
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Contains(t, err.Error(), "2 張")
	assert.Contains(t, err.Error(), "宅配")
	assert.Equal(t, before, e.snapshot(t, id), "nothing changed")

	v, _, err := e.update(id, func(in *service.GroupBuySettingsInput) { in.PickupOptions[1].Fee = 150 })
	require.NoError(t, err, "only the fee of home delivery changes")
	assert.Equal(t, int64(150), v.GroupBuy.PickupOption(groupbuy.PickupTypeHome).Fee)
	assert.Equal(t, home, v.GroupBuy.PickupOption(groupbuy.PickupTypeHome).ID, "orders keep pointing at it")

	v, _, err = e.update(id, func(in *service.GroupBuySettingsInput) {
		in.PickupOptions[1].Fee = 150
		dropPickup(groupbuy.PickupTypeSelf)(in)
	})
	require.NoError(t, err, "nobody chose self pickup")
	assert.Nil(t, v.GroupBuy.PickupOption(groupbuy.PickupTypeSelf))
}

func TestRule_GB21_NonDraftKeepsPickupAndPaymentMethod(t *testing.T) {
	noPickup := func(in *service.GroupBuySettingsInput) { in.PickupOptions = nil }
	noPayment := func(in *service.GroupBuySettingsInput) {
		in.Payment = &service.PaymentSettingsInput{}
	}
	e := newGBEnv(t)
	for _, st := range []groupbuy.GroupBuyStatus{groupbuy.GroupBuyStatusActive, groupbuy.GroupBuyStatusEnded} {
		id := e.create(t, nil)
		e.setStatus(t, id, st)
		for name, change := range map[string]func(*service.GroupBuySettingsInput){"no pickup": noPickup, "no payment": noPayment} {
			t.Run(model.GroupBuyStatusText(st)+" "+name, func(t *testing.T) {
				before := e.snapshot(t, id)
				_, _, err := e.update(id, change)
				require.ErrorIs(t, err, service.ErrFailedPrecondition)
				assert.Equal(t, before, e.snapshot(t, id))
			})
		}
	}

	draft := e.create(t, nil)
	v, _, err := e.update(draft, func(in *service.GroupBuySettingsInput) { noPickup(in); noPayment(in) })
	require.NoError(t, err, "a draft may have neither for now")
	assert.Empty(t, v.GroupBuy.PickupOptions)
	assert.False(t, v.GroupBuy.CashEnabled || v.GroupBuy.TransferEnabled)
}

func TestRule_PR12_SwitchToWholeOrderRejectedWhileOverridesExist(t *testing.T) {
	e := newGBEnv(t)
	id := e.create(t, nil)
	_, err := e.svc.AddProduct(e.orgCtx, id, service.ProductInput{Name: "抹茶", PriceOriginal: "300"})
	require.NoError(t, err)
	override, err := e.svc.AddProduct(e.orgCtx, id, service.ProductInput{Name: "和菓子", PriceOriginal: "500", ExchangeRate: "0.25"})
	require.NoError(t, err)
	before := e.snapshot(t, id)

	whole := func(in *service.GroupBuySettingsInput) { in.PricingMode = groupbuy.PricingModeWholeOrder }
	_, _, err = e.update(id, whole)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Contains(t, err.Error(), "和菓子")
	assert.NotContains(t, err.Error(), "抹茶")
	assert.Equal(t, before, e.snapshot(t, id))

	require.NoError(t, e.db.Exec(`UPDATE products SET exchange_rate = NULL WHERE id = ?`, override.ID).Error)
	v, _, err := e.update(id, whole)
	require.NoError(t, err)
	assert.Equal(t, groupbuy.PricingModeWholeOrder, v.GroupBuy.PricingMode)
}

// A member's proposed product with a rate of its own blocks the switch like
// any other; only the people who run the group buy get the message.
func TestRule_PR12_ProposedProductOverrideBlocksToo(t *testing.T) {
	e := newGBEnv(t)
	id := e.create(t, nil)
	p, err := e.svc.AddProduct(e.orgCtx, id, service.ProductInput{Name: "限定玩偶", PriceOriginal: "500", ExchangeRate: "0.25"})
	require.NoError(t, err)
	member := fixtures.User(t, e.db, "member", user.RoleUser)
	require.NoError(t, e.db.Exec(`UPDATE products SET proposed_by = ? WHERE id = ?`, member.ID, p.ID).Error)
	before := e.snapshot(t, id)

	_, _, err = e.update(id, func(in *service.GroupBuySettingsInput) { in.PricingMode = groupbuy.PricingModeWholeOrder })
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Contains(t, err.Error(), "限定玩偶")
	assert.Equal(t, before, e.snapshot(t, id))
}

func TestRule_PK08_PickupNote(t *testing.T) {
	e := newGBEnv(t)
	id := e.create(t, nil)
	e.setStatus(t, id, groupbuy.GroupBuyStatusActive)
	setNote := func(note string) func(*service.GroupBuySettingsInput) {
		return func(in *service.GroupBuySettingsInput) { in.PickupOptions[0].Note = note }
	}

	thirty := strings.Repeat("面", 30)
	v, _, err := e.update(id, setNote(thirty))
	require.NoError(t, err)
	assert.Equal(t, thirty, v.GroupBuy.PickupOption(groupbuy.PickupTypeSelf).Note)

	_, _, err = e.update(id, setNote(thirty+"交"))
	require.ErrorIs(t, err, service.ErrInvalidArgument)

	v, _, err = e.update(id, setNote("  限雙北  "))
	require.NoError(t, err)
	assert.Equal(t, "限雙北", v.GroupBuy.PickupOption(groupbuy.PickupTypeSelf).Note, "trimmed")

	_, _, err = e.update(id, setNote("   "))
	require.NoError(t, err)
	var stored *string
	require.NoError(t, e.db.Raw(`SELECT note FROM pickup_options WHERE group_buy_id = ? AND type = 'self'`, id).Scan(&stored).Error)
	assert.Nil(t, stored, "blank is stored as NULL")

	_, _, err = e.update(id, setNote("面交（限雙北）"))
	require.NoError(t, err)
	guest, err := e.svc.GetGroupBuy(context.Background(), id)
	require.NoError(t, err)
	assert.Equal(t, "面交（限雙北）", guest.GroupBuy.PickupOption(groupbuy.PickupTypeSelf).Note, "public, like the fee")
}

func TestRule_UR01_UrlFieldsValidated(t *testing.T) {
	e := newGBEnv(t)
	id := e.create(t, nil)
	setURL := func(u string) func(*service.GroupBuySettingsInput) {
		return func(in *service.GroupBuySettingsInput) { in.PickupOptions[2].ExternalURL = u }
	}
	before := e.snapshot(t, id)
	for _, bad := range []string{
		"http://store.example.com/form",
		"https:///no-host",
		"store.example.com/form",
		"javascript:alert(1)",
		"https://store.example.com/" + strings.Repeat("a", 2000),
	} {
		t.Run(bad[:min(len(bad), 30)], func(t *testing.T) {
			_, _, err := e.update(id, setURL(bad))
			require.ErrorIs(t, err, service.ErrInvalidArgument)
			_, err = e.svc.CreateGroupBuy(e.orgCtx, withSettings(setURL(bad)))
			require.ErrorIs(t, err, service.ErrInvalidArgument)
		})
	}
	assert.Equal(t, before, e.snapshot(t, id))

	ok := "https://store.example.com/" + strings.Repeat("a", 2000-len("https://store.example.com/"))
	_, _, err := e.update(id, setURL(ok))
	require.NoError(t, err, "exactly 2,000 characters")
}

func TestUpdateGroupBuy_DecimalStringsAreStrict(t *testing.T) {
	e := newGBEnv(t)
	id := e.create(t, nil)
	before := e.snapshot(t, id)
	for _, bad := range []string{"0.2600001", "1,000", " 0.26", "1e-1", "-0.26", "0", ""} {
		t.Run(bad, func(t *testing.T) {
			_, _, err := e.update(id, func(in *service.GroupBuySettingsInput) { in.ExchangeRate = bad })
			require.ErrorIs(t, err, service.ErrInvalidArgument)
			_, _, err = e.update(id, func(in *service.GroupBuySettingsInput) { in.ActualExchangeRate = bad + "x" })
			require.ErrorIs(t, err, service.ErrInvalidArgument)
		})
	}
	assert.Equal(t, before, e.snapshot(t, id))

	v, _, err := e.update(id, func(in *service.GroupBuySettingsInput) { in.ExchangeRate = "0.260001"; in.ActualExchangeRate = "" })
	require.NoError(t, err)
	assert.Equal(t, "0.260001", v.GroupBuy.ExchangeRate.String())
	assert.Nil(t, v.GroupBuy.ActualExchangeRate, "empty means not known yet")
}

func TestUpdateGroupBuy_SourceCurrencyIsThreeCapitals(t *testing.T) {
	e := newGBEnv(t)
	id := e.create(t, nil)
	for _, bad := range []string{"jpy", "JP", "JPYY", ""} {
		t.Run(bad, func(t *testing.T) {
			_, _, err := e.update(id, func(in *service.GroupBuySettingsInput) { in.SourceCurrency = bad })
			require.ErrorIs(t, err, service.ErrInvalidArgument)
		})
	}
	v, _, err := e.update(id, func(in *service.GroupBuySettingsInput) { in.SourceCurrency = "TWD" })
	require.NoError(t, err)
	assert.Equal(t, "TWD", v.GroupBuy.SourceCurrency)
}

func TestUpdateGroupBuy_ArchivedIsRejected(t *testing.T) {
	e := newGBEnv(t)
	id := e.create(t, nil)
	e.setStatus(t, id, groupbuy.GroupBuyStatusArchived)
	_, _, err := e.update(id, func(in *service.GroupBuySettingsInput) { in.Title = "改不動" })
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Contains(t, err.Error(), "團購已封存，請先還原成已截止")
}

func TestUpdateGroupBuy_OnlyManagersMayEdit(t *testing.T) {
	e := newGBEnv(t)
	id := e.create(t, nil)
	e.setStatus(t, id, groupbuy.GroupBuyStatusActive)
	member := fixtures.User(t, e.db, "member", user.RoleUser)
	_, _, err := e.svc.UpdateGroupBuy(fixtures.AuthContext(member), id, fullSettings())
	require.ErrorIs(t, err, service.ErrPermissionDenied)
	_, _, err = e.svc.UpdateGroupBuy(context.Background(), id, fullSettings())
	require.ErrorIs(t, err, service.ErrUnauthorized)
}

func TestGroupBuy_CoverImageKeyMustBeTheCallersUpload(t *testing.T) {
	e := newGBEnv(t)
	other := fixtures.ID("someone-else")
	mine := e.upload(t, image.PurposeCover)
	for name, key := range map[string]string{
		"another user's":  "cover/" + other + "/" + fixtures.ID("img-1") + ".jpg",
		"wrong purpose":   "product/" + e.org.ID + "/" + fixtures.ID("img-1") + ".jpg",
		"wrong extension": "cover/" + e.org.ID + "/" + fixtures.ID("img-1") + ".gif",
		"a URL":           "https://example.com/cover.jpg",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := e.svc.CreateGroupBuy(e.orgCtx, withSettings(func(in *service.GroupBuySettingsInput) { in.CoverImageKey = key }))
			require.ErrorIs(t, err, service.ErrInvalidArgument)
		})
	}
	id := e.create(t, func(in *service.GroupBuySettingsInput) { in.CoverImageKey = mine })

	// A manager who did not upload the cover may still save the other settings.
	admin := fixtures.AuthContext(fixtures.User(t, e.db, "admin", user.RoleSysAdmin))
	_, _, err := e.svc.UpdateGroupBuy(admin, id, withSettings(func(in *service.GroupBuySettingsInput) { in.CoverImageKey = mine }))
	require.NoError(t, err, "an unchanged key is not checked again")
}

func TestGetGroupBuy_InvitesShowUsableAndUsedOnly(t *testing.T) {
	e := newGBEnv(t)
	id := e.create(t, nil)
	joiner := fixtures.User(t, e.db, "joiner", user.RoleUser)
	insert := func(name string, created time.Time, expires time.Time, revoked bool, usedBy *string) {
		var revokedAt, usedAt any
		if revoked {
			revokedAt = created
		}
		if usedBy != nil {
			usedAt = created.Add(time.Minute)
		}
		require.NoError(t, e.db.Exec(`
			INSERT INTO manager_invites (id, token_hash, group_buy_id, created_by, expires_at, revoked_at, used_at, used_by, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			fixtures.ID(name), []byte(name), id, e.org.ID, expires, revokedAt, usedAt, usedBy, created).Error)
	}
	past, future := gbStart.Add(-time.Hour), gbStart.Add(24*time.Hour)
	insert("usable", gbStart.Add(-4*time.Hour), future, false, nil)
	insert("used-and-expired", gbStart.Add(-3*time.Hour), past, false, &joiner.ID)
	insert("revoked", gbStart.Add(-2*time.Hour), future, true, nil)
	insert("expired-unused", gbStart.Add(-1*time.Hour), past, false, nil)

	v, err := e.svc.GetGroupBuy(e.orgCtx, id)
	require.NoError(t, err)
	require.Len(t, v.Invites, 2)
	assert.Equal(t, fixtures.ID("used-and-expired"), v.Invites[0].ID, "newest first")
	require.NotNil(t, v.Invites[0].UsedBy)
	assert.Equal(t, joiner.ID, v.Invites[0].UsedBy.ID)
	assert.Equal(t, fixtures.ID("usable"), v.Invites[1].ID)
	assert.Nil(t, v.Invites[1].UsedBy)
}

func TestListGroupBuys_OrderFollowsA15(t *testing.T) {
	e := newGBEnv(t)
	at := func(h int) *time.Time { d := gbStart.Add(time.Duration(h) * time.Hour); return &d }
	type gb struct {
		name     string
		status   groupbuy.GroupBuyStatus
		deadline *time.Time
	}
	// Created in this order, an hour apart, so later ones are newer.
	rows := []gb{
		{"open-far", groupbuy.GroupBuyStatusActive, at(48)},
		{"open-near", groupbuy.GroupBuyStatusActive, at(24)},
		{"open-none-old", groupbuy.GroupBuyStatusActive, nil},
		{"open-none-new", groupbuy.GroupBuyStatusActive, nil},
		{"closed-long-ago", groupbuy.GroupBuyStatusEnded, at(-48)},
		{"closed-by-deadline", groupbuy.GroupBuyStatusActive, at(-1)},
		{"closed-manual-old", groupbuy.GroupBuyStatusEnded, nil},
		{"closed-manual-new", groupbuy.GroupBuyStatusEnded, nil},
		{"draft", groupbuy.GroupBuyStatusDraft, nil},
		{"archived", groupbuy.GroupBuyStatusArchived, nil},
	}
	names := map[string]string{}
	e.clk.Set(gbStart.Add(-100 * time.Hour))
	for _, r := range rows {
		e.clk.Advance(time.Hour)
		id := e.create(t, func(in *service.GroupBuySettingsInput) { in.Title = r.name; in.Deadline = r.deadline })
		e.setStatus(t, id, r.status)
		names[id] = r.name
	}
	e.clk.Set(gbStart)

	list, total, err := e.svc.ListGroupBuys(context.Background(), 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 8, total)
	var got []string
	for _, v := range list {
		got = append(got, names[v.GroupBuy.ID])
	}
	assert.Equal(t, []string{
		"open-near", "open-far", "open-none-new", "open-none-old",
		"closed-by-deadline", "closed-long-ago", "closed-manual-new", "closed-manual-old",
	}, got)

	page, total, err := e.svc.ListGroupBuys(context.Background(), 3, 2)
	require.NoError(t, err)
	assert.Equal(t, 8, total)
	require.Len(t, page, 3)
	assert.Equal(t, "open-none-new", names[page[0].GroupBuy.ID])
}

func TestListManagerGroupBuys_NewestFirstWithCounts(t *testing.T) {
	e := newGBEnv(t)
	older := e.create(t, func(in *service.GroupBuySettingsInput) { in.Title = "older" })
	e.clk.Advance(time.Hour)
	newer := e.create(t, func(in *service.GroupBuySettingsInput) { in.Title = "newer" })
	e.clk.Advance(time.Hour)
	archived := e.create(t, nil)
	e.setStatus(t, archived, groupbuy.GroupBuyStatusArchived)
	other := fixtures.User(t, e.db, "other-organizer", user.RoleOrganizer)
	_, err := e.svc.CreateGroupBuy(fixtures.AuthContext(other), fullSettings())
	require.NoError(t, err)

	p, err := e.svc.AddProduct(e.orgCtx, older, service.ProductInput{Name: "抹茶", PriceOriginal: "300"})
	require.NoError(t, err)
	m := fixtures.User(t, e.db, "member", user.RoleUser)
	fixtures.Order(t, e.db, "o1", older, m.ID,
		fixtures.OrderLine{ProductID: p.ID, Quantity: 2},
		fixtures.OrderLine{ProductID: p.ID, Quantity: 5, Status: groupbuy.OrderItemStatusFailed})
	m2 := fixtures.User(t, e.db, "member-2", user.RoleUser)
	fixtures.Order(t, e.db, "o2", older, m2.ID)

	list, total, err := e.svc.ListManagerGroupBuys(e.orgCtx, false, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	require.Len(t, list, 2)
	assert.Equal(t, newer, list[0].GroupBuy.ID)
	assert.Equal(t, older, list[1].GroupBuy.ID)
	assert.Equal(t, 2, list[1].OrderCount, "an empty order counts")
	assert.Equal(t, 2, list[1].ItemQuantity, "failed items do not")

	_, total, err = e.svc.ListManagerGroupBuys(e.orgCtx, true, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 3, total)
}

func TestListAllGroupBuys_FiltersByTitle(t *testing.T) {
	e := newGBEnv(t)
	admin := fixtures.AuthContext(fixtures.User(t, e.db, "admin", user.RoleSysAdmin))
	tokyo := e.create(t, func(in *service.GroupBuySettingsInput) { in.Title = "東京 100% 代購" })
	e.create(t, func(in *service.GroupBuySettingsInput) { in.Title = "大阪代購" })

	for query, want := range map[string]int{"": 2, "代購": 2, " 東京 ": 1, "100%": 1, "%": 1, "首爾": 0} {
		t.Run(query, func(t *testing.T) {
			list, total, err := e.svc.ListAllGroupBuys(admin, query, 0, 0)
			require.NoError(t, err)
			assert.Equal(t, want, total)
			assert.Len(t, list, want)
			if want == 1 {
				assert.Equal(t, tokyo, list[0].GroupBuy.ID)
			}
		})
	}
}

func TestUpdateGroupBuy_UpdatedAtComesFromTheClock(t *testing.T) {
	e := newGBEnv(t)
	id := e.create(t, nil)
	assert.True(t, e.snapshot(t, id).UpdatedAt.Equal(gbStart), "created at the clock's now")

	e.clk.Advance(time.Hour)
	_, _, err := e.update(id, func(in *service.GroupBuySettingsInput) { in.Title = "改標題" })
	require.NoError(t, err)
	assert.True(t, e.snapshot(t, id).UpdatedAt.Equal(gbStart.Add(time.Hour)), "not the wall clock")
}
