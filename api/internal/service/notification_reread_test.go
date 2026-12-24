package service_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// A price edit that commits while a manager's adjustment waits for the specs
// is part of what was owed before it, not of what the adjustment added.
func TestRule_NT17_PriceReadAfterTheLocks(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	for _, c := range []struct {
		name     string
		newPrice int64
		pieces   int
		told     int
	}{
		{"the price halves and the pieces double", 200, 2, 1},
		{"the price doubles and the adjustment adds nothing", 800, 1, 0},
		{"the price falls to nothing and the pieces double", 0, 2, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			sh := newShop(t, withPricing(groupbuy.PricingModeWholeOrder)).mailing()
			_, o := sh.ordered(t)
			require.NoError(t, sh.db.Exec(`UPDATE products SET price_original = 400`).Error)
			require.NoError(t, sh.db.Exec(`UPDATE product_specs SET price_original = NULL`).Error)
			tx := sh.db.Begin()
			defer tx.Rollback()
			require.NoError(t, tx.Exec(`SELECT id FROM product_specs WHERE id = ? FOR UPDATE`, sh.s.ID).Error)
			require.NoError(t, tx.Exec(`UPDATE products SET price_original = ?`, c.newPrice).Error)
			done := make(chan error, 1)
			go func() {
				_, _, err := sh.svc.AdjustOrder(sh.orgCtx, service.AdjustOrderInput{GroupBuyID: sh.gb.ID, UserID: o.UserID,
					Items: []service.DesiredQuantity{want(sh.s, c.pieces)}})
				done <- err
			}()
			blocked(t, sh.db)
			require.NoError(t, tx.Commit().Error)
			require.NoError(t, <-done)
			assert.Len(t, told(t, sh.db, notify.KindAmountDue), c.told)
		})
	}
}

// A product added and ordered while a pickup change waits for the order is
// seen by it: the change is saved and answered, with mail or without.
func TestRule_PK02_ProductAddedWhilePickupWaits(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	for _, mail := range []bool{false, true} {
		sh := newShop(t)
		if mail {
			sh.mailing()
		}
		_, o := sh.ordered(t)
		tx := sh.db.Begin()
		defer tx.Rollback()
		require.NoError(t, tx.Exec(`SELECT id FROM orders WHERE id = ? FOR UPDATE`, o.ID).Error)
		done := make(chan error, 1)
		go func() {
			v, err := sh.svc.SetOrderPickup(sh.orgCtx, service.SetOrderPickupInput{OrderID: o.ID, Pickup: homePickup})
			if err == nil {
				assert.Len(t, v.Order.Items, 2)
			}
			done <- err
		}()
		blocked(t, sh.db)
		sh.addProductToOrder(t, tx, o.ID)
		require.NoError(t, tx.Commit().Error)
		require.NoError(t, <-done, "mail=%v", mail)
		v, err := sh.svc.GetOrder(sh.orgCtx, o.ID)
		require.NoError(t, err)
		assert.Equal(t, groupbuy.PickupTypeHome, v.Order.PickupType, "mail=%v", mail)
	}
}

func blocked(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.Eventually(t, func() bool {
		var n int
		return db.Raw(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n).Error == nil && n > 0
	}, 10*time.Second, 10*time.Millisecond)
}

// addProductToOrder gives the group buy a new product and the order a piece of
// it, inside tx: copies of the shop's first spec, its product and the order's
// item.
func (sh *shop) addProductToOrder(t *testing.T, tx *gorm.DB, orderID string) {
	t.Helper()
	product, spec := uuid.NewString(), uuid.NewString()
	// copyRow inserts table's row where, with the columns of set replaced.
	copyRow := func(table, where string, id string, set map[string]string) {
		var cols []string
		require.NoError(t, tx.Raw(`SELECT column_name FROM information_schema.columns WHERE table_schema = 'public'
			AND table_name = ? AND is_generated = 'NEVER' ORDER BY ordinal_position`, table).Scan(&cols).Error)
		values := make([]string, len(cols))
		for i, c := range cols {
			values[i] = c
			if v, ok := set[c]; ok {
				values[i] = "'" + v + "'"
			}
		}
		require.NoError(t, tx.Exec(`INSERT INTO `+table+` (`+strings.Join(cols, ", ")+`) SELECT `+
			strings.Join(values, ", ")+` FROM `+table+` WHERE `+where+` = ? LIMIT 1`, id).Error)
	}
	var from string
	require.NoError(t, tx.Raw(`SELECT product_id FROM product_specs WHERE id = ?`, sh.s.ID).Scan(&from).Error)
	copyRow("products", "id", from, map[string]string{"id": product})
	copyRow("product_specs", "id", sh.s.ID, map[string]string{"id": spec, "product_id": product})
	copyRow("order_items", "order_id", orderID, map[string]string{
		"id": uuid.NewString(), "product_id": product, "spec_id": spec, "status": "unordered"})
}

// A product added and ordered while a hand-over waits for the order is in the
// answer: the goods are recorded and nothing fails.
func TestRule_IT11_ProductAddedWhileDeliveryWaits(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh := newShop(t)
	_, o := sh.ordered(t)
	sh.arrive(t, service.SpecLine{SpecID: sh.s.ID, Quantity: 1})
	tx := sh.db.Begin()
	defer tx.Rollback()
	require.NoError(t, tx.Exec(`SELECT id FROM orders WHERE id = ? FOR UPDATE`, o.ID).Error)
	done := make(chan error, 1)
	var answered *service.OrderView
	go func() {
		v, err := sh.svc.MarkOrderDelivered(sh.orgCtx, o.ID, nil)
		answered = v
		done <- err
	}()
	blocked(t, sh.db)
	sh.addProductToOrder(t, tx, o.ID)
	require.NoError(t, tx.Commit().Error)
	require.NoError(t, <-done)
	assert.Len(t, answered.Order.Items, 2)
	v, err := sh.svc.GetOrder(sh.orgCtx, o.ID)
	require.NoError(t, err)
	assert.Equal(t, v.Amounts, answered.Amounts)
}
