package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// proposalRow inserts a proposal of userID in the shop's group buy, with a
// URL and a note. productID is the product an accepted one became.
func (sh *shop) proposalRow(t *testing.T, userID, status, productID string) string {
	t.Helper()
	id := uuid.NewString()
	var by, reason, product any
	var at any
	if status != "pending" {
		by, at = sh.gb.Creator.ID, sh.clk.Now()
	}
	if status == "rejected" {
		reason = "買不到"
	}
	if productID != "" {
		product = productID
	}
	require.NoError(t, sh.db.Exec(`INSERT INTO proposals (id, group_buy_id, user_id, url, name, spec_name, price_original,
			source_currency, quantity, note, status, reject_reason, product_id, decided_by, decided_at, created_at, updated_at)
		VALUES (?, ?, ?, 'https://shop.example/item', '想買的', '紅', 1200, 'JPY', 2, '請幫我', ?, ?, ?, ?, ?, ?, ?)`,
		id, sh.gb.ID, userID, status, reason, product, by, at, sh.clk.Now(), sh.clk.Now()).Error)
	return id
}

func (sh *shop) proposerRow(t *testing.T, userID string) {
	t.Helper()
	require.NoError(t, sh.db.Exec(`INSERT INTO proposers (group_buy_id, user_id, contact_platform, contact_handle, notice_agreed_at, created_at, updated_at)
		VALUES (?, ?, 'line', '@proposer', ?, ?, ?)`, sh.gb.ID, userID, sh.clk.Now(), sh.clk.Now(), sh.clk.Now()).Error)
}

// linked is a proposed product of userID whose product and spec carry a
// source link, as an accepted proposal's may.
func (sh *shop) linked(t *testing.T, name, userID string) *groupbuy.Product {
	t.Helper()
	p := sh.proposed(t, name, userID)
	sh.link(t, p.ID)
	return p
}

func (sh *shop) link(t *testing.T, productID string) {
	t.Helper()
	require.NoError(t, sh.db.Exec(`UPDATE products SET source_url = 'https://shop.example/item' WHERE id = ?`, productID).Error)
	require.NoError(t, sh.db.Exec(`UPDATE product_specs SET source_url = 'https://shop.example/item/spec' WHERE product_id = ?`, productID).Error)
}

// links are the source links left on a product and its specs.
func (sh *shop) links(t *testing.T, productID string) int {
	t.Helper()
	var n int
	require.NoError(t, sh.db.Raw(`SELECT (SELECT count(source_url) FROM products WHERE id = @id) +
		(SELECT count(source_url) FROM product_specs WHERE product_id = @id)`, map[string]any{"id": productID}).Scan(&n).Error)
	return n
}

func (sh *shop) scalar(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, sh.db.Raw(sql, args...).Scan(&n).Error)
	return n
}

// proposalsBut is every proposal of the group buy without the two columns
// that are cleared.
func (sh *shop) proposalsBut(t *testing.T) string {
	t.Helper()
	return rowsJSON(t, sh.db, without+`proposals r WHERE group_buy_id = ?`, "{url,note}", sh.gb.ID)
}

// proposerRows are the whole proposers rows where column is value.
func (sh *shop) proposerRows(t *testing.T, column, value string) string {
	t.Helper()
	return rowsJSON(t, sh.db, `SELECT COALESCE(jsonb_agg(to_jsonb(r) ORDER BY r.group_buy_id, r.user_id), '[]')::text
		FROM proposers r WHERE `+column+` = ?`, value)
}

// goods is what must outlive the clearing: the orders' lines and the prices.
func (sh *shop) goods(t *testing.T) []string {
	t.Helper()
	return []string{
		rowsJSON(t, sh.db, without+`order_items r`, "{}"),
		rowsJSON(t, sh.db, without+`orders r`, "{recipient_name,recipient_phone,address}"),
		rowsJSON(t, sh.db, without+`products r`, "{source_url}"),
		rowsJSON(t, sh.db, without+`product_specs r`, "{source_url}"),
	}
}

