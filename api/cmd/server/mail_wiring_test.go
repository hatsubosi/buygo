package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/cmd/internal/settings"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/adapter/smtpmail"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// NT-08: the writes of both group buys and events record mail notifications
// only while the site sends mail.
func TestRule_NT08_MailWiring(t *testing.T) {
	on := &smtpmail.Config{Host: "mail.example.com", Port: "587", Username: "u", Password: "p", From: "a@example.com"}
	for name, c := range map[string]struct {
		mail *smtpmail.Config
		rows int
	}{"off": {nil, 0}, "on": {on, 2}} {
		t.Run(name, func(t *testing.T) {
			db := pgtest.New(t)
			cfg := &settings.Settings{SiteOrigin: "https://buygo.example", Mail: c.mail}
			loop, gbMail, eventMail, err := mailWiring(cfg, postgres.NewNotificationRepository(db))
			require.NoError(t, err)
			assert.Equal(t, c.mail != nil, loop != nil)

			org := fixtures.User(t, db, "organizer", user.RoleOrganizer)
			buyer := fixtures.User(t, db, "buyer", user.RoleUser)
			gb, event, registration := fixtures.ID("gb"), fixtures.ID("event"), fixtures.ID("registration")
			exec := func(sql string, args ...any) {
				t.Helper()
				require.NoError(t, db.Exec(sql, args...).Error)
			}
			exec(`INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate) VALUES (?, ?, 't', 'TWD', 1)`, gb, org.ID)
			exec(`INSERT INTO events (id, creator_id, title, start_time, end_time) VALUES (?, ?, 't', now(), now())`, event, org.ID)
			exec(`INSERT INTO registrations (id, event_id, user_id, contact_platform, contact_handle, checkin_code)
				VALUES (?, ?, ?, 'line', 'h', 'abcdefghijklmnopqrstuvwxyz')`, registration, event, buyer.ID)
			order := fixtures.Order(t, db, "order", gb, buyer.ID)
			paid := fixtures.PaymentRow{OrderID: order, Method: "cash", Amount: 25, PaidAt: time.Now(), RecordedBy: buyer.ID, Status: "pending"}
			pay := fixtures.Payment(t, db, "order-payment", paid)
			paid.OrderID, paid.RegistrationID = "", registration
			regPay := fixtures.Payment(t, db, "registration-payment", paid)

			ctx := fixtures.AuthContext(org)
			_, err = service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), time.Now, gbMail...).ConfirmPayment(ctx, pay, 25)
			require.NoError(t, err)
			_, err = service.NewEventService(postgres.NewEventRepository(db), time.Now, eventMail...).ConfirmRegistrationPayment(ctx, regPay, 25)
			require.NoError(t, err)
			var rows int
			require.NoError(t, db.Raw(`SELECT count(*) FROM notifications`).Scan(&rows).Error)
			assert.Equal(t, c.rows, rows)
		})
	}
}
