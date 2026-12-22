package main

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/s3test"
)

func TestMain(m *testing.M) { os.Exit(s3test.Wrap(func() int { return pgtest.Run(m) })) }

var empty io.Reader = strings.NewReader("")

func TestRule_AU10_PromoteCommandMakesSysadmin(t *testing.T) {
	db := pgtest.New(t)
	ctx := context.Background()
	repo := postgres.NewUserRepository(db)
	u := fixtures.User(t, db, "first-admin", user.RoleUser)
	bystander := fixtures.User(t, db, "bystander", user.RoleOrganizer)

	var out bytes.Buffer
	require.NoError(t, run(ctx, db, []string{"promote", u.ID}, empty, &out))
	got, err := repo.GetByID(ctx, u.ID)
	require.NoError(t, err)
	assert.Equal(t, user.RoleSysAdmin, got.Role)
	assert.Contains(t, out.String(), u.ID, "it prints who was changed")
	assert.Contains(t, out.String(), u.DisplayName)
	assert.Contains(t, out.String(), "sysadmin")

	other, err := repo.GetByID(ctx, bystander.ID)
	require.NoError(t, err)
	assert.Equal(t, user.RoleOrganizer, other.Role, "nobody else changes")

	t.Run("promoting a sysadmin again is harmless", func(t *testing.T) {
		out.Reset()
		require.NoError(t, run(ctx, db, []string{"promote", u.ID}, empty, &out))
		assert.Contains(t, out.String(), u.ID)
	})

	t.Run("bad input fails and changes nothing", func(t *testing.T) {
		for name, args := range map[string][]string{
			"no command": {},
			"unknown":    {"demote", u.ID},
			"no id":      {"promote"},
			"extra args": {"promote", u.ID, u.ID},
			"not a uuid": {"promote", "not-a-uuid"},
			"unknown id": {"promote", fixtures.ID("nobody")},
			"blank id":   {"promote", "  "},
		} {
			out.Reset()
			assert.Error(t, run(ctx, db, args, empty, &out), name)
			assert.Empty(t, out.String(), name)
		}
		var admins int64
		require.NoError(t, db.Raw(`SELECT count(*) FROM users WHERE role = 'sysadmin'`).Scan(&admins).Error)
		assert.Equal(t, int64(1), admins)
	})

	t.Run("the display name is printed quoted", func(t *testing.T) {
		evil := fixtures.User(t, db, "evil", user.RoleUser)
		require.NoError(t, db.Exec(`UPDATE users SET display_name = E'x\u001b[2Jy' WHERE id = ?`, evil.ID).Error)
		out.Reset()
		require.NoError(t, run(ctx, db, []string{"promote", evil.ID}, empty, &out))
		assert.NotContains(t, out.String(), "\x1b", "control characters never reach the terminal")
	})
}

// deletable seeds a user whose account holds personal data in every place
// AU-15 clears, with an order in a group buy that is archived (so nothing
// blocks the deletion).
func deletable(t *testing.T, db *gorm.DB, name string) *user.User {
	t.Helper()
	u := fixtures.User(t, db, name, user.RoleOrganizer)
	require.NoError(t, db.Exec(`UPDATE users SET avatar_url = 'https://img.example/a.png',
		default_contact_platform = 'line', default_contact_handle = '@x' WHERE id = ?`, u.ID).Error)
	gb := fixtures.ID("gb-of-" + name)
	require.NoError(t, db.Exec(`INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate, organizer_contacts, transfer_instructions)
		VALUES (?, ?, 't', 'JPY', 1, '[{"platform":"line","handle":"@org"}]', 'bank 123')`, gb, u.ID).Error)
	require.NoError(t, db.Exec(`UPDATE group_buys SET `+fixtures.StatusTo+` WHERE id = ?`, lifecycle.Archived.Text(), gb).Error)
	order := fixtures.Order(t, db, "order-of-"+name, gb, u.ID)
	require.NoError(t, db.Exec(`UPDATE orders SET note = 'n', recipient_name = 'r', recipient_phone = '0912', address = 'a' WHERE id = ?`, order).Error)
	fixtures.GroupBuyManager(t, db, gb, u.ID)
	other := fixtures.User(t, db, "friend-of-"+name, user.RoleUser)
	fixtures.FavoriteManager(t, db, u.ID, other.ID)
	fixtures.FavoriteManager(t, db, other.ID, u.ID)
	return u
}

