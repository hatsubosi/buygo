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
			"open_ev":    `SELECT count(*) FROM events WHERE status = 'open'`,
			"ev_items":   `SELECT count(*) FROM event_items`,
			"ev_disc":    `SELECT count(*) FROM event_discounts`,
			"regs":       `SELECT count(*) FROM registrations`,
			"announce":   `SELECT count(*) FROM announcements`,
			"announced":  `SELECT count(*) FROM announcements WHERE starts_at <= now() AND (ends_at IS NULL OR ends_at > now())`,
			"reg_items":  `SELECT count(*) FROM registration_items`,
			"attended":   `SELECT coalesce(sum(attended_quantity),0) FROM registration_items`,
			"costs":      `SELECT count(*) FROM group_buy_costs`,
			"adjust":     `SELECT count(*) FROM order_adjustments`,
			"tracking":   `SELECT count(*) FROM tracking_numbers`,
			"track_dom":  `SELECT count(*) FROM tracking_numbers WHERE order_id IS NOT NULL`,
			"confirmed":  `SELECT count(*) FROM payments WHERE status = 'confirmed'`,
			"item_rows":  `SELECT count(*) FROM order_items`,
			"ordered":    `SELECT coalesce(sum(quantity),0) FROM order_items WHERE status = 'ordered'`,
			"overseas":   `SELECT coalesce(sum(quantity),0) FROM order_items WHERE status = 'arrived_overseas'`,
			"domestic":   `SELECT coalesce(sum(quantity),0) FROM order_items WHERE status = 'arrived_domestic'`,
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
	assert.Equal(t, int64(4), after1["group_buys"])
	assert.Equal(t, int64(2), after1["open"])
	assert.Equal(t, int64(1), after1["draft"])
	assert.Equal(t, int64(1), after1["closed"])
	assert.Equal(t, int64(10), after1["products"])
	assert.Equal(t, int64(1), after1["managers"])
	assert.Equal(t, int64(1), after1["favorites"])
	assert.Equal(t, int64(2), after1["rate_tmpl"])
	assert.Equal(t, int64(2), after1["spec_tmpl"])
	assert.Equal(t, int64(6), after1["orders"], "three of them claims in the bundle")
	assert.Equal(t, int64(2), after1["payments"], "one pending, one confirmed")
	assert.Equal(t, int64(1), after1["pending"])
	assert.Equal(t, int64(1), after1["events"])
	assert.Equal(t, int64(1), after1["open_ev"])
	assert.Equal(t, int64(3), after1["ev_items"])
	assert.Equal(t, int64(2), after1["ev_disc"], "two discount levels")
	assert.Equal(t, int64(3), after1["regs"])
	assert.Equal(t, int64(3), after1["announce"])
	assert.Equal(t, int64(2), after1["announced"], "the third has not started yet")
	assert.Equal(t, int64(6), after1["reg_items"])
	assert.Positive(t, after1["attended"], "one registration has an attendance record")
	assert.Equal(t, int64(1), after1["costs"])
	assert.Equal(t, int64(1), after1["adjust"])
	assert.Equal(t, int64(3), after1["tracking"])
	assert.Equal(t, int64(2), after1["track_dom"])
	assert.Equal(t, int64(1), after1["confirmed"])
	assert.Equal(t, int64(5), after1["ordered"], "白巧克力 2, 香蕉蛋糕 1, 海鮮 1, 眼罩 1 wait at 下單完成")
	assert.Equal(t, int64(2), after1["overseas"])
	assert.Equal(t, int64(3), after1["domestic"])
	// 合味道 海鮮 arrived short: part of it is further along than the rest.
	var kinds int64
	require.NoError(t, db.Raw(`SELECT count(DISTINCT i.status) FROM order_items i
		JOIN product_specs s ON s.id = i.spec_id WHERE s.name = '海鮮'`).Scan(&kinds).Error)
	assert.Equal(t, int64(2), kinds)

	var note string
	require.NoError(t, db.Raw(`SELECT note FROM pickup_options po JOIN group_buys g ON g.id = po.group_buy_id
		WHERE g.title = ? AND po.type = 'self'`, openGroupBuyTitle).Scan(&note).Error)
	assert.Equal(t, "面交（限雙北）", note)
	var capped int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM product_specs WHERE max_quantity IS NOT NULL`).Scan(&capped).Error)
	assert.Equal(t, int64(2), capped, "one named spec and one default spec have a cap")

	// Three different members ordered in the first open group buy, at three
	// different times and in different quantities; one reported a payment.
	var buyers, times, quantities, inOpen int64
	require.NoError(t, db.Raw(`SELECT count(DISTINCT o.user_id), count(DISTINCT o.created_at),
			count(DISTINCT (SELECT sum(i.quantity) FROM order_items i WHERE i.order_id = o.id)),
			count(*) FILTER (WHERE g.status = 'open')
		FROM orders o JOIN group_buys g ON g.id = o.group_buy_id WHERE g.title = ?`, openGroupBuyTitle).Row().Scan(&buyers, &times, &quantities, &inOpen))
	assert.Equal(t, int64(3), buyers)
	assert.Equal(t, int64(3), times, "order times are staggered")
	assert.Equal(t, int64(3), quantities, "quantities differ")
	assert.Equal(t, int64(3), inOpen)
	var itemTimes int64
	require.NoError(t, db.Raw(`SELECT count(DISTINCT i.ordered_at) FROM order_items i
		JOIN orders o ON o.id = i.order_id JOIN group_buys g ON g.id = o.group_buy_id
		WHERE g.title = ?`, openGroupBuyTitle).Scan(&itemTimes).Error)
	assert.Equal(t, int64(3), itemTimes, "an item is ordered when its order is made")
	var early int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM orders o JOIN group_buys g ON g.id = o.group_buy_id
		WHERE o.created_at <= g.created_at`).Scan(&early).Error)
	assert.Zero(t, early, "an order comes after its group buy")
	var paid int64
	require.NoError(t, db.Raw(`SELECT p.amount FROM payments p WHERE p.status = 'pending'`).Scan(&paid).Error)
	assert.Positive(t, paid)

	// The bundle: one box of twelve sub-items, opened by user2, 7 of them
	// claimed by three members.
	var pieces, claimed, claimers int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM product_specs WHERE bundle_quantity = 1`).Scan(&pieces).Error)
	assert.Equal(t, int64(12), pieces)
	require.NoError(t, db.Raw(`SELECT coalesce(sum(i.quantity), 0), count(DISTINCT o.user_id)
		FROM order_items i JOIN orders o ON o.id = i.order_id WHERE i.bundle_id = ?`, seedBundleID).Row().Scan(&claimed, &claimers))
	assert.Equal(t, int64(7), claimed)
	assert.Equal(t, int64(3), claimers)
	var owner string
	require.NoError(t, db.Raw(`SELECT u.display_name FROM bundles b JOIN users u ON u.id = b.owner_id
		WHERE b.id = ? AND b.self_opened AND b.settled_at IS NULL`, seedBundleID).Scan(&owner).Error)
	assert.Equal(t, "user2", owner)

	// The event is open for registration, owned by organizer1, and one of its
	// three items has no seats left; the three registrations belong to three
	// different members.
	var fullItems, deadlineAhead, owned, registrants, attendedRegs, noRegistration int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM events e JOIN users u ON u.id = e.creator_id
		WHERE e.status = 'open' AND u.display_name = 'organizer1'`).Scan(&owned).Error)
	assert.Equal(t, int64(1), owned)
	require.NoError(t, db.Raw(`SELECT count(*) FROM events WHERE status = 'open' AND registration_deadline > now()`).Scan(&deadlineAhead).Error)
	assert.Equal(t, int64(1), deadlineAhead)
	require.NoError(t, db.Raw(`SELECT count(*) FROM event_items i
		WHERE i.max_participants IS NOT NULL AND i.max_participants - coalesce(
			(SELECT sum(r.quantity) FROM registration_items r WHERE r.event_item_id = i.id), 0) = 0`).Scan(&fullItems).Error)
	assert.Equal(t, int64(1), fullItems, "exactly one item is full: remaining 0")
	require.NoError(t, db.Raw(`SELECT count(DISTINCT user_id) FROM registrations`).Scan(&registrants).Error)
	assert.Equal(t, int64(3), registrants)
	require.NoError(t, db.Raw(`SELECT count(DISTINCT registration_id) FROM registration_items WHERE attended_quantity > 0`).Scan(&attendedRegs).Error)
	assert.Equal(t, int64(1), attendedRegs)
	require.NoError(t, db.Raw(`SELECT count(*) FROM users WHERE display_name IN ('user4', 'user5')
		AND id NOT IN (SELECT user_id FROM registrations)`).Scan(&noRegistration).Error)
	assert.Equal(t, int64(2), noRegistration, "user4 and user5 are free to register")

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

