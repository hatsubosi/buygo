package handler

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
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

func newEventHandler(t *testing.T) (*gorm.DB, *EventHandler, context.Context) {
	t.Helper()
	db := pgtest.New(t)
	h := NewEventHandler(service.NewEventService(postgres.NewEventRepository(db), clock.New(handlerT0).Now), testImages)
	return db, h, fixtures.AuthContext(fixtures.User(t, db, "ev-creator", user.RoleOrganizer))
}

func eventSettingsProto() *v1.EventSettings {
	return &v1.EventSettings{
		Title:                "春季講座",
		Description:          "說明",
		StartTime:            timestamppb.New(handlerT0.Add(240 * time.Hour)),
		EndTime:              timestamppb.New(handlerT0.Add(248 * time.Hour)),
		Location:             "台北",
		TimeZone:             "Asia/Tokyo",
		RegistrationDeadline: timestamppb.New(handlerT0.Add(48 * time.Hour)),
		AllowModification:    true,
		NoticeText:           "請準時",
		Payment:              &v1.PaymentSettings{CashEnabled: true, TransferEnabled: true, TransferInstructions: "郵局 12345"},
		Visibility:           v1.ItemVisibility_ITEM_VISIBILITY_EVERYONE,
	}
}

func TestEventHandler_RoundTrip(t *testing.T) {
	db, h, ctx := newEventHandler(t)
	created, err := h.CreateEvent(ctx, connect.NewRequest(&v1.CreateEventRequest{
		Settings: eventSettingsProto(),
		Items: []*v1.EventItemInput{
			{Name: "上午場", Price: 300, MinParticipants: proto.Int32(2), MaxParticipants: proto.Int32(10),
				StartTime: timestamppb.New(handlerT0.Add(240 * time.Hour)), EndTime: timestamppb.New(handlerT0.Add(243 * time.Hour))},
			{Name: "下午場", Price: 500, AllowMultiple: true},
		},
		Discounts: []*v1.EventDiscount{{MinDistinctItems: 2, DiscountAmount: 100}},
	}))
	if err != nil {
		t.Fatalf("CreateEvent: %v", err)
	}
	ev := created.Msg.Event
	if ev.Status != v1.LifecycleStatus_LIFECYCLE_STATUS_DRAFT || !ev.CanManage || !ev.IsCreator || ev.ItemCount != 2 {
		t.Fatalf("created event = %+v", ev)
	}
	if !proto.Equal(ev.Settings, eventSettingsProto()) {
		t.Fatalf("settings = %v, want %v", ev.Settings, eventSettingsProto())
	}
	items := created.Msg.Items
	if len(items) != 2 || items[0].GetMaxParticipants() != 10 || items[0].GetRemaining() != 10 || !items[0].BelowMinimum ||
		items[1].MaxParticipants != nil || items[1].Remaining != nil || items[1].MinParticipants != nil || !items[1].AllowMultiple {
		t.Fatalf("items = %v", items)
	}
	if len(created.Msg.Discounts) != 1 || created.Msg.Discounts[0].DiscountAmount != 100 {
		t.Fatalf("discounts = %v", created.Msg.Discounts)
	}

	// A guest sees an open event without the transfer instructions.
	if _, err := h.UpdateEventStatus(ctx, connect.NewRequest(&v1.UpdateEventStatusRequest{Id: ev.Id, Status: v1.LifecycleStatus_LIFECYCLE_STATUS_OPEN})); err != nil {
		t.Fatalf("open: %v", err)
	}
	got, err := h.GetEvent(context.Background(), connect.NewRequest(&v1.GetEventRequest{Id: ev.Id}))
	if err != nil {
		t.Fatalf("GetEvent: %v", err)
	}
	if got.Msg.Event.Settings.Payment.TransferInstructions != "" || got.Msg.Event.CanManage || len(got.Msg.Items) != 2 {
		t.Fatalf("guest view = %v", got.Msg)
	}
	list, err := h.ListEvents(context.Background(), connect.NewRequest(&v1.ListEventsRequest{}))
	if err != nil || list.Msg.PageInfo.Total != 1 || len(list.Msg.Events) != 1 {
		t.Fatalf("ListEvents = %v, %v", list, err)
	}

	// Update keeps the first item by id and adds one.
	in := &v1.UpdateEventRequest{Id: ev.Id, Settings: eventSettingsProto(), Items: []*v1.EventItemInput{
		{Id: items[0].Id, Name: "上午場（改）", Price: 350},
		{Name: "晚場", Price: 200},
	}}
	upd, err := h.UpdateEvent(ctx, connect.NewRequest(in))
	if err != nil {
		t.Fatalf("UpdateEvent: %v", err)
	}
	if len(upd.Msg.Items) != 2 || upd.Msg.Items[0].Id != items[0].Id || upd.Msg.Items[0].Name != "上午場（改）" || len(upd.Msg.Discounts) != 0 {
		t.Fatalf("updated items = %v", upd.Msg.Items)
	}
	in.Items[0].Id = "not-a-uuid"
	if _, err := h.UpdateEvent(ctx, connect.NewRequest(in)); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("malformed item id code = %v, want NotFound", connect.CodeOf(err))
	}

	mine, err := h.ListManagerEvents(ctx, connect.NewRequest(&v1.ListManagerEventsRequest{}))
	if err != nil || len(mine.Msg.Events) != 1 || mine.Msg.Events[0].Event.Id != ev.Id {
		t.Fatalf("ListManagerEvents = %v, %v", mine, err)
	}
	admin := fixtures.AuthContext(fixtures.User(t, db, "ev-admin", user.RoleSysAdmin))
	all, err := h.ListAllEvents(admin, connect.NewRequest(&v1.ListAllEventsRequest{Query: "春季"}))
	if err != nil || all.Msg.PageInfo.Total != 1 {
		t.Fatalf("ListAllEvents = %v, %v", all, err)
	}

	// Managers: an invite, a favourite, removal, transfer.
	inv, err := h.CreateEventManagerInvite(ctx, connect.NewRequest(&v1.CreateEventManagerInviteRequest{EventId: ev.Id}))
	if err != nil || inv.Msg.Token == "" || inv.Msg.Invite.Id == "" {
		t.Fatalf("CreateEventManagerInvite = %v, %v", inv, err)
	}
	if _, err := h.RevokeEventManagerInvite(ctx, connect.NewRequest(&v1.RevokeEventManagerInviteRequest{InviteId: inv.Msg.Invite.Id})); err != nil {
		t.Fatalf("RevokeEventManagerInvite: %v", err)
	}
	creator := fixtures.ID("ev-creator")
	helper := fixtures.User(t, db, "ev-helper", user.RoleUser)
	fixtures.EventManager(t, db, ev.Id, helper.ID)
	fixtures.FavoriteManager(t, db, creator, helper.ID)
	added, err := h.AddEventManagersFromFavorites(ctx, connect.NewRequest(&v1.AddEventManagersFromFavoritesRequest{EventId: ev.Id, UserIds: []string{helper.ID}}))
	if err != nil || len(added.Msg.Managers) != 1 {
		t.Fatalf("AddEventManagersFromFavorites = %v, %v", added, err)
	}
	if _, err := h.AddEventManagersFromFavorites(ctx, connect.NewRequest(&v1.AddEventManagersFromFavoritesRequest{EventId: ev.Id, UserIds: []string{"x"}})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("malformed user id code = %v", connect.CodeOf(err))
	}
	if _, err := h.RemoveEventManager(ctx, connect.NewRequest(&v1.RemoveEventManagerRequest{EventId: ev.Id, UserId: helper.ID})); err != nil {
		t.Fatalf("RemoveEventManager: %v", err)
	}
	tr, err := h.TransferEvent(ctx, connect.NewRequest(&v1.TransferEventRequest{Id: ev.Id, NewCreatorUserId: helper.ID}))
	if err != nil || tr.Msg.Event.IsCreator || tr.Msg.Event.Creator.GetId() != helper.ID {
		t.Fatalf("TransferEvent = %v, %v", tr, err)
	}
	if _, err := h.DeleteEvent(ctx, connect.NewRequest(&v1.DeleteEventRequest{Id: ev.Id})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("delete by the old creator code = %v, want PermissionDenied", connect.CodeOf(err))
	}
	if _, err := h.DeleteEvent(fixtures.AuthContext(helper), connect.NewRequest(&v1.DeleteEventRequest{Id: ev.Id})); err != nil {
		t.Fatalf("DeleteEvent: %v", err)
	}
	if _, err := h.GetEvent(ctx, connect.NewRequest(&v1.GetEventRequest{Id: "bad"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("malformed id code = %v", connect.CodeOf(err))
	}
}
