package service_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// hookToken is a made-up webhook token, unlike any other text in a test.
var hookToken = strings.Repeat("hookSECRET_-", 4)

var hookURL = "https://discord.com/api/webhooks/123456789012345678/" + hookToken

// channels makes the shop's writes record channel messages.
func (sh *shop) channels() *shop {
	sh.svc = service.NewGroupBuyService(postgres.NewGroupBuyRepository(sh.db), sh.clk.Now, service.WithDiscord())
	return sh
}

// storedHook is the webhook column of the row id of table, "" for NULL.
func storedHook(t *testing.T, sh *shop, table, id string) (url string, failed bool) {
	t.Helper()
	var row struct {
		URL    string
		Failed bool
	}
	require.NoError(t, sh.db.Raw(`SELECT coalesce(discord_webhook_url, '') AS url,
		discord_webhook_failed_at IS NOT NULL AS failed FROM `+table+` WHERE id = ?`, id).Scan(&row).Error)
	return row.URL, row.Failed
}

func TestRule_NT25_SettingTheWebhook(t *testing.T) {
	sh := newShop(t).channels()
	other := newShopIn(t, sh.db, "other").channels()
	id := sh.gb.ID

	for who, ctx := range sh.managerContexts(t) {
		v, err := sh.svc.SetDiscordWebhook(ctx, id, hookURL)
		if who == "token" {
			assert.ErrorIs(t, err, service.ErrPermissionDenied, who)
			continue
		}
		require.NoError(t, err, who)
		assert.True(t, v.DiscordEnabled, who)
		assert.True(t, v.GroupBuy.DiscordSet, who)
		assert.False(t, v.GroupBuy.DiscordFailed, who)
		assert.NotContains(t, jsonText(t, v), hookToken, "write-only")
		v, err = sh.svc.SetDiscordWebhook(ctx, id, "")
		require.NoError(t, err, who)
		assert.False(t, v.GroupBuy.DiscordSet, who)
	}

	_, err := sh.svc.SetDiscordWebhook(sh.orgCtx, id,
		strings.Replace(hookURL, "discord.com", "discordapp.com", 1))
	require.NoError(t, err)
	url, _ := storedHook(t, sh, "group_buys", id)
	assert.Equal(t, hookURL, url, "stored as discord.com")

	// A new address forgets that the old one did not work.
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET discord_webhook_failed_at = now() WHERE id = ?`, id).Error)
	v, err := sh.svc.GetGroupBuy(sh.orgCtx, id)
	require.NoError(t, err)
	assert.True(t, v.GroupBuy.DiscordFailed)
	v, err = sh.svc.SetDiscordWebhook(sh.orgCtx, id, hookURL)
	require.NoError(t, err)
	assert.False(t, v.GroupBuy.DiscordFailed)

	bad := "https://example.org/" + hookToken
	_, err = sh.svc.SetDiscordWebhook(sh.orgCtx, id, bad)
	require.ErrorIs(t, err, service.ErrInvalidArgument)
	assert.NotContains(t, err.Error(), hookToken)
	assert.NotContains(t, err.Error(), "example.org")

	// AZ-01: nobody else reaches it, and nothing changes.
	_, buyerCtx := sh.buyer(t)
	sh.save(t, buyerCtx, sh.order(want(sh.s, 1)))
	for _, c := range []struct {
		name string
		ctx  context.Context
		id   string
		want error
	}{
		{"not signed in", context.Background(), id, service.ErrUnauthorized},
		{"a buyer", buyerCtx, id, service.ErrPermissionDenied},
		{"another group buy's organizer", other.orgCtx, id, service.ErrPermissionDenied},
		{"a missing group buy", sh.orgCtx, testid.ID("no-such-gb"), service.ErrNotFound},
		{"no id", sh.orgCtx, "", service.ErrNotFound},
	} {
		for _, url := range []string{"", strings.Replace(hookURL, "123", "999", 1)} {
			_, err := sh.svc.SetDiscordWebhook(c.ctx, c.id, url)
			assert.ErrorIs(t, err, c.want, c.name)
		}
	}
	url, _ = storedHook(t, sh, "group_buys", id)
	assert.Equal(t, hookURL, url)
	url, _ = storedHook(t, sh, "group_buys", other.gb.ID)
	assert.Empty(t, url)

	// Switched off, nobody can set one.
	off := service.NewGroupBuyService(postgres.NewGroupBuyRepository(sh.db), sh.clk.Now)
	_, err = off.SetDiscordWebhook(sh.orgCtx, id, hookURL)
	assert.ErrorIs(t, err, service.ErrFailedPrecondition)

	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET status = 'archived', archived_at = now() WHERE id = ?`, id).Error)
	_, err = sh.svc.SetDiscordWebhook(sh.orgCtx, id, "")
	assert.ErrorIs(t, err, service.ErrFailedPrecondition, "archived")
	url, _ = storedHook(t, sh, "group_buys", id)
	assert.Equal(t, hookURL, url)
}