func TestSeed_ResetRefusesOutsideDevelopment(t *testing.T) {
	for _, env := range []string{"", "production", "staging", "Development"} {
		assert.Error(t, checkResetAllowed(env), env)
	}
	assert.NoError(t, checkResetAllowed("development"))
}

func TestSeed_ResetThenSeedGivesTheSameCounts(t *testing.T) {
	db := pgtest.New(t)
	ctx := context.Background()
	tables := func() map[string]int64 {
		var names []string
		require.NoError(t, db.Raw(`SELECT tablename FROM pg_tables WHERE schemaname = current_schema()
			AND tablename <> 'goose_db_version' ORDER BY tablename`).Scan(&names).Error)
		c := map[string]int64{}
		for _, n := range names {
			var k int64
			require.NoError(t, db.Raw(`SELECT count(*) FROM "`+n+`"`).Scan(&k).Error, n)
			c[n] = k
		}
		return c
	}
	var out bytes.Buffer
	require.NoError(t, run(ctx, db, "http://localhost:8080", &out))
	first := tables()
	require.NoError(t, resetData(db))
	for n, k := range tables() {
		assert.Zero(t, k, n)
	}
	var versions int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM goose_db_version`).Scan(&versions).Error)
	assert.Positive(t, versions, "the migration history stays")
	require.NoError(t, run(ctx, db, "http://localhost:8080", &out))
	assert.Equal(t, first, tables())
	require.NoError(t, resetData(db))
	require.NoError(t, run(ctx, db, "http://localhost:8080", &out))
	assert.Equal(t, first, tables(), "reset and seed twice gives the same counts")
}
