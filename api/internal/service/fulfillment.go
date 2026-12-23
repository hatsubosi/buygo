package service

import (
	"context"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// SpecLine asks for Quantity units of one spec.
type SpecLine = groupbuy.SpecLine

// AdvanceInput is a batch advance or its preview (algorithms.md A-7).
type AdvanceInput struct {
	GroupBuyID string
	From, To   groupbuy.OrderItemStatus
	Lines      []SpecLine
}

// checkFulfillmentRead is who may see a group buy's fulfillment: creator,
// managers and sysadmins (AZ-01: NotFound for a group buy the caller cannot
// see, PermissionDenied for one they can but do not run).
func checkFulfillmentRead(c caller, gb *groupbuy.GroupBuy) error {
	if !c.visible(gb) {
		return ErrNotFound
	}
	if !c.canManage(gb) {
		return ErrPermissionDenied
	}
	return nil
}

// GetSpecSummary returns every spec of the group buy with its quantity in
// each item status, the buyers and the pending payment records (A-18).
func (s *GroupBuyService) GetSpecSummary(ctx context.Context, groupBuyID string) (*groupbuy.SpecSummary, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	return s.repo.GetSpecSummary(ctx, groupBuyID, func(gb *groupbuy.GroupBuy) error {
		return checkFulfillmentRead(c, gb)
	})
}

// PreviewAdvance shows who would receive each quantity, without writing:
// every item of the listed specs in the source status, in allocation
// order, the ones not reached with quantity 0. With To = failed it
// previews FailSpecItems (A-8: any source but delivered and failed, latest
// order first).
func (s *GroupBuyService) PreviewAdvance(ctx context.Context, in AdvanceInput) ([]*groupbuy.Allocation, error) {
	return s.allocate(ctx, in, in.To == groupbuy.OrderItemStatusFailed, false)
}

// AdvanceStatus moves the lines' quantities from one status to a later one,
// earliest order first, splitting an item when only part of it moves; all
// lines or nothing (A-7). It returns the items that moved.
func (s *GroupBuyService) AdvanceStatus(ctx context.Context, in AdvanceInput) ([]*groupbuy.Allocation, error) {
	return s.allocate(ctx, in, false, true)
}

func (s *GroupBuyService) allocate(ctx context.Context, in AdvanceInput, latestFirst, write bool) ([]*groupbuy.Allocation, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	check := groupbuy.CheckAdvance(in.From, in.To)
	if latestFirst {
		check = groupbuy.CheckFailFrom(in.From)
	}
	if check != nil {
		return nil, check
	}
	if err := groupbuy.CheckSpecLines(in.Lines); err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	req := groupbuy.AllocateRequest{
		GroupBuyID:  in.GroupBuyID,
		From:        in.From,
		To:          in.To,
		Lines:       in.Lines,
		LatestFirst: latestFirst,
		Write:       write,
		NewID:       newItemID,
	}
	if (s.mailOn || s.discordOn) && in.To == groupbuy.OrderItemStatusArrivedDomestic {
		req.Notices = func(moved []*groupbuy.Allocation) []notify.Pending {
			var rows []notify.Pending
			if s.mailOn {
				rows = s.arrivals(userID, moved)
			}
			// One message for the whole step (NT-26).
			if s.discordOn && len(moved) > 0 {
				rows = append(rows, notify.Post(notify.KindDiscordArrived, in.GroupBuyID, s.now()))
			}
			return rows
		}
	}
	return s.repo.AllocateItems(ctx, req, func(gb *groupbuy.GroupBuy) error {
		// A-7: an archived group buy does not change; looking is fine.
		if write {
			return checkFulfillmentWrite(c, gb)
		}
		return checkFulfillmentRead(c, gb)
	})
}

// checkFulfillmentWrite is checkFulfillmentRead plus A-7's rule that an
// archived group buy does not change.
func checkFulfillmentWrite(c caller, gb *groupbuy.GroupBuy) error {
	return checkItemsWrite(c, gb, "團購已封存，不能改商品狀態")
}

// FailSpecItems marks the lines' quantities failed, latest order first,
// splitting an item when only part of it fails; all lines or nothing
// (A-8). from is any status but delivered and failed. It returns the items
// that changed.
func (s *GroupBuyService) FailSpecItems(ctx context.Context, groupBuyID string, from groupbuy.OrderItemStatus, lines []SpecLine) ([]*groupbuy.Allocation, error) {
	return s.allocate(ctx, AdvanceInput{GroupBuyID: groupBuyID, From: from, To: groupbuy.OrderItemStatusFailed, Lines: lines}, true, true)
}

// FailOrderItem marks one item failed: the whole item when quantity is nil,
// else that many units split off it (A-8, IT-09). The permission is checked
// on the item's own group buy (AZ-01). It returns the order.
func (s *GroupBuyService) FailOrderItem(ctx context.Context, itemID string, quantity *int) (*OrderView, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	o, gb, err := s.repo.FailOrderItem(ctx, itemID, newItemID,
		func(gb *groupbuy.GroupBuy) error { return checkFulfillmentWrite(c, gb) },
		func(it *groupbuy.OrderItem) (int, error) { return groupbuy.CheckFailItem(it, quantity) })
	if err != nil {
		return nil, err
	}
	return s.orderView(gb, o)
}

func newItemID() string { return uuid.New().String() }

// arrivals tells each owner of an order pieces of which moved.
func (s *GroupBuyService) arrivals(actorID string, moved []*groupbuy.Allocation) []notify.Pending {
	now := s.now()
	var rows []notify.Pending
	for _, a := range moved {
		if a.User != nil {
			rows = append(rows, notices(notify.KindArrived, actorID, a.OrderID, a.OrderID, now, a.User.ID)...)
		}
	}
	return rows
}
