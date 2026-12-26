package handler

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/adapter/memory"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
)

// TestRule_NT25_HandlerSetsTheWebhook: both RPCs answer with the flags and
// never the address.
func TestRule_NT25_HandlerSetsTheWebhook(t *testing.T) {
	token := strings.Repeat("hookSECRET_-", 4)
	url := "https://discord.com/api/webhooks/123456789012345678/" + token

	db, _, ctx := newGBHandler(t)
	h := NewGroupBuyHandler(service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), clock.New(handlerT0).Now,
		service.WithDiscord()), testImages)
	gb := createGBProto(t, h, ctx, settingsProto())
	set := func(id, url string) (*connect.Response[v1.SetGroupBuyDiscordWebhookResponse], error) {
		return h.SetGroupBuyDiscordWebhook(ctx, connect.NewRequest(&v1.SetGroupBuyDiscordWebhookRequest{Id: id, WebhookUrl: url}))
	}
	_, err := set("not-a-uuid", url)
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = set(gb.Id, "https://example.org/"+token)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	assert.NotContains(t, err.Error(), token)
	resp, err := set(gb.Id, url)
	require.NoError(t, err)
	got := resp.Msg.GroupBuy
	assert.True(t, got.DiscordEnabled && got.DiscordWebhookSet)
	assert.False(t, got.DiscordWebhookFailed)
	text, err := protojson.Marshal(resp.Msg)
	require.NoError(t, err)
	assert.NotContains(t, string(text), token)

	eh := NewEventHandler(service.NewEventService(postgres.NewEventRepository(db), clock.New(handlerT0).Now,
		service.WithEventDiscord()), testImages)
	created, err := eh.CreateEvent(ctx, connect.NewRequest(&v1.CreateEventRequest{Settings: eventSettingsProto()}))
	require.NoError(t, err)
	_, err = eh.SetEventDiscordWebhook(ctx, connect.NewRequest(&v1.SetEventDiscordWebhookRequest{Id: "x"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	evResp, err := eh.SetEventDiscordWebhook(ctx, connect.NewRequest(&v1.SetEventDiscordWebhookRequest{
		Id: created.Msg.Event.Id, WebhookUrl: url}))
	require.NoError(t, err)
	assert.True(t, evResp.Msg.Event.DiscordEnabled && evResp.Msg.Event.DiscordWebhookSet)
	text, err = protojson.Marshal(evResp.Msg)
	require.NoError(t, err)
	assert.NotContains(t, string(text), token)
}

// TestRule_NT32_HandlerSendsATest: both RPCs post to the stored address and
// answer without it.
func TestRule_NT32_HandlerSendsATest(t *testing.T) {
	token := strings.Repeat("hookSECRET_-", 4)
	url := "https://discord.com/api/webhooks/123456789012345678/" + token

	db, _, ctx := newGBHandler(t)
	clk := clock.New(handlerT0)
	channel, err := service.NewChannelService(postgres.NewNotificationRepository(db), silentPoster{},
		memory.NewRateLimiter(0.1, 1, clk.Now), clk.Now, "https://buygo.example")
	require.NoError(t, err)
	h := NewGroupBuyHandler(service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), clk.Now,
		service.WithDiscord(channel)), testImages)
	gb := createGBProto(t, h, ctx, settingsProto())
	send := func(id string) (*connect.Response[v1.SendGroupBuyDiscordTestResponse], error) {
		return h.SendGroupBuyDiscordTest(ctx, connect.NewRequest(&v1.SendGroupBuyDiscordTestRequest{Id: id}))
	}
	_, err = send("not-a-uuid")
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = send(gb.Id)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	_, err = h.SetGroupBuyDiscordWebhook(ctx, connect.NewRequest(&v1.SetGroupBuyDiscordWebhookRequest{Id: gb.Id, WebhookUrl: url}))
	require.NoError(t, err)
	resp, err := send(gb.Id)
	require.NoError(t, err)
	assert.True(t, resp.Msg.GroupBuy.DiscordWebhookSet)
	assert.False(t, resp.Msg.GroupBuy.DiscordWebhookFailed)
	text, err := protojson.Marshal(resp.Msg)
	require.NoError(t, err)
	assert.NotContains(t, string(text), token)
	_, err = send(gb.Id)
	assert.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))

	eh := NewEventHandler(service.NewEventService(postgres.NewEventRepository(db), clk.Now,
		service.WithEventDiscord(channel)), testImages)
	created, err := eh.CreateEvent(ctx, connect.NewRequest(&v1.CreateEventRequest{Settings: eventSettingsProto()}))
	require.NoError(t, err)
	_, err = eh.SendEventDiscordTest(ctx, connect.NewRequest(&v1.SendEventDiscordTestRequest{Id: "x"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = eh.SetEventDiscordWebhook(ctx, connect.NewRequest(&v1.SetEventDiscordWebhookRequest{
		Id: created.Msg.Event.Id, WebhookUrl: url}))
	require.NoError(t, err)
	evResp, err := eh.SendEventDiscordTest(ctx, connect.NewRequest(&v1.SendEventDiscordTestRequest{Id: created.Msg.Event.Id}))
	require.NoError(t, err)
	assert.True(t, evResp.Msg.Event.DiscordWebhookSet)
	text, err = protojson.Marshal(evResp.Msg)
	require.NoError(t, err)
	assert.NotContains(t, string(text), token)
}

// silentPoster takes every message.
type silentPoster struct{}

func (silentPoster) Post(context.Context, string, string) error { return nil }
