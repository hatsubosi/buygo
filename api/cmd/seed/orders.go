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

// seedOrder is one member's order in the open group buy. Each is saved by a
// service whose clock reads hoursAgo hours before the seed ran, so the orders
// (and their items) are staggered; orders.created_at has no DB default.
type seedOrder struct {
	buyer    int // index into seededUsers.buyers
	hoursAgo int
	items    []seedItem
	pickup   service.PickupInput
	contact  service.ContactInput
	// reportsPayment: the member also reports a transfer for the whole payable.
	reportsPayment bool
}

type seedItem struct {
	product, spec string
	quantity      int
}

func openOrders() []seedOrder {
	return []seedOrder{
		{
			buyer: 1, hoursAgo: 3, reportsPayment: true,
			items: []seedItem{
				{"北海道白色戀人", "白巧克力", 2},
				{"東京香蕉蛋糕", "", 1},
			},
			pickup:  service.PickupInput{Type: groupbuy.PickupTypeSelf},
			contact: service.ContactInput{Platform: "line", Handle: "user2-line"},
		},
		{
			buyer: 2, hoursAgo: 2,
			items: []seedItem{
				{"合味道杯麵禮盒", "海鮮", 3},
				{"抹茶巧克力", "", 2},
				{"蒸氣眼罩", "", 1},
			},
			pickup: service.PickupInput{
				Type: groupbuy.PickupTypeStore, StoreBrand: "7-ELEVEN", StoreName: "松江門市",
				RecipientName: "王小明", RecipientPhone: "0912-345-678",
			},
			contact: service.ContactInput{Platform: "line", Handle: "user3-line", Note: "杯麵請盡量挑效期長的"},
		},
		{
			buyer: 3, hoursAgo: 1,
			items:   []seedItem{{"保養面膜 30 片", "", 1}},
			pickup:  service.PickupInput{Type: groupbuy.PickupTypeSelf},
			contact: service.ContactInput{Platform: "line", Handle: "user4-line"},
		},
	}
}

// seedOrders makes three orders of user2, user3 and user4 in the open group
// buy through GroupBuyService, each with its own clock, and a pending
// transfer report on the first. An order is made only when its member has
// none in the group buy, and the payment only when the order has none, so
// seeding again adds nothing.
func seedOrders(ctx context.Context, database *gorm.DB, users *seededUsers, groupBuyID string, stdout io.Writer) error {
	repo := postgres.NewGroupBuyRepository(database)
	for _, o := range openOrders() {
		buyerID := users.buyers[o.buyer]
		member := auth.NewContext(ctx, auth.Identity{UserID: buyerID, Role: user.RoleUser})
		at := time.Now().Add(-time.Duration(o.hoursAgo) * time.Hour)
		atOrder := service.NewGroupBuyService(repo, func() time.Time { return at })

		var orderID string
		var found int64
		if err := database.Raw(`SELECT count(*) FROM orders WHERE group_buy_id = ? AND user_id = ?`, groupBuyID, buyerID).Scan(&found).Error; err != nil {
			return err
		}
		var view *service.OrderView
		if found == 0 {
			in := service.SaveMyOrderInput{GroupBuyID: groupBuyID, Contact: o.contact, Pickup: &o.pickup}
			for _, it := range o.items {
				var specID string
				if err := database.Raw(`SELECT s.id FROM product_specs s JOIN products p ON p.id = s.product_id
					WHERE p.group_buy_id = ? AND p.name = ? AND COALESCE(s.name, '') = ?`, groupBuyID, it.product, it.spec).Row().Scan(&specID); err != nil {
					return fmt.Errorf("spec of %s %q: %w", it.product, it.spec, err)
				}
				in.Items = append(in.Items, service.DesiredQuantity{SpecID: specID, Quantity: it.quantity})
			}
			v, _, err := atOrder.SaveMyOrder(member, in)
			if err != nil {
				return fmt.Errorf("order of user%d: %w", o.buyer+1, err)
			}
			view = v
			fmt.Fprintf(stdout, "Created order of user%d in %s\n", o.buyer+1, openGroupBuyTitle)
		} else {
			fmt.Fprintf(stdout, "Order of user%d already exists\n", o.buyer+1)
		}
		if !o.reportsPayment {
			continue
		}
		if view == nil {
			v, err := atOrder.GetMyGroupBuyOrder(member, groupBuyID)
			if err != nil {
				return err
			}
			view = v
		}
		orderID = view.Order.ID
		var paid int64
		if err := database.Raw(`SELECT count(*) FROM payments WHERE order_id = ?`, orderID).Scan(&paid).Error; err != nil {
			return err
		}
		if paid > 0 {
			continue
		}
		paidAt := at.Add(30 * time.Minute)
		afterPaid := service.NewGroupBuyService(repo, func() time.Time { return paidAt })
		if _, err := afterPaid.AddMyPayment(member, orderID, service.PaymentInput{
			Method: payment.MethodTransfer, AccountLast5: "40217", Amount: view.Amounts.Summary.Payable, PaidAt: &paidAt,
		}); err != nil {
			return fmt.Errorf("payment of user%d: %w", o.buyer+1, err)
		}
		fmt.Fprintf(stdout, "Reported a payment of user%d\n", o.buyer+1)
	}
	return nil
}
