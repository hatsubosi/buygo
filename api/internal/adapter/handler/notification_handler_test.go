package handler

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// The account says where mail stands, and the unsubscribe link needs no login.
func TestRule_NT12_HandlerAddressAndSwitches(t *testing.T) {
	db := pgtest.New(t)
	clk := clock.New(userHandlerT0)
	users := postgres.NewUserRepository(db)
	tokens := postgres.NewAccessTokenRepository(db)
	sessions := service.NewSessionService(users, postgres.NewSessionRepository(db), tokens, clk.Now)
	userSvc := service.NewUserService(users, postgres.NewIdentityRepository(db), tokens,
		postgres.NewManagementRepository(db), postgres.NewUserAdminRepository(db), sessions, clk.Now)
	repo := postgres.NewNotificationRepository(db)
	h := NewUserHandler(userSvc, WithAddresses(service.NewAddressService(repo, clk.Now, true)))
	ctx := fixtures.AuthContext(fixtures.User(t, db, "member", user.RoleUser))
	guest := context.Background()

	asked, err := h.RequestEmailConfirmation(ctx, connect.NewRequest(&v1.RequestEmailConfirmationRequest{Email: "new@example.com"}))
	require.NoError(t, err)
	me := asked.Msg.Me
	assert.Equal(t, []any{"new@example.com", false, true, true, false},
		[]any{me.PendingEmail, me.EmailConfirmed, me.MailEnabled, me.NotifyActivity, me.NotifyDeadline})

	var token string
	require.NoError(t, db.Raw(`SELECT token FROM email_changes`).Scan(&token).Error)
	_, err = h.ConfirmEmail(guest, connect.NewRequest(&v1.ConfirmEmailRequest{Token: token}))
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	confirmed, err := h.ConfirmEmail(ctx, connect.NewRequest(&v1.ConfirmEmailRequest{Token: token}))
	require.NoError(t, err)
	assert.Equal(t, []any{"new@example.com", true, ""},
		[]any{confirmed.Msg.Me.Email, confirmed.Msg.Me.EmailConfirmed, confirmed.Msg.Me.PendingEmail})

	set, err := h.UpdateNotificationSettings(ctx, connect.NewRequest(&v1.UpdateNotificationSettingsRequest{NotifyDeadline: proto.Bool(true)}))
	require.NoError(t, err)
	assert.Equal(t, []bool{true, true}, []bool{set.Msg.Me.NotifyActivity, set.Msg.Me.NotifyDeadline}, "the one not given stays")

	require.NoError(t, db.Exec(`UPDATE users SET unsubscribe_token = 'link'`).Error)
	off := func(class v1.NotificationClass) error {
		_, err := h.TurnOffNotifications(guest, connect.NewRequest(&v1.TurnOffNotificationsRequest{Token: "link", NotificationClass: class}))
		return err
	}
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(off(v1.NotificationClass_NOTIFICATION_CLASS_UNSPECIFIED)))
	require.NoError(t, off(v1.NotificationClass_NOTIFICATION_CLASS_DEADLINE))
	now, err := h.GetMe(ctx, connect.NewRequest(&v1.GetMeRequest{}))
	require.NoError(t, err)
	assert.False(t, now.Msg.Me.NotifyDeadline)

	// Served only where the service is wired.
	bare := NewUserHandler(userSvc)
	_, err = bare.TurnOffNotifications(guest, connect.NewRequest(&v1.TurnOffNotificationsRequest{Token: "link"}))
	assert.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))
}