// TestRule_NT25_ClearableWhenSwitchedOff: an address stored while the site
// had channels on can still be taken away, by those who run it only.
func TestRule_NT25_ClearableWhenSwitchedOff(t *testing.T) {
	sh := newShop(t).channels()
	_, err := sh.svc.SetDiscordWebhook(sh.orgCtx, sh.gb.ID, hookURL)
	require.NoError(t, err)
	off := service.NewGroupBuyService(postgres.NewGroupBuyRepository(sh.db), sh.clk.Now)
	_, buyerCtx := sh.buyer(t)
	sh.save(t, buyerCtx, sh.order(want(sh.s, 1)))
	_, err = off.SetDiscordWebhook(buyerCtx, sh.gb.ID, "")
	assert.ErrorIs(t, err, service.ErrPermissionDenied)
	v, err := off.SetDiscordWebhook(sh.orgCtx, sh.gb.ID, "")
	require.NoError(t, err)
	assert.False(t, v.DiscordEnabled || v.GroupBuy.DiscordSet)
	url, _ := storedHook(t, sh, "group_buys", sh.gb.ID)
	assert.Empty(t, url)

	e := newEvEnv(t)
	id := e.createEvent(t, nil).Event.ID
	require.NoError(t, e.db.Exec(`UPDATE events SET discord_webhook_url = ? WHERE id = ?`, hookURL, id).Error)
	_, err = e.events.SetDiscordWebhook(e.orgCtx, id, hookURL)
	assert.ErrorIs(t, err, service.ErrFailedPrecondition)
	_, err = e.events.SetDiscordWebhook(e.orgCtx, id, "")
	require.NoError(t, err)
	var stored int64
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM events WHERE discord_webhook_url IS NOT NULL`).Scan(&stored).Error)
	assert.Zero(t, stored)
}

// TestRule_NT25_SettingsLeaveTheWebhook: saving the settings neither carries
// nor clears it.
func TestRule_NT25_SettingsLeaveTheWebhook(t *testing.T) {
	sh := newShop(t).channels()
	_, err := sh.svc.SetDiscordWebhook(sh.orgCtx, sh.gb.ID, hookURL)
	require.NoError(t, err)
	v, _, err := sh.svc.UpdateGroupBuy(sh.orgCtx, sh.gb.ID, shopSettings())
	require.NoError(t, err)
	assert.True(t, v.GroupBuy.DiscordSet && v.DiscordEnabled)
	url, _ := storedHook(t, sh, "group_buys", sh.gb.ID)
	assert.Equal(t, hookURL, url)
}

// TestRule_NT25_FlagsOnlyForThoseWhoRunIt: members and guests get neither
// flag, and with the feature off nobody does (A-1b, GB-19).
func TestRule_NT25_FlagsOnlyForThoseWhoRunIt(t *testing.T) {
	sh := newShop(t).channels()
	_, err := sh.svc.SetDiscordWebhook(sh.orgCtx, sh.gb.ID, hookURL)
	require.NoError(t, err)
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET discord_webhook_failed_at = now() WHERE id = ?`, sh.gb.ID).Error)
	_, buyerCtx := sh.buyer(t)
	sh.save(t, buyerCtx, sh.order(want(sh.s, 1)))
	stranger := fixtures.AuthContext(fixtures.User(t, sh.db, "stranger", user.RoleUser))
	for name, ctx := range map[string]context.Context{"guest": context.Background(), "stranger": stranger, "buyer": buyerCtx} {
		v, err := sh.svc.GetGroupBuy(ctx, sh.gb.ID)
		require.NoError(t, err, name)
		assert.False(t, v.DiscordEnabled || v.GroupBuy.DiscordSet || v.GroupBuy.DiscordFailed, name)
		assert.NotContains(t, jsonText(t, v), hookToken, name)
	}
	v, err := sh.svc.GetGroupBuy(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	assert.True(t, v.DiscordEnabled && v.GroupBuy.DiscordSet && v.GroupBuy.DiscordFailed)
	assert.NotContains(t, jsonText(t, v), hookToken)

	off := service.NewGroupBuyService(postgres.NewGroupBuyRepository(sh.db), sh.clk.Now)
	v, err = off.GetGroupBuy(sh.orgCtx, sh.gb.ID)
	require.NoError(t, err)
	assert.False(t, v.DiscordEnabled || v.GroupBuy.DiscordSet || v.GroupBuy.DiscordFailed, "switched off")
}