func TestRule_PX37_ArchivedProposalDataCleared(t *testing.T) {
	sh := newShop(t)
	a, _ := sh.buyer(t)
	mine := sh.linked(t, "mine", a.ID)
	sh.mustAdjust(t, a, &lineContact, want(mine.Specs[0], 2))
	sh.proposalRow(t, a.ID, "accepted", mine.ID)
	sh.proposalRow(t, a.ID, "pending", "")
	sh.proposalRow(t, a.ID, "rejected", "")
	sh.proposerRow(t, a.ID)
	// A listed product's links are part of the group buy.
	listed := sh.snack.ProductID
	sh.link(t, listed)
	listedLinks := sh.links(t, listed)

	other := newShopIn(t, sh.db, "never-archived")
	b, _ := other.buyer(t)
	theirs := other.linked(t, "theirs", b.ID)
	other.proposalRow(t, b.ID, "rejected", "")
	other.proposerRow(t, b.ID)
	otherRows := []string{
		rowsJSON(t, sh.db, without+`proposals r WHERE group_buy_id = ?`, "{}", other.gb.ID),
		sh.proposerRows(t, "group_buy_id", other.gb.ID),
	}

	sh.to(t, groupbuy.GroupBuyStatusEnded)
	sh.to(t, groupbuy.GroupBuyStatusArchived)
	rows, goods := sh.proposalsBut(t), sh.goods(t)
	const kept = `SELECT count(url) + count(note) FROM proposals WHERE group_buy_id = ?`

	sh.clk.Advance(keepFor - time.Second)
	assert.Zero(t, sh.clear(t), "one second short of 90 days")
	assert.Equal(t, 6, sh.scalar(t, kept, sh.gb.ID))
	assert.Equal(t, 2, sh.links(t, mine.ID))

	sh.clk.Advance(time.Second)
	assert.EqualValues(t, 1, sh.clear(t), "90 days exactly")
	assert.Zero(t, sh.scalar(t, kept, sh.gb.ID), "URLs and notes go")
	assert.Zero(t, sh.links(t, mine.ID), "the links copied to the proposed product and its spec go")
	assert.Equal(t, listedLinks, sh.links(t, listed))
	assert.Equal(t, rows, sh.proposalsBut(t), "names, prices, statuses and reasons stay")
	assert.Equal(t, goods, sh.goods(t), "so do the order, its lines and the prices")
	assert.Equal(t, otherRows, []string{
		rowsJSON(t, sh.db, without+`proposals r WHERE group_buy_id = ?`, "{}", other.gb.ID),
		sh.proposerRows(t, "group_buy_id", other.gb.ID),
	})
	assert.Equal(t, 2, sh.links(t, theirs.ID))
	assert.Zero(t, sh.clear(t), "a second run finds nothing")
}

// Each thing to clear is found on its own.
func TestRule_PX37_EachLeftoverIsDue(t *testing.T) {
	sh := newShop(t)
	a, _ := sh.buyer(t)
	mine := sh.proposed(t, "mine", a.ID)
	decided := sh.proposalRow(t, a.ID, "rejected", "")
	sh.to(t, groupbuy.GroupBuyStatusEnded)
	sh.to(t, groupbuy.GroupBuyStatusArchived)
	sh.clk.Advance(keepFor)
	require.EqualValues(t, 1, sh.clear(t))
	require.Zero(t, sh.clear(t))

	for name, leave := range map[string]string{
		"url":          `UPDATE proposals SET url = 'https://shop.example' WHERE id = '` + decided + `'`,
		"note":         `UPDATE proposals SET note = 'x' WHERE id = '` + decided + `'`,
		"product link": `UPDATE products SET source_url = 'https://shop.example' WHERE id = '` + mine.ID + `'`,
		"spec link":    `UPDATE product_specs SET source_url = 'https://shop.example' WHERE product_id = '` + mine.ID + `'`,
		"contact": `INSERT INTO proposers (group_buy_id, user_id, contact_platform, contact_handle, created_at, updated_at)
			VALUES ('` + sh.gb.ID + `', '` + a.ID + `', 'line', '@a', now(), now())`,
	} {
		require.NoError(t, sh.db.Exec(leave).Error, name)
		assert.EqualValues(t, 1, sh.clear(t), name)
		assert.Zero(t, sh.clear(t), name+": nothing left")
	}
}

