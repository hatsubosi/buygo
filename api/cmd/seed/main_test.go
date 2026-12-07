package main

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

func TestSeed_RunsTwiceWithoutDuplicates(t *testing.T) {
	db := pgtest.New(t)
	ctx := context.Background()
	counts := func() map[string]int64 {
		c := map[string]int64{}
		for name, sql := range map[string]string{
			"users":      `SELECT count(*) FROM users`,
			"sysadmin":   `SELECT count(*) FROM users WHERE role = 'sysadmin'`,
			"organizer":  `SELECT count(*) FROM users WHERE role = 'organizer'`,
			"user":       `SELECT count(*) FROM users WHERE role = 'user'`,
			"dev":        `SELECT count(*) FROM user_identities WHERE provider = 'dev'`,
			"group_buys": `SELECT count(*) FROM group_buys`,
			"products":   `SELECT count(*) FROM products`,
			"orders":     `SELECT count(*) FROM orders`,
			"events":     `SELECT count(*) FROM events`,
		} {
			var n int64
			require.NoError(t, db.Raw(sql).Scan(&n).Error, name)
			c[name] = n
		}
		return c
	}

	var first bytes.Buffer
	require.NoError(t, run(ctx, db, "http://localhost:8080", &first))
	after1 := counts()
	assert.Equal(t, int64(1), after1["sysadmin"])
	assert.Equal(t, int64(2), after1["organizer"])
	assert.Equal(t, int64(5), after1["user"])
	assert.Equal(t, int64(8), after1["users"])
	assert.Equal(t, int64(8), after1["dev"])
	assert.Equal(t, int64(2), after1["group_buys"])
	assert.Equal(t, int64(4), after1["products"])
	assert.Equal(t, int64(1), after1["orders"])
	assert.Equal(t, int64(1), after1["events"])

	var second bytes.Buffer
	require.NoError(t, run(ctx, db, "http://localhost:8080", &second))
	assert.Equal(t, after1, counts(), "a second run adds nothing")

	for _, out := range []string{first.String(), second.String()} {
		assert.Contains(t, out, "http://localhost:8080/auth/dev/login?name=admin&role=sysadmin")
		assert.Contains(t, out, "/auth/dev/login?name=organizer2&role=organizer")
		assert.Contains(t, out, "/auth/dev/login?name=user5&role=user")
		assert.Contains(t, out, "BUYGO_DEV_LOGIN=true")
	}
}
