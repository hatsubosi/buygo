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
			"items":      `SELECT count(*) FROM order_items`,
			"payments":   `SELECT count(*) FROM payments`,
			"pending":    `SELECT count(*) FROM payments WHERE status = 'pending'`,
			"specs":      `SELECT count(*) FROM product_specs`,
			"managers":   `SELECT count(*) FROM group_buy_managers`,
			"favorites":  `SELECT count(*) FROM favorite_managers`,
			"pickup":     `SELECT count(*) FROM pickup_options`,
			"rate_tmpl":  `SELECT count(*) FROM rate_rounding_templates`,
			"spec_tmpl":  `SELECT count(*) FROM spec_templates`,
			"open":       `SELECT count(*) FROM group_buys WHERE status = 'open'`,
			"draft":      `SELECT count(*) FROM group_buys WHERE status = 'draft'`,
			"closed":     `SELECT count(*) FROM group_buys WHERE status = 'closed'`,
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
	assert.Equal(t, int64(3), after1["group_buys"])
	assert.Equal(t, int64(1), after1["open"])
	assert.Equal(t, int64(1), after1["draft"])
	assert.Equal(t, int64(1), after1["closed"])
	assert.Equal(t, int64(9), after1["products"])
	assert.Equal(t, int64(1), after1["managers"])
	assert.Equal(t, int64(1), after1["favorites"])
	assert.Equal(t, int64(2), after1["rate_tmpl"])
	assert.Equal(t, int64(2), after1["spec_tmpl"])
	assert.Equal(t, int64(3), after1["orders"])
	assert.Equal(t, int64(1), after1["payments"])
	assert.Equal(t, int64(1), after1["pending"])
	assert.Equal(t, int64(1), after1["events"])

	var note string
	require.NoError(t, db.Raw(`SELECT note FROM pickup_options po JOIN group_buys g ON g.id = po.group_buy_id
		WHERE g.status = 'open' AND po.type = 'self'`).Scan(&note).Error)
	assert.Equal(t, "面交（限雙北）", note)
	var capped int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM product_specs WHERE max_quantity IS NOT NULL`).Scan(&capped).Error)
	assert.Equal(t, int64(2), capped, "one named spec and one default spec have a cap")

	// Three different members ordered in the open group buy, at three
	// different times and in different quantities; one reported a payment.
	var buyers, times, quantities, inOpen int64
	require.NoError(t, db.Raw(`SELECT count(DISTINCT o.user_id), count(DISTINCT o.created_at),
			count(DISTINCT (SELECT sum(i.quantity) FROM order_items i WHERE i.order_id = o.id)),
			count(*) FILTER (WHERE g.status = 'open')
		FROM orders o JOIN group_buys g ON g.id = o.group_buy_id`).Row().Scan(&buyers, &times, &quantities, &inOpen))
	assert.Equal(t, int64(3), buyers)
	assert.Equal(t, int64(3), times, "order times are staggered")
	assert.Equal(t, int64(3), quantities, "quantities differ")
	assert.Equal(t, int64(3), inOpen)
	var itemTimes int64
	require.NoError(t, db.Raw(`SELECT count(DISTINCT i.ordered_at) FROM order_items i`).Scan(&itemTimes).Error)
	assert.Equal(t, int64(3), itemTimes, "an item is ordered when its order is made")
	var early int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM orders o JOIN group_buys g ON g.id = o.group_buy_id
		WHERE o.created_at <= g.created_at`).Scan(&early).Error)
	assert.Zero(t, early, "an order comes after its group buy")
	var paid int64
	require.NoError(t, db.Raw(`SELECT p.amount FROM payments p`).Scan(&paid).Error)
	assert.Positive(t, paid)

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