func TestRule_PX37_ContactKeptOnlyWhilePending(t *testing.T) {
	sh := newShop(t)
	users := map[string]string{}
	for name, statuses := range map[string][]string{
		"pending only":         {"pending"},
		"pending and rejected": {"rejected", "pending"},
		"rejected only":        {"rejected"},
		"accepted only":        {"accepted"},
		"all withdrawn":        {},
	} {
		u, _ := sh.buyer(t)
		users[name] = u.ID
		sh.proposerRow(t, u.ID)
		for _, s := range statuses {
			sh.proposalRow(t, u.ID, s, "")
		}
	}
	sh.to(t, groupbuy.GroupBuyStatusEnded)
	sh.to(t, groupbuy.GroupBuyStatusArchived)
	sh.clk.Advance(keepFor)
	require.EqualValues(t, 1, sh.clear(t))

	var left []string
	require.NoError(t, sh.db.Raw(`SELECT user_id FROM proposers`).Scan(&left).Error)
	assert.ElementsMatch(t, []string{users["pending only"], users["pending and rejected"]}, left)
	// Restored, what waits is still there to be reviewed.
	sh.to(t, groupbuy.GroupBuyStatusEnded)
	waiting, err := sh.svc.ListProposals(sh.orgCtx, sh.gb.ID, groupbuy.ProposalPending, 0, 0)
	require.NoError(t, err)
	require.Len(t, waiting.Proposals, 2)
	assert.Empty(t, waiting.Proposals[0].URL, "cleared")
	assert.Equal(t, "想買的", waiting.Proposals[0].Name)
	assert.Zero(t, sh.clear(t), "a restored group buy keeps the rest")
}

func TestRule_PX38_DeleteMeAndProposals(t *testing.T) {
	e := newAccEnv(t)
	me, ctx := e.buyer(t)
	other, _ := e.buyer(t)
	mine := e.linked(t, "mine", me.ID)
	theirs := e.linked(t, "theirs", other.ID)
	for _, c := range []struct {
		user    string
		product *groupbuy.Product
	}{{me.ID, mine}, {other.ID, theirs}} {
		e.proposerRow(t, c.user)
		e.proposalRow(t, c.user, "pending", "")
		e.proposalRow(t, c.user, "rejected", "")
		e.proposalRow(t, c.user, "accepted", c.product.ID)
	}
	// An accepted proposal's line, delivered and paid: what blocks nothing.
	v, _ := e.mustAdjust(t, me, &lineContact, want(mine.Specs[0], 2))
	e.settle(t, ctx, v.Order.ID)

	accepted := func() string {
		return rowsJSON(t, e.db, without+`proposals r WHERE user_id = ? AND status = 'accepted'`, "{url,note}", me.ID)
	}
	others := func() []string {
		return []string{
			rowsJSON(t, e.db, without+`proposals r WHERE user_id = ?`, "{}", other.ID),
			e.proposerRows(t, "user_id", other.ID),
		}
	}
	wantAccepted, wantOthers, goods := accepted(), others(), e.goods(t)[2:]
	lines := rowsJSON(t, e.db, without+`order_items r`, "{}")

	require.NoError(t, e.accounts.DeleteMe(ctx, me.DisplayName), "a pending proposal blocks nothing")

	assert.Equal(t, 1, e.scalar(t, `SELECT count(*) FROM proposals WHERE user_id = ?`, me.ID), "pending and rejected go")
	assert.Zero(t, e.scalar(t, `SELECT count(url) + count(note) FROM proposals WHERE user_id = ?`, me.ID))
	assert.Equal(t, wantAccepted, accepted(), "the accepted one stays")
	assert.Zero(t, e.scalar(t, `SELECT count(*) FROM proposers WHERE user_id = ?`, me.ID))
	assert.Zero(t, e.links(t, mine.ID))
	assert.Equal(t, goods, e.goods(t)[2:], "the product stays private to them, at its price")
	assert.Equal(t, lines, rowsJSON(t, e.db, without+`order_items r`, "{}"))
	assert.Equal(t, wantOthers, others())
	assert.Equal(t, 2, e.links(t, theirs.ID))
}

// A member with no order still holds their group buy against a proposal
// being reviewed while they delete themselves (algorithms.md A-13c).
func TestRule_PX38_DeleteMeLocksProposedGroupBuys(t *testing.T) {
	for name, row := range map[string]func(e *accEnv, t *testing.T, userID string){
		"proposer row only": func(e *accEnv, t *testing.T, id string) { e.proposerRow(t, id) },
		"proposal only":     func(e *accEnv, t *testing.T, id string) { e.proposalRow(t, id, "accepted", "") },
	} {
		t.Run(name, func(t *testing.T) {
			e := newAccEnv(t)
			me, ctx := e.buyer(t)
			row(e, t, me.ID)
			tx := e.db.Begin()
			require.NoError(t, tx.Error)
			defer tx.Rollback()
			require.NoError(t, tx.Exec(`SELECT id FROM group_buys WHERE id = ? FOR SHARE`, e.gb.ID).Error)

			short, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			require.Error(t, e.accounts.DeleteMe(short, me.DisplayName), "it waits for the group buy")
			require.NoError(t, tx.Rollback().Error)
			require.NoError(t, e.accounts.DeleteMe(ctx, me.DisplayName))
		})
	}
}
