package handler

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/visibility"
)

func TestRule_GB25_VisibilityProtoMapping(t *testing.T) {
	assert.Equal(t, visibility.Unspecified, fromProtoVisibility(v1.ItemVisibility_ITEM_VISIBILITY_UNSPECIFIED))
	assert.Equal(t, visibility.Everyone, fromProtoVisibility(v1.ItemVisibility_ITEM_VISIBILITY_EVERYONE))
	assert.Equal(t, visibility.SignedIn, fromProtoVisibility(v1.ItemVisibility_ITEM_VISIBILITY_SIGNED_IN))
	unknown := fromProtoVisibility(v1.ItemVisibility(99))
	assert.NotContains(t, []visibility.Visibility{visibility.Unspecified, visibility.Everyone, visibility.SignedIn}, unknown,
		"a value this API does not know is not saved as one it does")

	assert.Equal(t, v1.ItemVisibility_ITEM_VISIBILITY_EVERYONE, toProtoVisibility(visibility.Everyone))
	assert.Equal(t, v1.ItemVisibility_ITEM_VISIBILITY_EVERYONE, toProtoVisibility(visibility.Unspecified))
	assert.Equal(t, v1.ItemVisibility_ITEM_VISIBILITY_SIGNED_IN, toProtoVisibility(visibility.SignedIn))
}

// GB-25: the group buy RPCs carry the setting; a guest is answered
// Unauthenticated for a signed-in one that is open, NotFound for a draft.
func TestRule_GB25_GroupBuyHandlerCarriesTheSetting(t *testing.T) {
	db, h, ctx := newGBHandler(t)

	unset := createGBProto(t, h, ctx, settingsProto())
	assert.Equal(t, v1.ItemVisibility_ITEM_VISIBILITY_EVERYONE, unset.Settings.Visibility, "unspecified is everyone")

	s := settingsProto()
	s.Visibility = v1.ItemVisibility_ITEM_VISIBILITY_SIGNED_IN
	gb := createGBProto(t, h, ctx, s)
	assert.Equal(t, v1.ItemVisibility_ITEM_VISIBILITY_SIGNED_IN, gb.Settings.Visibility)

	guest := context.Background()
	_, err := h.GetGroupBuy(guest, connect.NewRequest(&v1.GetGroupBuyRequest{Id: gb.Id}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "a draft is not revealed")
	setGBStatus(t, db, gb.Id, "open")
	resp, err := h.GetGroupBuy(guest, connect.NewRequest(&v1.GetGroupBuyRequest{Id: gb.Id}))
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	assert.Nil(t, resp)
	got, err := h.GetGroupBuy(ctx, connect.NewRequest(&v1.GetGroupBuyRequest{Id: gb.Id}))
	require.NoError(t, err)
	assert.Equal(t, v1.ItemVisibility_ITEM_VISIBILITY_SIGNED_IN, got.Msg.GroupBuy.Settings.Visibility)

	list, err := h.ListGroupBuys(guest, connect.NewRequest(&v1.ListGroupBuysRequest{}))
	require.NoError(t, err)
	assert.Empty(t, list.Msg.GroupBuys)

	s.Visibility = v1.ItemVisibility(99)
	_, err = h.CreateGroupBuy(ctx, connect.NewRequest(&v1.CreateGroupBuyRequest{Settings: s}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "a value of a newer API is refused")
}

// EV-07: the same for events.
func TestRule_EV07_EventHandlerCarriesTheSetting(t *testing.T) {
	_, h, ctx := newEventHandler(t)
	create := func(v v1.ItemVisibility) (*v1.Event, error) {
		s := eventSettingsProto()
		s.Visibility = v
		r, err := h.CreateEvent(ctx, connect.NewRequest(&v1.CreateEventRequest{Settings: s,
			Items: []*v1.EventItemInput{{Name: "上午場", Price: 300}}}))
		if err != nil {
			return nil, err
		}
		return r.Msg.Event, nil
	}
	unset, err := create(v1.ItemVisibility_ITEM_VISIBILITY_UNSPECIFIED)
	require.NoError(t, err)
	assert.Equal(t, v1.ItemVisibility_ITEM_VISIBILITY_EVERYONE, unset.Settings.Visibility)
	ev, err := create(v1.ItemVisibility_ITEM_VISIBILITY_SIGNED_IN)
	require.NoError(t, err)
	assert.Equal(t, v1.ItemVisibility_ITEM_VISIBILITY_SIGNED_IN, ev.Settings.Visibility)

	guest := context.Background()
	_, err = h.GetEvent(guest, connect.NewRequest(&v1.GetEventRequest{Id: ev.Id}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "a draft is not revealed")
	_, err = h.UpdateEventStatus(ctx, connect.NewRequest(&v1.UpdateEventStatusRequest{Id: ev.Id, Status: v1.LifecycleStatus_LIFECYCLE_STATUS_OPEN}))
	require.NoError(t, err)
	resp, err := h.GetEvent(guest, connect.NewRequest(&v1.GetEventRequest{Id: ev.Id}))
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	assert.Nil(t, resp)
	list, err := h.ListEvents(guest, connect.NewRequest(&v1.ListEventsRequest{}))
	require.NoError(t, err)
	assert.Empty(t, list.Msg.Events)

	_, err = create(v1.ItemVisibility(99))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}
