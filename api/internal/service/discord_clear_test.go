package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// webhookColumns is what the two columns of a row hold.
func webhookColumns(t *testing.T, db *gorm.DB, table, id string) []bool {
	t.Helper()
	var set, failed bool
	require.NoError(t, db.Raw(`SELECT discord_webhook_url IS NOT NULL, discord_webhook_failed_at IS NOT NULL
		FROM `+table+` WHERE id = ?`, id).Row().Scan(&set, &failed))
	return []bool{set, failed}
}

func hook(t *testing.T, db *gorm.DB, table, id string) {
	t.Helper()
	require.NoError(t, db.Exec(`UPDATE `+table+` SET discord_webhook_url = ?, discord_webhook_failed_at = now()
		WHERE id = ?`, hookURL, id).Error)
}

// Deleting oneself takes the webhooks of what one created, and leaves those
// of what one only helps run.
func TestRule_NT30_DeleteMeClearsWebhooks(t *testing.T) {
	e := newRegEnv(t, nil)
	sh := newShopIn(t, e.db, "hooks")
	manager := fixtures.User(t, e.db, "hook-manager", user.RoleUser)
	fixtures.GroupBuyManager(t, e.db, sh.gb.ID, manager.ID)
	require.NoError(t, e.db.Exec(`INSERT INTO event_managers (event_id, user_id) VALUES (?, ?)`, e.evID, manager.ID).Error)
	hook(t, e.db, "group_buys", sh.gb.ID)
	hook(t, e.db, "events", e.evID)
	accounts := service.NewAccountService(postgres.NewAccountRepository(e.db), e.clk.Now)

	require.NoError(t, accounts.DeleteMe(fixtures.AuthContext(manager), manager.DisplayName))
	assert.Equal(t, []bool{true, true}, webhookColumns(t, e.db, "group_buys", sh.gb.ID))
	assert.Equal(t, []bool{true, true}, webhookColumns(t, e.db, "events", e.evID))

	// Only who has nothing running may go.
	for _, table := range []string{"events", "group_buys"} {
		require.NoError(t, e.db.Exec(`UPDATE `+table+` SET status = 'archived', archived_at = now()`).Error)
	}
	var organizer user.User
	require.NoError(t, e.db.Raw(`SELECT id, role, display_name FROM users WHERE id = (SELECT creator_id FROM events WHERE id = ?)`, e.evID).Scan(&organizer).Error)
	require.NoError(t, accounts.DeleteMe(fixtures.AuthContext(&organizer), organizer.DisplayName))
	assert.Equal(t, []bool{false, false}, webhookColumns(t, e.db, "events", e.evID))
	assert.Equal(t, []bool{true, true}, webhookColumns(t, e.db, "group_buys", sh.gb.ID), "another creator's")
	require.NoError(t, accounts.DeleteMe(sh.orgCtx, sh.org.DisplayName))
	assert.Equal(t, []bool{false, false}, webhookColumns(t, e.db, "group_buys", sh.gb.ID))
}

// 90 days after archiving the webhook goes, also from a group buy or event
// with nothing else to clear.
func TestRule_NT30_ArchivedWebhooksAreCleared(t *testing.T) {
	for name, column := range map[string]string{
		"address": `discord_webhook_url = 'https://discord.com/api/webhooks/1/abc'`,
		"mark":    `discord_webhook_failed_at = now()`,
	} {
		t.Run(name, func(t *testing.T) {
			e := newRegEnv(t, nil)
			sh := newShopIn(t, e.db, "hooks")
			exec := func(sql string, args ...any) { require.NoError(t, e.db.Exec(sql, args...).Error) }
			at := sh.clk.Now()
			for table, id := range map[string]string{"group_buys": sh.gb.ID, "events": e.evID} {
				exec(`UPDATE `+table+` SET `+column+`, status = 'archived', archived_at = ? WHERE id = ?`, at, id)
			}
			clear := func(d time.Duration) int64 {
				n, err := sh.svc.ClearArchivedPersonalData(context.Background(), at.Add(d))
				require.NoError(t, err)
				return n
			}
			assert.Zero(t, clear(keepFor-time.Second))
			assert.EqualValues(t, 2, clear(keepFor))
			assert.Equal(t, []bool{false, false}, webhookColumns(t, e.db, "group_buys", sh.gb.ID))
			assert.Equal(t, []bool{false, false}, webhookColumns(t, e.db, "events", e.evID))
			assert.Zero(t, clear(keepFor))
		})
	}
}
