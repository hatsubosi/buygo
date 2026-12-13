package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// TestRule_EV06_EventTimeZone: an event has an IANA time zone. Created with
// none it gets the configured default; an update must name a real zone; the
// zone only changes how the times are shown, never the instants.
func TestRule_EV06_EventTimeZone(t *testing.T) {
	e := newEvEnv(t)
	withZone := func(zone string) func(*service.EventInput) {
		return func(in *service.EventInput) { in.Settings.TimeZone = zone }
	}

	t.Run("create with none gets the configured default", func(t *testing.T) {
		v, err := e.events.CreateEvent(e.orgCtx, withEvent(withZone("")))
		require.NoError(t, err)
		assert.Equal(t, "Asia/Taipei", v.Event.TimeZone, "no option: Asia/Taipei")

		ny := service.NewEventService(postgres.NewEventRepository(e.db), e.clk.Now,
			service.WithDefaultTimeZone("America/New_York"))
		v, err = ny.CreateEvent(e.orgCtx, withEvent(withZone("")))
		require.NoError(t, err)
		assert.Equal(t, "America/New_York", v.Event.TimeZone, "configured, not hard-coded")
		assert.Equal(t, "America/New_York", e.eventRow(t, v.Event.ID).TimeZone, "stored")

		v, err = ny.CreateEvent(e.orgCtx, withEvent(withZone("Asia/Tokyo")))
		require.NoError(t, err)
		assert.Equal(t, "Asia/Tokyo", v.Event.TimeZone, "a given zone wins over the default")
	})

	t.Run("create and update store and read back real zones", func(t *testing.T) {
		for _, zone := range []string{"Asia/Tokyo", "America/New_York", "UTC"} {
			v := e.createEvent(t, withZone(zone))
			assert.Equal(t, zone, e.eventRow(t, v.Event.ID).TimeZone, "create "+zone)
		}
		id := e.createEvent(t, nil).Event.ID
		for _, zone := range []string{"America/New_York", "UTC", "Asia/Tokyo", "Asia/Taipei"} {
			in := inputOf(e.eventRow(t, id))
			in.Settings.TimeZone = zone
			_, err := e.events.UpdateEvent(e.orgCtx, id, in)
			require.NoError(t, err, zone)
			assert.Equal(t, zone, e.eventRow(t, id).TimeZone, "update "+zone)
		}
	})

	t.Run("create rejects a bad name", func(t *testing.T) {
		for _, zone := range []string{"Local", "Mars/Base", " Asia/Tokyo"} {
			_, err := e.events.CreateEvent(e.orgCtx, withEvent(withZone(zone)))
			assert.ErrorIs(t, err, service.ErrInvalidArgument, "%q", zone)
		}
	})

	t.Run("update rejects empty, Local, unknown and padded names", func(t *testing.T) {
		id := e.createEvent(t, withZone("Asia/Tokyo")).Event.ID
		for _, zone := range []string{"", "Local", "Mars/Base", " Asia/Tokyo"} {
			in := inputOf(e.eventRow(t, id))
			in.Settings.TimeZone = zone
			_, err := e.events.UpdateEvent(e.orgCtx, id, in)
			assert.ErrorIs(t, err, service.ErrInvalidArgument, "%q", zone)
			assert.Equal(t, "Asia/Tokyo", e.eventRow(t, id).TimeZone, "%q saved nothing", zone)
		}
	})

	t.Run("changing only the zone leaves the instants alone", func(t *testing.T) {
		id := e.createEvent(t, withZone("Asia/Taipei")).Event.ID
		before := e.eventRow(t, id)
		in := inputOf(before)
		in.Settings.TimeZone = "America/New_York"
		_, err := e.events.UpdateEvent(e.orgCtx, id, in)
		require.NoError(t, err)
		after := e.eventRow(t, id)
		assert.Equal(t, "America/New_York", after.TimeZone)
		assert.True(t, before.StartTime.Equal(after.StartTime), "start")
		assert.True(t, before.EndTime.Equal(after.EndTime), "end")
	})
}
