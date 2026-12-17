package handler

import (
	"context"
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/gorm"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

var handlerT0 = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// newGBHandler gives a group buy handler on a fresh database and fake
// clock, and an organizer's context.
func newGBHandler(t *testing.T) (*gorm.DB, *GroupBuyHandler, context.Context) {
	t.Helper()
	db := pgtest.New(t)
	h := NewGroupBuyHandler(service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), clock.New(handlerT0).Now), testImages)
	return db, h, fixtures.AuthContext(fixtures.User(t, db, "creator-1", user.RoleOrganizer))
}

func settingsProto() *v1.GroupBuySettings {
	return &v1.GroupBuySettings{
		Title:               "東京代購",
		Description:         "說明",
		Deadline:            timestamppb.New(handlerT0.Add(48 * time.Hour)),
		SourceCurrency:      "JPY",
		ExchangeRate:        "0.23",
		ActualExchangeRate:  "0.22",
		Rounding:            &v1.Rounding{Method: v1.RoundingMethod_ROUNDING_METHOD_FLOOR, Digit: 1},
		PricingMode:         v1.PricingMode_PRICING_MODE_PER_ITEM,
		NoticeText:          "注意",
		ExpectedArrivalText: "三月中",
		PickupTiming:        v1.PickupTiming_PICKUP_TIMING_AT_ARRIVAL,
		PaymentTiming:       v1.PaymentTiming_PAYMENT_TIMING_AT_DELIVERY,
		Payment:             &v1.PaymentSettings{CashEnabled: true, TransferEnabled: true, TransferInstructions: "台銀 004-123"},
		PickupOptions: []*v1.PickupOption{
			{Type: v1.PickupType_PICKUP_TYPE_SELF, Note: "面交（限雙北）"},
			{Type: v1.PickupType_PICKUP_TYPE_STORE, Fee: 60, InfoMode: v1.PickupInfoMode_PICKUP_INFO_MODE_EXTERNAL_LINK, ExternalUrl: "https://store.example.com/form"},
		},
	}
}

func createGBProto(t *testing.T, h *GroupBuyHandler, ctx context.Context, s *v1.GroupBuySettings) *v1.GroupBuy {
	t.Helper()
	resp, err := h.CreateGroupBuy(ctx, connect.NewRequest(&v1.CreateGroupBuyRequest{Settings: s}))
	require.NoError(t, err)
	return resp.Msg.GroupBuy
}

// setGBStatus sets a group buy's status straight in SQL; the status RPC is not under test here.
func setGBStatus(t *testing.T, db *gorm.DB, id string, status string) {
	t.Helper()
	require.NoError(t, db.Exec(`UPDATE group_buys SET `+fixtures.StatusTo+` WHERE id = ?`, status, id).Error)
}

func TestGroupBuyHandler_CreateGroupBuy_SettingsRoundTrip(t *testing.T) {
	_, h, ctx := newGBHandler(t)
	gb := createGBProto(t, h, ctx, settingsProto())

	want := settingsProto()
	got := gb.Settings
	require.NotNil(t, got)
	assert.Equal(t, want.Title, got.Title)
	assert.Equal(t, want.Description, got.Description)
	assert.True(t, want.Deadline.AsTime().Equal(got.Deadline.AsTime()))
	assert.Equal(t, "JPY", got.SourceCurrency)
	assert.Equal(t, "0.23", got.ExchangeRate)
	assert.Equal(t, "0.22", got.ActualExchangeRate)
	assert.Equal(t, want.Rounding.Method, got.Rounding.Method)
	assert.Equal(t, int32(1), got.Rounding.Digit)
	assert.Equal(t, want.PricingMode, got.PricingMode)
	assert.Equal(t, want.NoticeText, got.NoticeText)
	assert.Equal(t, want.ExpectedArrivalText, got.ExpectedArrivalText)
	assert.Equal(t, want.PickupTiming, got.PickupTiming)
	assert.Equal(t, want.PaymentTiming, got.PaymentTiming)
	assert.Equal(t, want.Payment.TransferInstructions, got.Payment.TransferInstructions)
	assert.True(t, got.Payment.CashEnabled && got.Payment.TransferEnabled)
	require.Len(t, got.PickupOptions, 2)
	assert.Equal(t, v1.PickupType_PICKUP_TYPE_SELF, got.PickupOptions[0].Type)
	assert.Equal(t, "面交（限雙北）", got.PickupOptions[0].Note)
	assert.Equal(t, v1.PickupInfoMode_PICKUP_INFO_MODE_COLLECT, got.PickupOptions[0].InfoMode, "unspecified becomes collect")
	assert.Equal(t, "https://store.example.com/form", got.PickupOptions[1].ExternalUrl)
	assert.Equal(t, int64(60), got.PickupOptions[1].Fee)

	assert.Equal(t, v1.LifecycleStatus_LIFECYCLE_STATUS_DRAFT, gb.Status)
	assert.Equal(t, v1.LifecycleStatus_LIFECYCLE_STATUS_DRAFT, gb.EffectiveStatus)
	assert.True(t, gb.CanManage)
	assert.True(t, gb.IsCreator)
	assert.Equal(t, fixtures.ID("creator-1"), gb.Creator.GetId())
	assert.True(t, gb.CreatedAt.AsTime().Equal(handlerT0))
	assert.Nil(t, gb.PaymentTimingChangedAt)
	assert.Empty(t, gb.CoverImageUrl, "no cover, no address")
}

