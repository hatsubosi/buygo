package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// advanceStep moves quantity units of a spec (product name, spec name) from
// one status to the next; a spec moved by less than everything it has in the
// source status is how a shipment arrives short.
type advanceStep struct {
	from, to groupbuy.OrderItemStatus
	moves    []seedItem
}

// fulfillmentSteps leaves the open group buy with one spec arriving short:
// 合味道 海鮮 (3 ordered, all by user3) has 2 at 海外抵達 and 1 still at 下單完成.
// 抹茶巧克力 and 保養面膜 are all in Taiwan; 白巧克力, 香蕉蛋糕 and 蒸氣眼罩 wait
// at 下單完成, which is what flow 2 moves on.
func fulfillmentSteps() []advanceStep {
	ordered := []seedItem{
		{"北海道白色戀人", "白巧克力", 2}, {"東京香蕉蛋糕", "", 1}, {"合味道杯麵禮盒", "海鮮", 3},
		{"抹茶巧克力", "", 2}, {"蒸氣眼罩", "", 1}, {"保養面膜 30 片", "", 1},
	}
	arrived := []seedItem{{"合味道杯麵禮盒", "海鮮", 2}, {"抹茶巧克力", "", 2}, {"保養面膜 30 片", "", 1}}
	inTaiwan := []seedItem{{"抹茶巧克力", "", 2}, {"保養面膜 30 片", "", 1}}
	return []advanceStep{
		{groupbuy.OrderItemStatusUnordered, groupbuy.OrderItemStatusOrdered, ordered},
		{groupbuy.OrderItemStatusOrdered, groupbuy.OrderItemStatusArrivedOverseas, arrived},
		{groupbuy.OrderItemStatusArrivedOverseas, groupbuy.OrderItemStatusShippedOverseas, inTaiwan},
		{groupbuy.OrderItemStatusShippedOverseas, groupbuy.OrderItemStatusArrivedDomestic, inTaiwan},
	}
}

// seedFulfillment, as organizer1, advances the open group buy's items, adds
// one cost, one adjustment on user3's order and one confirmed payment on
// user4's. Each part runs only when its state is not there yet.
func seedFulfillment(ctx context.Context, database *gorm.DB, users *seededUsers, groupBuyID string, stdout io.Writer) error {
	repo := postgres.NewGroupBuyRepository(database)
	organizer := auth.NewContext(ctx, auth.Identity{UserID: users.organizers[0], Role: user.RoleOrganizer})
	// The orders were made 1 to 3 hours ago; the steps follow them.
	at := time.Now().Add(-30 * time.Minute)
	svc := service.NewGroupBuyService(repo, func() time.Time { return at })

	var moved int64
	if err := database.Raw(`SELECT count(*) FROM order_items i JOIN orders o ON o.id = i.order_id
		WHERE o.group_buy_id = ? AND i.status <> 'unordered'`, groupBuyID).Scan(&moved).Error; err != nil {
		return err
	}
	if moved == 0 {
		for _, st := range fulfillmentSteps() {
			in := service.AdvanceInput{GroupBuyID: groupBuyID, From: st.from, To: st.to}
			for _, m := range st.moves {
				specID, err := specIDOf(database, groupBuyID, m)
				if err != nil {
					return err
				}
				in.Lines = append(in.Lines, service.SpecLine{SpecID: specID, Quantity: m.quantity})
			}
			if _, err := svc.AdvanceStatus(organizer, in); err != nil {
				return fmt.Errorf("advance %s to %s: %w", st.from, st.to, err)
			}
		}
		fmt.Fprintln(stdout, "Moved the items of", openGroupBuyTitle, "to different statuses")
	}

	var costs int64
	if err := database.Raw(`SELECT count(*) FROM group_buy_costs WHERE group_buy_id = ?`, groupBuyID).Scan(&costs).Error; err != nil {
		return err
	}
	if costs == 0 {
		if _, err := svc.AddCost(organizer, groupBuyID, groupbuy.CostInput{
			Kind: groupbuy.CostKindInternationalShipping, Name: "國際運費", Amount: "800", Currency: "TWD",
			Shared: true, SplitMethod: groupbuy.SplitByAmount,
		}); err != nil {
			return fmt.Errorf("cost: %w", err)
		}
		fmt.Fprintln(stdout, "Added a cost")
	}

	if err := seedOnOrder(database, users.buyers[2], groupBuyID, "order_adjustments", func(orderID string) error {
		_, err := svc.AddOrderAdjustment(organizer, orderID, "包裝費", 30)
		return err
	}, stdout, "an adjustment"); err != nil {
		return err
	}
	// Tracking numbers: one parcel from overseas, two domestic ones for the
	// buyer who got the adjustment.
	var overseas int64
	if err := database.Raw(`SELECT count(*) FROM tracking_numbers WHERE group_buy_id = ?`, groupBuyID).Scan(&overseas).Error; err != nil {
		return err
	}
	if overseas == 0 {
		if _, err := svc.AddTrackingNumber(organizer, groupbuy.TrackingTarget{GroupBuyID: groupBuyID}, "EJ123456789JP", "第 1 箱・日本郵便"); err != nil {
			return fmt.Errorf("overseas tracking number: %w", err)
		}
		fmt.Fprintln(stdout, "Added an overseas tracking number")
	}
	if err := seedOnOrder(database, users.buyers[2], groupBuyID, "tracking_numbers", func(orderID string) error {
		target := groupbuy.TrackingTarget{OrderID: orderID}
		if _, err := svc.AddTrackingNumber(organizer, target, "9012 3456 7890", "黑貓宅急便"); err != nil {
			return err
		}
		_, err := svc.AddTrackingNumber(organizer, target, "7-11 取貨 A1234567", "")
		return err
	}, stdout, "domestic tracking numbers"); err != nil {
		return err
	}
	return seedOnOrder(database, users.buyers[3], groupBuyID, "payments", func(orderID string) error {
		view, err := svc.GetOrder(organizer, orderID)
		if err != nil {
			return err
		}
		paidAt := at.Add(-10 * time.Minute)
		_, err = svc.AddOrderPayment(organizer, orderID, service.PaymentInput{
			Method: payment.MethodCash, Amount: view.Amounts.Summary.Payable, PaidAt: &paidAt,
		})
		return err
	}, stdout, "a confirmed payment")
}

// seedOnOrder runs add on the buyer's order in the group buy when the
// table has no row for that order.
func seedOnOrder(database *gorm.DB, buyerID, groupBuyID, table string, add func(orderID string) error, stdout io.Writer, what string) error {
	var orderID string
	if err := database.Raw(`SELECT id FROM orders WHERE group_buy_id = ? AND user_id = ?`, groupBuyID, buyerID).Row().Scan(&orderID); err != nil {
		return err
	}
	var n int64
	if err := database.Raw(`SELECT count(*) FROM `+table+` WHERE order_id = ?`, orderID).Scan(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	if err := add(orderID); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	fmt.Fprintln(stdout, "Added", what)
	return nil
}

func specIDOf(database *gorm.DB, groupBuyID string, it seedItem) (string, error) {
	var specID string
	if err := database.Raw(`SELECT s.id FROM product_specs s JOIN products p ON p.id = s.product_id
		WHERE p.group_buy_id = ? AND p.name = ? AND COALESCE(s.name, '') = ?`, groupBuyID, it.product, it.spec).Row().Scan(&specID); err != nil {
		return "", fmt.Errorf("spec of %s %q: %w", it.product, it.spec, err)
	}
	return specID, nil
}
