package migrations_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
	"github.com/hatsubosi/buygo/api/migrations"
)

// TestMigrations_WalkInRegistrations checks 00018 (RG-21): the rows that
// existed stay as they were, a walk-in is a row with a typed name and no
// user or contact, each CHECK refuses the halves, one event takes many
// walk-ins of one name, and the down step is refused while one exists.
func TestMigrations_WalkInRegistrations(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = p.Up(ctx) }) // leave the schema as the other tests expect it

	_, err = p.DownTo(ctx, 17)
	require.NoError(t, err)
	usr, ev := testid.ID("wi-user"), testid.ID("wi-ev")
	mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'u')`, usr)
	mustExec(t, db, `INSERT INTO events (id, creator_id, title, start_time, end_time) VALUES (?, ?, 'e', now(), now())`, ev, usr)
	mustExec(t, db, `INSERT INTO registrations (id, event_id, user_id, contact_platform, contact_handle, note, checkin_code)
		VALUES (?, ?, ?, 'line', '@u', 'n', repeat('a', 22))`, testid.ID("wi-member"), ev, usr)
	row := func() string {
		var s string
		require.NoError(t, db.Raw(`SELECT (to_jsonb(r) - 'walk_in_name')::text FROM registrations r WHERE id = ?`, testid.ID("wi-member")).Scan(&s).Error)
		return s
	}
	before := row()
	_, err = p.Up(ctx)
	require.NoError(t, err)
	assert.Equal(t, before, row(), "the up step leaves existing rows as they are")

	insert := `INSERT INTO registrations (id, event_id, user_id, walk_in_name, contact_platform, contact_handle, checkin_code)
		VALUES (?, ?, ?, ?, ?, ?, ?)`
	code := func(c string) string { return c + "000000000000000000000" }
	walkIn := func(name string, id, walkInName any, c string) error {
		return db.Exec(insert, testid.ID(name), ev, id, walkInName, nil, nil, code(c)).Error
	}
	require.NoError(t, walkIn("wi-1", nil, "小安", "b"))
	require.NoError(t, walkIn("wi-2", nil, "小安", "c"), "two walk-ins of one name")
	require.NoError(t, walkIn("wi-3", nil, "", "d"), "a cleared name is still a walk-in")
	require.NoError(t, walkIn("wi-4", nil, "字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字字", "e"), "50 characters")

	other := testid.ID("wi-other")
	mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'o')`, other)
	for name, args := range map[string][]any{
		"51 characters":            {nil, "123456789012345678901234567890123456789012345678901", nil, nil},
		"neither user nor name":    {nil, nil, nil, nil},
		"both user and name":       {other, "x", "line", "@o"},
		"walk-in with a platform":  {nil, "x", "line", nil},
		"walk-in with a handle":    {nil, "x", nil, "@x"},
		"member without platform":  {other, nil, nil, "@o"},
		"member without handle":    {other, nil, "line", nil},
		"member with empty handle": {other, nil, "line", ""},
	} {
		assert.Error(t, db.Exec(insert, testid.ID("wi-bad"), ev, args[0], args[1], args[2], args[3], code("z")).Error, name)
	}
	assert.Error(t, db.Exec(insert, testid.ID("wi-bad"), ev, usr, nil, "line", "@u", code("y")).Error, "still one per user and event")

	_, err = p.DownTo(ctx, 17)
	require.Error(t, err, "refused while a walk-in exists")
	assert.EqualValues(t, 5, count(t, db, `SELECT count(*) FROM registrations`), "nothing is deleted")

	mustExec(t, db, `DELETE FROM registrations WHERE user_id IS NULL`)
	_, err = p.DownTo(ctx, 17)
	require.NoError(t, err)
	assert.Equal(t, before, row())
	assert.Error(t, db.Exec(`UPDATE registrations SET contact_handle = NULL`).Error, "NOT NULL again")
	assert.Error(t, db.Exec(`UPDATE registrations SET user_id = NULL`).Error, "NOT NULL again")
}