func TestGroupBuyHandler_CreateGroupBuy_ErrorCodes(t *testing.T) {
	db, h, ctx := newGBHandler(t)
	member := fixtures.AuthContext(fixtures.User(t, db, "member", user.RoleUser))

	_, err := h.CreateGroupBuy(context.Background(), connect.NewRequest(&v1.CreateGroupBuyRequest{Settings: settingsProto()}))
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	_, err = h.CreateGroupBuy(member, connect.NewRequest(&v1.CreateGroupBuyRequest{Settings: settingsProto()}))
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = h.CreateGroupBuy(ctx, connect.NewRequest(&v1.CreateGroupBuyRequest{}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "no settings: no title")
	bad := settingsProto()
	bad.ExchangeRate = "1e-1"
	_, err = h.CreateGroupBuy(ctx, connect.NewRequest(&v1.CreateGroupBuyRequest{Settings: bad}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestGroupBuyHandler_GetGroupBuy_RedactsForGuests(t *testing.T) {
	db, h, ctx := newGBHandler(t)
	gb := createGBProto(t, h, ctx, settingsProto())

	_, err := h.GetGroupBuy(context.Background(), connect.NewRequest(&v1.GetGroupBuyRequest{Id: gb.Id}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "a draft is hidden")

	setGBStatus(t, db, gb.Id, "open")
	resp, err := h.GetGroupBuy(context.Background(), connect.NewRequest(&v1.GetGroupBuyRequest{Id: gb.Id}))
	require.NoError(t, err)
	got := resp.Msg.GroupBuy
	assert.Equal(t, v1.LifecycleStatus_LIFECYCLE_STATUS_OPEN, got.EffectiveStatus)
	assert.False(t, got.CanManage)
	assert.False(t, got.IsCreator)
	assert.Empty(t, got.Settings.ActualExchangeRate)
	assert.Empty(t, got.Settings.Payment.TransferInstructions)
	assert.Empty(t, got.Settings.PickupOptions[1].ExternalUrl)
	assert.Equal(t, "面交（限雙北）", got.Settings.PickupOptions[0].Note)
	assert.Nil(t, got.Managers)
	assert.Nil(t, got.Invites)
	assert.Zero(t, got.OrderCount)

	resp, err = h.GetGroupBuy(ctx, connect.NewRequest(&v1.GetGroupBuyRequest{Id: gb.Id}))
	require.NoError(t, err)
	assert.Equal(t, "0.22", resp.Msg.GroupBuy.Settings.ActualExchangeRate, "the manager sees it")

	for _, id := range []string{"not-a-uuid", fixtures.ID("no-such-gb")} {
		_, err = h.GetGroupBuy(ctx, connect.NewRequest(&v1.GetGroupBuyRequest{Id: id}))
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err), id)
	}
}

func TestGroupBuyHandler_UpdateGroupBuy(t *testing.T) {
	db, h, ctx := newGBHandler(t)
	gb := createGBProto(t, h, ctx, settingsProto())
	_, err := h.AddProduct(ctx, connect.NewRequest(&v1.AddProductRequest{GroupBuyId: gb.Id, Product: &v1.ProductInput{Name: "抹茶", PriceOriginal: "300"}}))
	require.NoError(t, err)

	s := settingsProto()
	s.ExchangeRate = "0.3"
	s.PaymentTiming = v1.PaymentTiming_PAYMENT_TIMING_AT_ORDER
	resp, err := h.UpdateGroupBuy(ctx, connect.NewRequest(&v1.UpdateGroupBuyRequest{Id: gb.Id, Settings: s}))
	require.NoError(t, err)
	assert.Equal(t, "0.3", resp.Msg.GroupBuy.Settings.ExchangeRate)
	require.NotNil(t, resp.Msg.GroupBuy.PaymentTimingChangedAt)
	require.Len(t, resp.Msg.RepricedProducts, 1)
	assert.Equal(t, "抹茶", resp.Msg.RepricedProducts[0].Name)
	assert.Equal(t, int64(90), resp.Msg.RepricedProducts[0].PriceFinal, "300 x 0.3, down to tens")

	bad := settingsProto()
	bad.SourceCurrency = "jpy"
	_, err = h.UpdateGroupBuy(ctx, connect.NewRequest(&v1.UpdateGroupBuyRequest{Id: gb.Id, Settings: bad}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = h.UpdateGroupBuy(ctx, connect.NewRequest(&v1.UpdateGroupBuyRequest{Id: "not-a-uuid", Settings: settingsProto()}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	setGBStatus(t, db, gb.Id, "archived")
	_, err = h.UpdateGroupBuy(ctx, connect.NewRequest(&v1.UpdateGroupBuyRequest{Id: gb.Id, Settings: settingsProto()}))
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	assert.Contains(t, err.Error(), "團購已封存，請先還原成已截止")
}

func TestGroupBuyHandler_UpdateGroupBuyStatus(t *testing.T) {
	db, h, ctx := newGBHandler(t)
	gb := createGBProto(t, h, ctx, settingsProto())
	status := func(ctx context.Context, id string, to v1.LifecycleStatus) (*connect.Response[v1.UpdateGroupBuyStatusResponse], error) {
		return h.UpdateGroupBuyStatus(ctx, connect.NewRequest(&v1.UpdateGroupBuyStatusRequest{Id: id, Status: to}))
	}

	_, err := status(ctx, gb.Id, v1.LifecycleStatus_LIFECYCLE_STATUS_OPEN)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "no product yet")
	_, err = h.AddProduct(ctx, connect.NewRequest(&v1.AddProductRequest{GroupBuyId: gb.Id, Product: &v1.ProductInput{Name: "抹茶", PriceOriginal: "300"}}))
	require.NoError(t, err)

	resp, err := status(ctx, gb.Id, v1.LifecycleStatus_LIFECYCLE_STATUS_OPEN)
	require.NoError(t, err)
	assert.Equal(t, v1.LifecycleStatus_LIFECYCLE_STATUS_OPEN, resp.Msg.GroupBuy.Status)
	assert.Equal(t, v1.LifecycleStatus_LIFECYCLE_STATUS_OPEN, resp.Msg.GroupBuy.EffectiveStatus)

	_, err = status(ctx, gb.Id, v1.LifecycleStatus_LIFECYCLE_STATUS_UNSPECIFIED)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = h.UpdateGroupBuyStatus(ctx, connect.NewRequest(&v1.UpdateGroupBuyStatusRequest{
		Id: gb.Id, Status: v1.LifecycleStatus_LIFECYCLE_STATUS_CLOSED, ClearDeadline: true,
	}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "deadline only when opening")
	_, err = status(ctx, "not-a-uuid", v1.LifecycleStatus_LIFECYCLE_STATUS_CLOSED)
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = status(context.Background(), gb.Id, v1.LifecycleStatus_LIFECYCLE_STATUS_CLOSED)
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	_, err = status(fixtures.AuthContext(fixtures.User(t, db, "stranger", user.RoleOrganizer)), gb.Id, v1.LifecycleStatus_LIFECYCLE_STATUS_CLOSED)
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	_, err = h.UpdateGroupBuyStatus(ctx, connect.NewRequest(&v1.UpdateGroupBuyStatusRequest{
		Id: gb.Id, Status: v1.LifecycleStatus_LIFECYCLE_STATUS_CLOSED,
	}))
	require.NoError(t, err)
	// The deadline in the settings (two days out) is in the future: reopening works,
	// and a new deadline in the past is rejected.
	_, err = h.UpdateGroupBuyStatus(ctx, connect.NewRequest(&v1.UpdateGroupBuyStatusRequest{
		Id: gb.Id, Status: v1.LifecycleStatus_LIFECYCLE_STATUS_OPEN, NewDeadline: timestamppb.New(handlerT0.Add(-time.Hour)),
	}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	resp, err = h.UpdateGroupBuyStatus(ctx, connect.NewRequest(&v1.UpdateGroupBuyStatusRequest{
		Id: gb.Id, Status: v1.LifecycleStatus_LIFECYCLE_STATUS_OPEN, ClearDeadline: true,
	}))
	require.NoError(t, err)
	assert.Nil(t, resp.Msg.GroupBuy.Settings.Deadline)
}

func TestGroupBuyHandler_DeleteGroupBuy(t *testing.T) {
	db, h, ctx := newGBHandler(t)
	del := func(ctx context.Context, id string) error {
		_, err := h.DeleteGroupBuy(ctx, connect.NewRequest(&v1.DeleteGroupBuyRequest{Id: id}))
		return err
	}
	withOrder := createGBProto(t, h, ctx, settingsProto())
	setGBStatus(t, db, withOrder.Id, "open")
	fixtures.Order(t, db, "order-1", withOrder.Id, fixtures.User(t, db, "buyer", user.RoleUser).ID)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(del(ctx, withOrder.Id)))

	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(del(ctx, "not-a-uuid")))
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(del(context.Background(), withOrder.Id)))
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(del(fixtures.AuthContext(fixtures.User(t, db, "stranger", user.RoleOrganizer)), withOrder.Id)))

	plain := createGBProto(t, h, ctx, settingsProto())
	require.NoError(t, del(ctx, plain.Id))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(del(ctx, plain.Id)))
}

func TestGroupBuyHandler_TransferGroupBuy(t *testing.T) {
	db, h, ctx := newGBHandler(t)
	gb := createGBProto(t, h, ctx, settingsProto())
	heir := fixtures.User(t, db, "heir", user.RoleOrganizer)
	transfer := func(ctx context.Context, id, to string) (*connect.Response[v1.TransferGroupBuyResponse], error) {
		return h.TransferGroupBuy(ctx, connect.NewRequest(&v1.TransferGroupBuyRequest{Id: id, NewCreatorUserId: to}))
	}

	_, err := transfer(ctx, "not-a-uuid", heir.ID)
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = transfer(ctx, gb.Id, "not-a-uuid")
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = transfer(ctx, gb.Id, fixtures.ID("no-such-user"))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = transfer(ctx, gb.Id, gb.Creator.Id)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = transfer(context.Background(), gb.Id, heir.ID)
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	_, err = transfer(fixtures.AuthContext(heir), gb.Id, heir.ID)
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "a draft is hidden from others")
	setGBStatus(t, db, gb.Id, "open")
	_, err = transfer(fixtures.AuthContext(heir), gb.Id, heir.ID)
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	resp, err := transfer(ctx, gb.Id, heir.ID)
	require.NoError(t, err)
	assert.Equal(t, heir.ID, resp.Msg.GroupBuy.Creator.Id)
	assert.True(t, resp.Msg.GroupBuy.CanManage)
	assert.False(t, resp.Msg.GroupBuy.IsCreator)
}

func TestGroupBuyHandler_AddProduct(t *testing.T) {
	_, h, ctx := newGBHandler(t)
	gb := createGBProto(t, h, ctx, settingsProto())

	maxQty := int32(5)
	added, err := h.AddProduct(ctx, connect.NewRequest(&v1.AddProductRequest{
		GroupBuyId: gb.Id,
		Product: &v1.ProductInput{
			Name:             "New Product",
			PriceOriginal:    "200",
			ExternalImageUrl: "https://img.example.jp/p.png",
			SourceUrl:        "https://shop.example.jp/p",
			Specs:            []*v1.SpecInput{{Name: "", MaxQuantity: &maxQty}},
		},
	}))
	require.NoError(t, err)
	p := added.Msg.Product

	getResp, err := h.GetGroupBuy(ctx, connect.NewRequest(&v1.GetGroupBuyRequest{Id: gb.Id}))
	require.NoError(t, err)
	require.Len(t, getResp.Msg.Products, 1)
	got := getResp.Msg.Products[0]
	assert.Equal(t, "New Product", got.Name)
	assert.Equal(t, "200", got.PriceOriginal)
	assert.Empty(t, got.ExchangeRate, "inherits the group buy's rate")
	assert.Equal(t, "https://img.example.jp/p.png", got.ImageUrl, "an external image is shown as it is")
	assert.Equal(t, "https://shop.example.jp/p", got.SourceUrl)
	require.Len(t, got.Specs, 1)
	assert.True(t, got.Specs[0].IsDefault)
	assert.Equal(t, int32(5), got.Specs[0].GetMaxQuantity())
	assert.Equal(t, int32(5), got.Specs[0].GetRemaining())
	assert.Zero(t, got.Specs[0].OrderedQuantity)
	assert.Equal(t, int32(1), getResp.Msg.GroupBuy.ProductCount)
	assert.Equal(t, p.Id, got.Id)

	upd, err := h.UpdateProduct(ctx, connect.NewRequest(&v1.UpdateProductRequest{
		ProductId: p.Id,
		Product:   &v1.ProductInput{Name: "Renamed", PriceOriginal: "300"},
	}))
	require.NoError(t, err)
	assert.Equal(t, "Renamed", upd.Msg.Product.Name)
	assert.Equal(t, p.Specs[0].Id, upd.Msg.Product.Specs[0].Id, "empty specs keep the default spec")
	assert.Equal(t, int32(5), upd.Msg.Product.Specs[0].GetMaxQuantity())

	for _, tc := range []struct {
		name string
		err  error
		code connect.Code
	}{
		{"bad product id", func() error {
			_, err := h.UpdateProduct(ctx, connect.NewRequest(&v1.UpdateProductRequest{ProductId: "x", Product: &v1.ProductInput{Name: "a", PriceOriginal: "1"}}))
			return err
		}(), connect.CodeNotFound},
		{"bad spec id", func() error {
			_, err := h.UpdateProduct(ctx, connect.NewRequest(&v1.UpdateProductRequest{ProductId: p.Id,
				Product: &v1.ProductInput{Name: "a", PriceOriginal: "1", Specs: []*v1.SpecInput{{Id: "x"}}}}))
			return err
		}(), connect.CodeNotFound},
		{"bad price", func() error {
			_, err := h.AddProduct(ctx, connect.NewRequest(&v1.AddProductRequest{GroupBuyId: gb.Id, Product: &v1.ProductInput{Name: "a", PriceOriginal: "1.234"}}))
			return err
		}(), connect.CodeInvalidArgument},
		{"no product", func() error {
			_, err := h.AddProduct(ctx, connect.NewRequest(&v1.AddProductRequest{GroupBuyId: gb.Id}))
			return err
		}(), connect.CodeInvalidArgument},
		{"bad group buy id", func() error {
			_, err := h.AddProduct(ctx, connect.NewRequest(&v1.AddProductRequest{GroupBuyId: "x", Product: &v1.ProductInput{Name: "a", PriceOriginal: "1"}}))
			return err
		}(), connect.CodeNotFound},
		{"delete bad id", func() error {
			_, err := h.DeleteProduct(ctx, connect.NewRequest(&v1.DeleteProductRequest{ProductId: "x"}))
			return err
		}(), connect.CodeNotFound},
	} {
		assert.Equal(t, tc.code, connect.CodeOf(tc.err), tc.name)
	}

	_, err = h.DeleteProduct(ctx, connect.NewRequest(&v1.DeleteProductRequest{ProductId: p.Id}))
	require.NoError(t, err)
	_, err = h.DeleteProduct(ctx, connect.NewRequest(&v1.DeleteProductRequest{ProductId: p.Id}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

func TestGroupBuyHandler_ListManagerGroupBuys(t *testing.T) {
	db, h, ctx := newGBHandler(t)
	gb := createGBProto(t, h, ctx, settingsProto())
	member := fixtures.User(t, db, "member", user.RoleUser)
	fixtures.Order(t, db, "order-1", gb.Id, member.ID)

	resp, err := h.ListManagerGroupBuys(ctx, connect.NewRequest(&v1.ListManagerGroupBuysRequest{Page: &v1.Page{Limit: 10}}))
	require.NoError(t, err)
	require.Len(t, resp.Msg.GroupBuys, 1)
	assert.Equal(t, int32(1), resp.Msg.PageInfo.Total)
	row := resp.Msg.GroupBuys[0]
	assert.Equal(t, gb.Id, row.GroupBuy.Id)
	assert.Equal(t, int32(1), row.OrderCount)
	assert.Zero(t, row.ItemQuantity)
	assert.Zero(t, row.PendingPaymentCount, "no payment records in this test")
	assert.Equal(t, "0.22", row.GroupBuy.Settings.ActualExchangeRate, "the manager's own list keeps private settings")

	_, err = h.ListManagerGroupBuys(context.Background(), connect.NewRequest(&v1.ListManagerGroupBuysRequest{}))
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
}

func TestGroupBuyHandler_ListAllGroupBuys_SysadminOnly(t *testing.T) {
	db, h, ctx := newGBHandler(t)
	createGBProto(t, h, ctx, settingsProto())
	admin := fixtures.AuthContext(fixtures.User(t, db, "admin-1", user.RoleSysAdmin))

	resp, err := h.ListAllGroupBuys(admin, connect.NewRequest(&v1.ListAllGroupBuysRequest{Query: "東京"}))
	require.NoError(t, err)
	assert.Len(t, resp.Msg.GroupBuys, 1)
	assert.Equal(t, int32(1), resp.Msg.PageInfo.Total)

	_, err = h.ListAllGroupBuys(ctx, connect.NewRequest(&v1.ListAllGroupBuysRequest{}))
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}

func TestGroupBuyHandler_ListGroupBuys(t *testing.T) {
	db, h, ctx := newGBHandler(t)
	for _, title := range []string{"GB 1", "GB 2"} {
		s := settingsProto()
		s.Title = title
		setGBStatus(t, db, createGBProto(t, h, ctx, s).Id, "open")
	}
	createGBProto(t, h, ctx, settingsProto()) // a draft, not listed

	resp, err := h.ListGroupBuys(context.Background(), connect.NewRequest(&v1.ListGroupBuysRequest{Page: &v1.Page{Limit: 10}}))
	require.NoError(t, err)
	assert.Len(t, resp.Msg.GroupBuys, 2)
	assert.Equal(t, int32(2), resp.Msg.PageInfo.Total)
	for _, gb := range resp.Msg.GroupBuys {
		assert.Empty(t, gb.Settings.ActualExchangeRate)
		assert.Empty(t, gb.Settings.Payment.TransferInstructions)
	}
}

func codeOf(err error) connect.Code { return connect.CodeOf(err) }

func TestGroupBuyHandler_RateRoundingTemplates(t *testing.T) {
	db := pgtest.New(t)
	clk := clock.New(handlerT0)
	h := NewGroupBuyHandler(service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), clk.Now), testImages)
	orgCtx := fixtures.AuthContext(fixtures.User(t, db, "creator-1", user.RoleOrganizer))
	admin := fixtures.AuthContext(fixtures.User(t, db, "admin-1", user.RoleSysAdmin))
	plain := fixtures.AuthContext(fixtures.User(t, db, "plain-1", user.RoleUser))
	tpl := func() *v1.RateRoundingTemplate {
		return &v1.RateRoundingTemplate{
			Name: "日圓", SourceCurrency: "JPY", ExchangeRate: "0.22",
			Rounding: &v1.Rounding{Method: v1.RoundingMethod_ROUNDING_METHOD_ROUND, Digit: 1},
		}
	}
	create := func(ctx context.Context, in *v1.RateRoundingTemplate) (*connect.Response[v1.CreateRateRoundingTemplateResponse], error) {
		return h.CreateRateRoundingTemplate(ctx, connect.NewRequest(&v1.CreateRateRoundingTemplateRequest{Template: in}))
	}

	created, err := create(admin, tpl())
	require.NoError(t, err)
	got := created.Msg.Template
	assert.NotEmpty(t, got.Id)
	assert.Equal(t, "日圓", got.Name)
	assert.Equal(t, "0.22", got.ExchangeRate)
	assert.Equal(t, v1.RoundingMethod_ROUNDING_METHOD_ROUND, got.Rounding.Method)
	assert.Equal(t, int32(1), got.Rounding.Digit)

	// A client-sent id on create is ignored. The clock moves on first so
	// the two templates have distinct created_at for the order check.
	clk.Advance(time.Minute)
	withID := tpl()
	withID.Id = fixtures.ID("client-chosen")
	other, err := create(admin, withID)
	require.NoError(t, err)
	assert.NotEqual(t, withID.Id, other.Msg.Template.Id)

	// Anyone who runs something may list; the order is oldest first.
	list, err := h.ListRateRoundingTemplates(orgCtx, connect.NewRequest(&v1.ListRateRoundingTemplatesRequest{}))
	require.NoError(t, err)
	require.Len(t, list.Msg.Templates, 2)
	assert.Equal(t, got.Id, list.Msg.Templates[0].Id)

	upd := tpl()
	upd.Id, upd.Name, upd.ExchangeRate = got.Id, "改名", "31.5"
	updated, err := h.UpdateRateRoundingTemplate(admin, connect.NewRequest(&v1.UpdateRateRoundingTemplateRequest{Template: upd}))
	require.NoError(t, err)
	assert.Equal(t, "改名", updated.Msg.Template.Name)
	assert.Equal(t, "31.5", updated.Msg.Template.ExchangeRate)

	// Codes.
	_, err = create(context.Background(), tpl())
	assert.Equal(t, connect.CodeUnauthenticated, codeOf(err), "not signed in")
	_, err = create(orgCtx, tpl())
	assert.Equal(t, connect.CodePermissionDenied, codeOf(err), "an organizer may not write")
	_, err = h.ListRateRoundingTemplates(plain, connect.NewRequest(&v1.ListRateRoundingTemplatesRequest{}))
	assert.Equal(t, connect.CodePermissionDenied, codeOf(err), "a user who runs nothing may not list")
	_, err = h.ListRateRoundingTemplates(context.Background(), connect.NewRequest(&v1.ListRateRoundingTemplatesRequest{}))
	assert.Equal(t, connect.CodeUnauthenticated, codeOf(err))

	badRate := tpl()
	badRate.ExchangeRate = "0.1234567"
	_, err = create(admin, badRate)
	assert.Equal(t, connect.CodeInvalidArgument, codeOf(err), "rate with 7 decimals")
	badCurrency := tpl()
	badCurrency.SourceCurrency = "jpy"
	_, err = create(admin, badCurrency)
	assert.Equal(t, connect.CodeInvalidArgument, codeOf(err), "lower-case currency")
	noRounding := tpl()
	noRounding.Rounding = nil
	_, err = create(admin, noRounding)
	assert.Equal(t, connect.CodeInvalidArgument, codeOf(err), "no rounding")
	_, err = create(admin, nil)
	assert.Equal(t, connect.CodeInvalidArgument, codeOf(err), "no template at all")

	missing := tpl()
	missing.Id = fixtures.ID("missing")
	_, err = h.UpdateRateRoundingTemplate(admin, connect.NewRequest(&v1.UpdateRateRoundingTemplateRequest{Template: missing}))
	assert.Equal(t, connect.CodeNotFound, codeOf(err), "update of a template that does not exist")
	notUUID := tpl()
	notUUID.Id = "nope"
	_, err = h.UpdateRateRoundingTemplate(admin, connect.NewRequest(&v1.UpdateRateRoundingTemplateRequest{Template: notUUID}))
	assert.Equal(t, connect.CodeNotFound, codeOf(err), "an id that is no uuid")
	_, err = h.DeleteRateRoundingTemplate(admin, connect.NewRequest(&v1.DeleteRateRoundingTemplateRequest{Id: fixtures.ID("missing")}))
	assert.Equal(t, connect.CodeNotFound, codeOf(err))
	_, err = h.DeleteRateRoundingTemplate(orgCtx, connect.NewRequest(&v1.DeleteRateRoundingTemplateRequest{Id: got.Id}))
	assert.Equal(t, connect.CodePermissionDenied, codeOf(err))

	_, err = h.DeleteRateRoundingTemplate(admin, connect.NewRequest(&v1.DeleteRateRoundingTemplateRequest{Id: got.Id}))
	require.NoError(t, err)
	list, err = h.ListRateRoundingTemplates(admin, connect.NewRequest(&v1.ListRateRoundingTemplatesRequest{}))
	require.NoError(t, err)
	assert.Len(t, list.Msg.Templates, 1)
}

func TestGroupBuyHandler_SpecTemplates(t *testing.T) {
	db, h, orgCtx := newGBHandler(t)
	admin := fixtures.AuthContext(fixtures.User(t, db, "admin-1", user.RoleSysAdmin))
	plain := fixtures.AuthContext(fixtures.User(t, db, "plain-1", user.RoleUser))
	tpl := func() *v1.SpecTemplate { return &v1.SpecTemplate{Name: "服飾", SpecNames: []string{"S", "M", "L"}} }
	create := func(ctx context.Context, in *v1.SpecTemplate) (*connect.Response[v1.CreateSpecTemplateResponse], error) {
		return h.CreateSpecTemplate(ctx, connect.NewRequest(&v1.CreateSpecTemplateRequest{Template: in}))
	}

	created, err := create(admin, tpl())
	require.NoError(t, err)
	got := created.Msg.Template
	assert.NotEmpty(t, got.Id)
	assert.Equal(t, []string{"S", "M", "L"}, got.SpecNames)

	list, err := h.ListSpecTemplates(orgCtx, connect.NewRequest(&v1.ListSpecTemplatesRequest{}))
	require.NoError(t, err)
	require.Len(t, list.Msg.Templates, 1)
	assert.Equal(t, got.Id, list.Msg.Templates[0].Id)

	upd := tpl()
	upd.Id, upd.SpecNames = got.Id, []string{"39", "40"}
	updated, err := h.UpdateSpecTemplate(admin, connect.NewRequest(&v1.UpdateSpecTemplateRequest{Template: upd}))
	require.NoError(t, err)
	assert.Equal(t, []string{"39", "40"}, updated.Msg.Template.SpecNames)

	_, err = create(context.Background(), tpl())
	assert.Equal(t, connect.CodeUnauthenticated, codeOf(err))
	_, err = create(orgCtx, tpl())
	assert.Equal(t, connect.CodePermissionDenied, codeOf(err))
	_, err = h.ListSpecTemplates(plain, connect.NewRequest(&v1.ListSpecTemplatesRequest{}))
	assert.Equal(t, connect.CodePermissionDenied, codeOf(err))

	empty := tpl()
	empty.SpecNames = nil
	_, err = create(admin, empty)
	assert.Equal(t, connect.CodeInvalidArgument, codeOf(err), "no spec names")
	repeated := tpl()
	repeated.SpecNames = []string{"S", "S"}
	_, err = create(admin, repeated)
	assert.Equal(t, connect.CodeInvalidArgument, codeOf(err), "a repeated spec name")

	missing := tpl()
	missing.Id = fixtures.ID("missing")
	_, err = h.UpdateSpecTemplate(admin, connect.NewRequest(&v1.UpdateSpecTemplateRequest{Template: missing}))
	assert.Equal(t, connect.CodeNotFound, codeOf(err))
	_, err = h.DeleteSpecTemplate(admin, connect.NewRequest(&v1.DeleteSpecTemplateRequest{Id: "nope"}))
	assert.Equal(t, connect.CodeNotFound, codeOf(err), "an id that is no uuid")
	_, err = h.DeleteSpecTemplate(orgCtx, connect.NewRequest(&v1.DeleteSpecTemplateRequest{Id: got.Id}))
	assert.Equal(t, connect.CodePermissionDenied, codeOf(err))

	_, err = h.DeleteSpecTemplate(admin, connect.NewRequest(&v1.DeleteSpecTemplateRequest{Id: got.Id}))
	require.NoError(t, err)
	list, err = h.ListSpecTemplates(admin, connect.NewRequest(&v1.ListSpecTemplatesRequest{}))
	require.NoError(t, err)
	assert.Empty(t, list.Msg.Templates)
}

func TestGroupBuyHandler_BatchAddProducts(t *testing.T) {
	db, h, ctx := newGBHandler(t)
	gb := createGBProto(t, h, ctx, settingsProto())
	batch := func(gbID string, dry bool, items ...*v1.ProductInput) (*connect.Response[v1.BatchAddProductsResponse], error) {
		return h.BatchAddProducts(ctx, connect.NewRequest(&v1.BatchAddProductsRequest{GroupBuyId: gbID, Products: items, DryRun: dry}))
	}
	good := &v1.ProductInput{Name: "抹茶", PriceOriginal: "300"}

	bad, err := batch(gb.Id, false, good, &v1.ProductInput{Name: "x", PriceOriginal: "1", Specs: []*v1.SpecInput{{Id: "not-a-uuid", Name: "a"}, {Name: "a"}}}, nil)
	require.NoError(t, err, "item problems are not request errors")
	assert.False(t, bad.Msg.Written)
	assert.Empty(t, bad.Msg.Products)
	var got []string
	for _, e := range bad.Msg.Errors {
		got = append(got, fmt.Sprintf("%d/%d/%s", e.ProductIndex, e.SpecIndex, e.Field))
		assert.NotEmpty(t, e.Message)
	}
	assert.ElementsMatch(t, []string{"1/0/id", "1/1/name", "2/-1/name", "2/-1/price_original"}, got)

	dry, err := batch(gb.Id, true, good)
	require.NoError(t, err)
	assert.False(t, dry.Msg.Written)
	require.Len(t, dry.Msg.Products, 1)
	assert.Equal(t, int64(60), dry.Msg.Products[0].PriceFinal, "300 × 0.23 floored at the tens")

	done, err := batch(gb.Id, false, good, good)
	require.NoError(t, err)
	assert.True(t, done.Msg.Written)
	require.Len(t, done.Msg.Products, 2)
	getResp, err := h.GetGroupBuy(ctx, connect.NewRequest(&v1.GetGroupBuyRequest{Id: gb.Id}))
	require.NoError(t, err)
	assert.Len(t, getResp.Msg.Products, 2)

	_, err = batch(gb.Id, false)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "empty")
	_, err = batch("x", false, good)
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "bad id")
	_, err = batch(gb.Id, false, make([]*v1.ProductInput, service.MaxBatchProducts+1)...)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "over the cap")
	_, err = h.BatchAddProducts(context.Background(), connect.NewRequest(&v1.BatchAddProductsRequest{GroupBuyId: gb.Id, Products: []*v1.ProductInput{good}}))
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	setGBStatus(t, db, gb.Id, "archived")
	_, err = batch(gb.Id, true, good)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
}

func TestGroupBuyHandler_AddProduct_SpecPrices(t *testing.T) {
	_, h, ctx := newGBHandler(t)
	gb := createGBProto(t, h, ctx, settingsProto())

	resp, err := h.AddProduct(ctx, connect.NewRequest(&v1.AddProductRequest{GroupBuyId: gb.Id, Product: &v1.ProductInput{
		Name: "化妝水", PriceOriginal: "1000",
		Specs: []*v1.SpecInput{{Name: "150ml"}, {Name: "300ml", PriceOriginal: "2000"}},
	}}))
	require.NoError(t, err)
	specs := resp.Msg.Product.Specs
	require.Len(t, specs, 2)
	assert.Empty(t, specs[0].PriceOriginal)
	assert.Equal(t, resp.Msg.Product.PriceFinal, specs[0].PriceFinal, "uses the product's price")
	assert.Equal(t, "2000", specs[1].PriceOriginal)
	assert.Greater(t, specs[1].PriceFinal, specs[0].PriceFinal)

	_, err = h.AddProduct(ctx, connect.NewRequest(&v1.AddProductRequest{GroupBuyId: gb.Id, Product: &v1.ProductInput{
		Name: "x", PriceOriginal: "1", Specs: []*v1.SpecInput{{PriceOriginal: "2"}},
	}}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "the default spec has no price of its own")
}