func TestRule_NT25_EventWebhook(t *testing.T) {
	e := newEvEnv(t)
	e.events = service.NewEventService(postgres.NewEventRepository(e.db), e.clk.Now, service.WithEventDiscord())
	id := e.createEvent(t, nil).Event.ID
	other := e.createEvent(t, nil).Event.ID

	v, err := e.events.SetDiscordWebhook(e.orgCtx, id, hookURL)
	require.NoError(t, err)
	assert.True(t, v.DiscordEnabled && v.Event.DiscordSet)
	assert.NotContains(t, jsonText(t, v), hookToken)

	for _, c := range []struct {
		name string
		ctx  context.Context
		id   string
		want error
	}{
		{"token", tokenContext(e.org), id, service.ErrPermissionDenied},
		{"not signed in", context.Background(), id, service.ErrUnauthorized},
		{"a stranger, hidden draft", e.strangerCtx, id, service.ErrNotFound},
		{"a missing event", e.orgCtx, testid.ID("no-such-event"), service.ErrNotFound},
		{"no id", e.orgCtx, "", service.ErrNotFound},
	} {
		_, err = e.events.SetDiscordWebhook(c.ctx, c.id, "")
		assert.ErrorIs(t, err, c.want, c.name)
	}
	_, err = e.events.SetDiscordWebhook(e.orgCtx, id, "https://example.org/"+hookToken)
	require.ErrorIs(t, err, service.ErrInvalidArgument)
	assert.NotContains(t, err.Error(), hookToken)

	var urls []string
	require.NoError(t, e.db.Raw(`SELECT coalesce(discord_webhook_url, '') FROM events WHERE id IN (?, ?) ORDER BY (id = ?) DESC`,
		id, other, id).Scan(&urls).Error)
	assert.Equal(t, []string{hookURL, ""}, urls)

	// A guest reads an open event without either flag.
	e.putEvent(t, id, lifecycle.Open, nil)
	got, err := e.events.GetEvent(context.Background(), id)
	require.NoError(t, err)
	assert.False(t, got.DiscordEnabled || got.Event.DiscordSet || got.Event.DiscordFailed)
	got, err = e.events.GetEvent(e.orgCtx, id)
	require.NoError(t, err)
	assert.True(t, got.DiscordEnabled && got.Event.DiscordSet)

	require.NoError(t, e.db.Exec(`UPDATE events SET status = 'archived', archived_at = now() WHERE id = ?`, id).Error)
	_, err = e.events.SetDiscordWebhook(e.orgCtx, id, "")
	assert.ErrorIs(t, err, service.ErrFailedPrecondition)
}

// AZ-01: an event's channel is set and cleared by those who run it, also when
// others can see the event.
func TestRule_AZ01_EventWebhook(t *testing.T) {
	e := newEvEnv(t)
	e.events = service.NewEventService(postgres.NewEventRepository(e.db), e.clk.Now, service.WithEventDiscord())
	id := e.readyEvent(t)
	_, err := e.events.SetDiscordWebhook(e.orgCtx, id, hookURL)
	require.NoError(t, err)
	e.putEvent(t, id, lifecycle.Open, nil)
	other := fixtures.User(t, e.db, "another-organizer", user.RoleOrganizer)
	theirs, err := e.events.CreateEvent(fixtures.AuthContext(other), evInput())
	require.NoError(t, err)

	for _, c := range []struct {
		name string
		ctx  context.Context
		id   string
		want error
	}{
		{"a member who sees it", e.strangerCtx, id, service.ErrPermissionDenied},
		{"another event's organizer", fixtures.AuthContext(other), id, service.ErrPermissionDenied},
		{"another event's ID", e.orgCtx, theirs.Event.ID, service.ErrNotFound},
		{"not signed in", context.Background(), id, service.ErrUnauthorized},
		{"a missing event", e.orgCtx, testid.ID("no-such-event"), service.ErrNotFound},
	} {
		for _, url := range []string{"", strings.Replace(hookURL, "123", "999", 1)} {
			_, err := e.events.SetDiscordWebhook(c.ctx, c.id, url)
			assert.ErrorIs(t, err, c.want, c.name)
		}
	}
	var urls []string
	require.NoError(t, e.db.Raw(`SELECT coalesce(discord_webhook_url, '') FROM events WHERE id IN (?, ?) ORDER BY (id = ?) DESC`,
		id, theirs.Event.ID, id).Scan(&urls).Error)
	assert.Equal(t, []string{hookURL, ""}, urls)
}