// snapshot is what a user's rows look like, without what differs between two
// users by construction (IDs, who owns what, the time of the deletion).
func snapshot(t *testing.T, db *gorm.DB, u *user.User) string {
	t.Helper()
	var out string
	require.NoError(t, db.Raw(`SELECT
		(SELECT to_jsonb(r) - 'id' - 'created_at' - 'deleted_at' FROM users r WHERE id = @id)::text
		|| (SELECT COALESCE(jsonb_agg(to_jsonb(r) - 'id' - 'group_buy_id' - 'user_id' - 'pickup_code' - 'created_at' - 'updated_at'), '[]') FROM orders r WHERE user_id = @id)::text
		|| (SELECT COALESCE(jsonb_agg(to_jsonb(r) - 'id' - 'creator_id' - 'created_at' - 'updated_at' - 'title' - 'archived_at'), '[]') FROM group_buys r WHERE creator_id = @id)::text
		|| (SELECT count(*) FROM group_buy_managers WHERE user_id = @id)::text
		|| (SELECT count(*) FROM favorite_managers WHERE owner_id = @id OR user_id = @id)::text`,
		map[string]any{"id": u.ID}).Scan(&out).Error)
	return out
}

func deletedAt(t *testing.T, db *gorm.DB, id string) *time.Time {
	t.Helper()
	var at sql.NullTime
	require.NoError(t, db.Raw(`SELECT deleted_at FROM users WHERE id = ?`, id).Row().Scan(&at))
	if !at.Valid {
		return nil
	}
	return &at.Time
}