// Saving an event's settings neither carries nor clears its channel.
func TestRule_NT25_EventSettingsLeaveTheWebhook(t *testing.T) {
	e := newEvEnv(t)
	e.events = service.NewEventService(postgres.NewEventRepository(e.db), e.clk.Now, service.WithEventDiscord())
	id := e.createEvent(t, nil).Event.ID
	_, err := e.events.SetDiscordWebhook(e.orgCtx, id, hookURL)
	require.NoError(t, err)
	require.NoError(t, e.db.Exec(`UPDATE events SET discord_webhook_failed_at = now() WHERE id = ?`, id).Error)
	v, err := e.events.UpdateEvent(e.orgCtx, id, evInput())
	require.NoError(t, err)
	assert.True(t, v.Event.DiscordSet && v.Event.DiscordFailed)
	var url string
	var failed bool
	require.NoError(t, e.db.Raw(`SELECT discord_webhook_url, discord_webhook_failed_at IS NOT NULL FROM events WHERE id = ?`, id).
		Row().Scan(&url, &failed))
	assert.Equal(t, hookURL, url)
	assert.True(t, failed)
}

// No list carries the channel fields, also not to those who run one: only the
// single read and the answers of writes do, as with the other private
// settings (GB-19).
func TestRule_NT25_ListsCarryNoChannelFields(t *testing.T) {
	sh := newShop(t).channels()
	_, err := sh.svc.SetDiscordWebhook(sh.orgCtx, sh.gb.ID, hookURL)
	require.NoError(t, err)
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET discord_webhook_failed_at = now() WHERE id = ?`, sh.gb.ID).Error)
	admin := fixtures.AuthContext(fixtures.User(t, sh.db, "list-admin", user.RoleSysAdmin))

	var seen []*service.GroupBuyView
	public, _, err := sh.svc.ListGroupBuys(sh.orgCtx, 50, 0)
	require.NoError(t, err)
	managed, _, err := sh.svc.ListManagerGroupBuys(sh.orgCtx, false, 50, 0)
	require.NoError(t, err)
	all, _, err := sh.svc.ListAllGroupBuys(admin, "", 50, 0)
	require.NoError(t, err)
	require.NotEmpty(t, public)
	require.NotEmpty(t, managed)
	require.NotEmpty(t, all)
	seen = append(append(seen, public...), all...)
	for _, m := range managed {
		seen = append(seen, &m.GroupBuyView)
	}
	for _, v := range seen {
		assert.False(t, v.DiscordEnabled || v.GroupBuy.DiscordSet || v.GroupBuy.DiscordFailed)
	}

	e := newEvEnv(t)
	e.events = service.NewEventService(postgres.NewEventRepository(e.db), e.clk.Now, service.WithEventDiscord())
	id := e.readyEvent(t)
	_, err = e.events.SetDiscordWebhook(e.orgCtx, id, hookURL)
	require.NoError(t, err)
	e.putEvent(t, id, lifecycle.Open, nil)
	require.NoError(t, e.db.Exec(`UPDATE events SET discord_webhook_failed_at = now() WHERE id = ?`, id).Error)

	var events []*service.EventView
	publicEvents, _, err := e.events.ListEvents(e.orgCtx, 50, 0)
	require.NoError(t, err)
	managedEvents, _, err := e.events.ListManagerEvents(e.orgCtx, false, 50, 0)
	require.NoError(t, err)
	allEvents, _, err := e.events.ListAllEvents(e.adminCtx, "", 50, 0)
	require.NoError(t, err)
	require.NotEmpty(t, publicEvents)
	require.NotEmpty(t, managedEvents)
	require.NotEmpty(t, allEvents)
	events = append(append(events, publicEvents...), allEvents...)
	for _, m := range managedEvents {
		events = append(events, &m.EventView)
	}
	for _, v := range events {
		assert.False(t, v.DiscordEnabled || v.Event.DiscordSet || v.Event.DiscordFailed)
	}
}