func TestRule_AU20_OperatorRedoesDeletion(t *testing.T) {
	db := pgtest.New(t)
	ctx := context.Background()
	self := service.NewAccountService(postgres.NewAccountRepository(db), time.Now)
	var out bytes.Buffer
	del := func(stdin string, ids ...string) error {
		out.Reset()
		return run(ctx, db, append([]string{"delete-user"}, ids...), strings.NewReader(stdin), &out)
	}

	t.Run("it leaves the same rows as the user deleting themselves", func(t *testing.T) {
		mine := deletable(t, db, "self-deleter")
		theirs := deletable(t, db, "operator-deleted")
		require.NoError(t, self.DeleteMe(fixtures.AuthContext(mine), mine.DisplayName))
		require.NoError(t, del("", theirs.ID))
		assert.Equal(t, theirs.ID+": deleted\n", out.String())
		assert.NotNil(t, deletedAt(t, db, theirs.ID))
		assert.Equal(t, snapshot(t, db, mine), snapshot(t, db, theirs))
		assert.Contains(t, snapshot(t, db, theirs), user.DeletedDisplayName)
	})

	t.Run("a second run is reported and is not an error", func(t *testing.T) {
		u := deletable(t, db, "twice")
		require.NoError(t, del("", u.ID))
		first := deletedAt(t, db, u.ID)
		require.NoError(t, del("", u.ID))
		assert.Equal(t, u.ID+": already deleted\n", out.String())
		assert.Equal(t, first, deletedAt(t, db, u.ID), "the deletion time does not move")
		gone := deletable(t, db, "self-then-operator")
		require.NoError(t, self.DeleteMe(fixtures.AuthContext(gone), gone.DisplayName))
		require.NoError(t, del("", gone.ID))
		assert.Equal(t, gone.ID+": already deleted\n", out.String())
	})

	t.Run("what is not finished refuses, names the blocker and changes nothing", func(t *testing.T) {
		u := deletable(t, db, "busy")
		organizer := fixtures.User(t, db, "organizer-of-busy", user.RoleOrganizer)
		gb := fixtures.ID("open-gb")
		require.NoError(t, db.Exec(`INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate) VALUES (?, ?, 't', 'JPY', 1)`, gb, organizer.ID).Error)
		require.NoError(t, db.Exec(`UPDATE group_buys SET `+fixtures.StatusTo+` WHERE id = ?`, lifecycle.Open.Text(), gb).Error)
		product, spec := fixtures.ID("p"), fixtures.ID("s")
		require.NoError(t, db.Exec(`INSERT INTO products (id, group_buy_id, name, price_original, price_final) VALUES (?, ?, 'p', 100, 100)`, product, gb).Error)
		require.NoError(t, db.Exec(`INSERT INTO product_specs (id, product_id, name, is_default, price_final) VALUES (?, ?, '', true, 100)`, spec, product).Error)
		fixtures.Order(t, db, "unfinished-order", gb, u.ID, fixtures.OrderLine{ProductID: product, SpecID: spec, Quantity: 1})

		before := snapshot(t, db, u)
		err := del("", u.ID)
		require.Error(t, err, "a refusal makes the exit status non-zero")
		line := strings.TrimSuffix(out.String(), "\n")
		assert.True(t, strings.HasPrefix(line, u.ID+": refused: "), line)
		assert.Contains(t, line, "訂單還有商品沒取貨")
		assert.Contains(t, line, gb, "it says where")
		assert.NotContains(t, line, u.DisplayName)
		assert.Nil(t, deletedAt(t, db, u.ID))
		assert.Equal(t, before, snapshot(t, db, u), "nothing changed")

		require.NoError(t, db.Exec(`UPDATE group_buys SET `+fixtures.StatusTo+` WHERE id = ?`, lifecycle.Archived.Text(), gb).Error)
		require.NoError(t, del("", u.ID), "the same ID goes through once the blocker is gone")
		assert.Equal(t, u.ID+": deleted\n", out.String())
	})

	t.Run("an event that has not ended and a group buy not archived refuse", func(t *testing.T) {
		u := deletable(t, db, "registered")
		host := fixtures.User(t, db, "event-host", user.RoleOrganizer)
		ev := fixtures.Event(t, db, "future-event", host.ID, fixtures.EventRow{
			StartTime: time.Now().Add(24 * time.Hour), EndTime: time.Now().Add(26 * time.Hour)})
		fixtures.Registration(t, db, "future-registration", ev, u.ID)
		require.Error(t, del("", u.ID))
		assert.Contains(t, out.String(), "報名的活動還沒結束")
		assert.Contains(t, out.String(), ev)
		assert.Nil(t, deletedAt(t, db, u.ID))

		require.Error(t, del("", host.ID))
		assert.Contains(t, out.String(), "開的活動還沒封存")
		assert.Contains(t, out.String(), ev)
		assert.Nil(t, deletedAt(t, db, host.ID))
	})

	t.Run("a sysadmin is refused", func(t *testing.T) {
		admin := fixtures.User(t, db, "sysadmin", user.RoleSysAdmin)
		require.Error(t, del("", admin.ID))
		assert.Contains(t, out.String(), admin.ID+": refused: ")
		assert.Contains(t, out.String(), "系統管理員")
		assert.Nil(t, deletedAt(t, db, admin.ID))
		var role string
		require.NoError(t, db.Raw(`SELECT role FROM users WHERE id = ?`, admin.ID).Scan(&role).Error)
		assert.Equal(t, "sysadmin", role)
	})

	t.Run("a suspended user is refused", func(t *testing.T) {
		u := deletable(t, db, "suspended")
		require.NoError(t, postgres.NewUserRepository(db).Suspend(ctx, u.ID, time.Now()))
		require.Error(t, del("", u.ID))
		assert.Contains(t, out.String(), u.ID+": refused: ")
		assert.Nil(t, deletedAt(t, db, u.ID))
	})

	t.Run("an unknown ID and a malformed one are reported", func(t *testing.T) {
		unknown := fixtures.ID("nobody-at-all")
		require.Error(t, del("", unknown))
		assert.Equal(t, unknown+": not found\n", out.String())
		require.Error(t, del("", "not-a-uuid"))
		assert.Equal(t, "\"not-a-uuid\": not a valid ID\n", out.String())
		require.Error(t, del("", "x\x1b[2Jy"))
		assert.NotContains(t, out.String(), "\x1b", "control characters never reach the terminal")
	})

	t.Run("one failing ID does not stop the others", func(t *testing.T) {
		a, b := deletable(t, db, "many-a"), deletable(t, db, "many-b")
		admin := fixtures.User(t, db, "many-admin", user.RoleSysAdmin)
		err := del("", a.ID, admin.ID, "junk", fixtures.ID("many-unknown"), b.ID, strings.ToUpper(a.ID))
		require.Error(t, err)
		lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
		require.Len(t, lines, 6, out.String())
		assert.Equal(t, a.ID+": deleted", lines[0])
		assert.Contains(t, lines[1], admin.ID+": refused: ")
		assert.Contains(t, lines[2], "not a valid ID")
		assert.Equal(t, fixtures.ID("many-unknown")+": not found", lines[3])
		assert.Equal(t, b.ID+": deleted", lines[4])
		assert.Equal(t, a.ID+": already deleted", lines[5], "an ID given twice, in capitals, is the same ID")
		assert.NotNil(t, deletedAt(t, db, a.ID))
		assert.NotNil(t, deletedAt(t, db, b.ID))
		assert.Nil(t, deletedAt(t, db, admin.ID))
	})

	t.Run("IDs come from standard input when none is given, or with a dash", func(t *testing.T) {
		a, b, c := deletable(t, db, "in-a"), deletable(t, db, "in-b"), deletable(t, db, "in-c")
		require.NoError(t, del("\n"+a.ID+"\n   \n"+b.ID+"  \r\n"))
		assert.Equal(t, a.ID+": deleted\n"+b.ID+": deleted\n", out.String())
		require.NoError(t, del(c.ID+"\n", "-"))
		assert.Equal(t, c.ID+": deleted\n", out.String())
		for _, id := range []string{a.ID, b.ID, c.ID} {
			assert.NotNil(t, deletedAt(t, db, id))
		}
		require.NoError(t, del("\n\n"+a.ID+"\n"))
		assert.Equal(t, a.ID+": already deleted\n", out.String())
	})

	t.Run("no IDs at all, or a dash beside IDs, is a usage error", func(t *testing.T) {
		assert.Error(t, del(""))
		assert.Error(t, del("\n  \n"))
		assert.Error(t, del("", "-", fixtures.ID("x")))
		assert.Empty(t, out.String())
	})
}

func TestRule_AU20_UsageListsBothCommands(t *testing.T) {
	err := checkArgs(nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "promote")
	assert.Contains(t, err.Error(), "delete-user")
	err = checkArgs([]string{"demote"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "delete-user")
}
