package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// DesiredQuantity is the total non-failed quantity the member wants of a
// spec, including what is already ordered (A-3, OR-03).
type DesiredQuantity struct {
	SpecID   string
	Quantity int
	// BundleID is the opened bundle a piece is claimed in; empty for an
	// ordinary spec.
	BundleID string
}

// NewBundle is a bundle the member opens with the save.
type NewBundle struct {
	ID        string
	ProductID string
	Pieces    []DesiredQuantity // their BundleID empty
}

// ContactInput is how the organizer reaches the member (common Contact);
// Platform is one of groupbuy.ContactPlatforms.
type ContactInput struct {
	Platform string
	Handle   string
	Note     string
}

// PickupInput is a pickup choice; see groupbuy.PickupInput.
type PickupInput = groupbuy.PickupInput

// SaveMyOrderInput is a SaveMyOrder request. Pickup nil means not sent.
type SaveMyOrderInput struct {
	GroupBuyID   string
	Items        []DesiredQuantity
	Contact      ContactInput
	Pickup       *PickupInput
	NoticeAgreed bool
	OpenBundles  []NewBundle
}

// OrderView is an order as its owner sees it: the order with items,
// payments and user, its group buy, and what the server computes for the
// screen (A-5, A-6, A-18).
type OrderView struct {
	Order    *groupbuy.Order
	GroupBuy *groupbuy.GroupBuy
	Amounts  groupbuy.OrderAmounts
	// GroupBuyStatus is the group buy's status at the service's clock
	// (A-1, archived included; OR-19).
	GroupBuyStatus groupbuy.GroupBuyStatus

	CanEditItems         bool
	CanCancel            bool
	NeedsPickupChoice    bool
	PaymentTimingChanged bool
	// PickupNote is the current note of the chosen pickup option (PK-08).
	PickupNote string
	// PickupExternalURL is the store link that applies (A-18).
	PickupExternalURL string
	// Bundles are the ones the member owns, and BundlesFallTotal what their
	// unclaimed pieces would add to the goods as claims stand.
	Bundles          []*OwnedBundle
	BundlesFallTotal int64
}

// OwnedBundle is one bundle of the member's with what it comes to.
type OwnedBundle struct {
	ID, ProductID, ProductName            string
	Number                                int
	SelfOpened, Settled, Ordered          bool
	Unclaimed                             int
	FallAmount, ClaimedAmount, OwnerTotal int64
	CanCancel, OthersClaimed              bool
}

// ItemNames returns the product and spec names of an item of the order;
// the default spec's name is empty.
func (v *OrderView) ItemNames(it *groupbuy.OrderItem) (product, spec string) {
	for _, p := range v.GroupBuy.Products {
		for _, s := range p.Specs {
			if s.ID == it.SpecID {
				return p.Name, s.Name
			}
		}
	}
	return "", ""
}

// MemberProposed reports whether the item is of a proposed product.
func (v *OrderView) MemberProposed(it *groupbuy.OrderItem) bool {
	for _, p := range v.GroupBuy.Products {
		if p.ID == it.ProductID {
			return p.ProposedBy != ""
		}
	}
	return false
}

// orderView computes the view of o in gb at now.
func (s *GroupBuyService) orderView(gb *groupbuy.GroupBuy, o *groupbuy.Order) (*OrderView, error) {
	totals, err := gb.OrderTotals(o)
	if err != nil {
		return nil, err
	}
	return s.orderViewWith(gb, o, gb.Pricing().Amounts(totals))
}

// orderViewWith is orderView with the amounts already computed (the list
// takes them from one aggregate query).
func (s *GroupBuyService) orderViewWith(gb *groupbuy.GroupBuy, o *groupbuy.Order, amounts groupbuy.OrderAmounts) (*OrderView, error) {
	now := s.now()
	status := gb.EffectiveStatus(now)
	v := &OrderView{
		Order:                o,
		GroupBuy:             gb,
		Amounts:              amounts,
		GroupBuyStatus:       status,
		CanEditItems:         status == groupbuy.GroupBuyStatusActive,
		CanCancel:            gb.CancelBlocker(o, now) == nil,
		NeedsPickupChoice:    gb.NeedsPickupChoice(o),
		PaymentTimingChanged: gb.PaymentTimingChanged(o),
		PickupExternalURL:    gb.StoreLink(o),
	}
	if opt := gb.PickupOption(o.PickupType); opt != nil {
		v.PickupNote = opt.Note
	}
	if err := s.fillOwnedBundles(v, now); err != nil {
		return nil, err
	}
	return v, nil
}

// checkContact validates and trims a contact (OR-11, OR-18).
func checkContact(c ContactInput) (ContactInput, error) {
	c.Handle = strings.TrimSpace(c.Handle)
	if !slices.Contains(groupbuy.ContactPlatforms, c.Platform) || c.Handle == "" {
		return c, fmt.Errorf("%w: 請填聯絡方式（平台與帳號）", ErrInvalidArgument)
	}
	if err := groupbuy.CheckRunes("聯絡帳號", c.Handle, groupbuy.MaxContactHandleRunes); err != nil {
		return c, err
	}
	if err := groupbuy.CheckRunes("備註", c.Note, groupbuy.MaxOrderNoteRunes); err != nil {
		return c, err
	}
	return c, nil
}

// SaveMyOrder creates or changes the caller's order in the group buy
// (algorithms.md A-3). It returns the order as stored, or cancelled when the
// save removed the last item (OR-13).
func (s *GroupBuyService) SaveMyOrder(ctx context.Context, in SaveMyOrderInput) (*OrderView, bool, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, false, ErrUnauthorized
	}
	contact, contactErr := checkContact(in.Contact)
	openings, items, openErr := checkOpenings(in.OpenBundles, in.Items)
	specIDs, wants, inputErr := checkWants(items)
	if inputErr == nil {
		inputErr = openErr
	}
	// The bundles items names, which openBundles refuses to create (BD-10).
	named := map[string]bool{}
	for _, it := range in.Items {
		named[strings.ToLower(it.BundleID)] = true
	}
	var bundleProducts []string
	for _, nb := range openings {
		bundleProducts = append(bundleProducts, nb.ProductID)
	}

	now := s.now()
	var cancelled bool
	stored, gb, err := s.repo.SaveOrder(ctx, in.GroupBuyID, c.id, specIDs, bundleProducts,
		func(_ groupbuy.OrderTx, gb *groupbuy.GroupBuy) (*groupbuy.Order, error) {
			if !c.visible(gb) {
				return nil, ErrNotFound
			}
			if gb.EffectiveStatus(now) != groupbuy.GroupBuyStatusActive {
				return nil, domainerr.WithReason(ErrFailedPrecondition, domainerr.ReasonNotOpen, "團購目前沒有開放下單")
			}
			if contactErr != nil {
				return nil, contactErr
			}
			if inputErr != nil {
				return nil, inputErr
			}
			code, _, err := auth.NewSecret()
			if err != nil {
				return nil, err
			}
			return &groupbuy.Order{
				PickupCode: code,
				ID:         uuid.NewString(), GroupBuyID: gb.ID, UserID: c.id,
				ContactPlatform: contact.Platform, ContactHandle: contact.Handle, Note: contact.Note,
				CreatedAt: now, UpdatedAt: now,
			}, nil
		},
		func(tx groupbuy.OrderTx, gb *groupbuy.GroupBuy, specs map[string]*groupbuy.LockedSpec, o *groupbuy.Order, isNew bool) (*groupbuy.OrderWrite, error) {
			if o.User.Deleted() {
				return nil, ErrUnauthorized
			}
			if err := checkNewOrderHasItems(isNew, wants); err != nil {
				return nil, err
			}
			if gb.NoticeText != "" && o.NoticeAgreedAt == nil {
				if !in.NoticeAgreed {
					return nil, domainerr.WithReason(ErrInvalidArgument, domainerr.ReasonNoticeRequired, "請先閱讀並同意注意事項")
				}
				o.NoticeAgreedAt = &now
			}
			if in.Pickup != nil && gb.PickupTiming == groupbuy.PickupTimingAtArrival {
				return nil, fmt.Errorf("%w: 這個團購在貨到國內後才選取貨方式", ErrInvalidArgument)
			}
			if gb.PickupTiming == groupbuy.PickupTimingAtOrder && o.PickupType == groupbuy.PickupTypeUnspecified && in.Pickup == nil {
				return nil, domainerr.WithReason(ErrInvalidArgument, domainerr.ReasonPickupRequired, "請選擇取貨方式")
			}

			if err := openBundles(tx, gb, specs, o, openings, named, now); err != nil {
				return nil, err
			}
			w, remaining, _, err := applyWants(tx, gb, specs, o, wants, now, true)
			if err != nil {
				return nil, err
			}

			o.ContactPlatform, o.ContactHandle, o.Note = contact.Platform, contact.Handle, contact.Note
			if in.Pickup != nil {
				if o.HasDeliveredItem() {
					return nil, fmt.Errorf("%w: 已有商品發送完成，不能再改取貨方式", ErrFailedPrecondition)
				}
				if err := gb.ApplyPickup(o, *in.Pickup); err != nil {
					return nil, err
				}
			}
			o.UpdatedAt = now

			// BD-22: an owner's order stays, empty or not.
			if len(wants) > 0 && remaining == 0 && len(o.OwnedBundles) == 0 {
				if err := gb.CancelBlocker(o, now); err != nil {
					return nil, err
				}
				cancelled = true
				return &groupbuy.OrderWrite{Delete: true}, nil
			}
			return w, nil
		})
	if err != nil {
		return nil, false, err
	}
	if cancelled {
		return nil, true, nil
	}
	v, err := s.orderView(gb, stored)
	return v, false, err
}

// checkWants validates a request's wants (A-3: no spec twice in one bundle,
// no negative quantity, none above the line limit, OR-20) and returns their
// spec IDs, each once, and the wants, both by spec ID; the error, if any, is
// reported after the group buy checks.
func checkWants(items []DesiredQuantity) (specIDs []string, wants []DesiredQuantity, err error) {
	specIDs = make([]string, 0, len(items))
	wants = slices.Clone(items)
	seen := make(map[[2]string]bool, len(items))
	for i := range wants {
		w := &wants[i]
		w.BundleID = strings.ToLower(w.BundleID)
		key := [2]string{w.SpecID, w.BundleID}
		if seen[key] {
			what := "同一個規格出現兩次"
			if w.BundleID != "" {
				what = "同一套的同一個子項目出現兩次"
			}
			err = fmt.Errorf("%w: %s", ErrInvalidArgument, what)
			break
		}
		seen[key] = true
		if w.Quantity < 0 {
			err = fmt.Errorf("%w: 數量不能小於 0", ErrInvalidArgument)
			break
		}
		if err = groupbuy.CheckLineQuantity(w.Quantity); err != nil {
			if w.BundleID != "" {
				err = fmt.Errorf("%w: 一個子項目最多 100,000 個", ErrInvalidArgument)
			}
			break
		}
		specIDs = append(specIDs, w.SpecID)
	}
	slices.Sort(specIDs)
	specIDs = slices.Compact(specIDs)
	slices.SortFunc(wants, func(a, b DesiredQuantity) int {
		return cmp.Or(cmp.Compare(a.SpecID, b.SpecID), cmp.Compare(a.BundleID, b.BundleID))
	})
	return specIDs, wants, err
}

// checkNewOrderHasItems rejects creating an order with nothing in it (A-3).
func checkNewOrderHasItems(isNew bool, wants []DesiredQuantity) error {
	if isNew && !slices.ContainsFunc(wants, func(w DesiredQuantity) bool { return w.Quantity > 0 }) {
		return fmt.Errorf("%w: 請至少選一項商品", ErrInvalidArgument)
	}
	return nil
}

// applyWants turns the wants into changes of o's items (A-3, shared by
// SaveMyOrder and AdjustOrder), with the specs locked: never below the
// quantity no longer unordered (OR-06, AJ-04); more adds a new unordered
// item within the cap (A-4) and, when enforcePerPerson (the member saving),
// the per-person limit (OR-08), and never more of a proposed product (PX-16); less takes from the latest unordered items first. It
// returns the write (with o as the order), how many items o keeps, and the
// specs whose wanted quantity is over the per-person limit (AJ-02), in
// wants' order.
func applyWants(tx groupbuy.OrderTx, gb *groupbuy.GroupBuy, specs map[string]*groupbuy.LockedSpec, o *groupbuy.Order,
	wants []DesiredQuantity, now time.Time, enforcePerPerson bool,
) (*groupbuy.OrderWrite, int, []string, error) {
	w := &groupbuy.OrderWrite{Order: o}
	remaining := len(o.Items)
	var overLimit []string
	perPerson := claimedAfter(o, wants)
	changed := map[string]bool{} // the bundles whose claims of o's change
	for _, want := range wants {
		spec := specs[want.SpecID]
		// BD-15: a piece is claimed in one opened bundle, and only a piece.
		if isPiece := spec.BundleQuantity != nil; isPiece != (want.BundleID != "") {
			msg := "這個規格不是套組的子項目，不能指定哪一套"
			if isPiece {
				msg = "套組的子項目要指明哪一套才能認領"
			}
			return nil, 0, nil, domainerr.WithDetail(ErrInvalidArgument, domainerr.Detail{SpecID: spec.ID}, msg)
		}
		var bundle *groupbuy.Bundle
		if want.BundleID != "" {
			// Only the bundles of the spec's own product: another's looks
			// like one that does not exist (BD-46).
			if p := gb.ProductByID(spec.ProductID); p != nil {
				bundle = p.Bundle(want.BundleID)
			}
			if bundle == nil {
				return nil, 0, nil, ErrNotFound
			}
		}
		mine := claimLines(o, spec.ID, want.BundleID)
		cur, locked := 0, 0
		for _, it := range mine {
			cur += it.Quantity
			if it.Status != groupbuy.OrderItemStatusUnordered {
				locked += it.Quantity
			}
		}
		if bundle != nil {
			if want.Quantity == cur {
				continue // nothing changes, whatever state the bundle is in
			}
			if err := checkClaimChange(gb, bundle, now, enforcePerPerson); err != nil {
				return nil, 0, nil, err
			}
			changed[bundle.ID] = true
		}
		if want.Quantity < locked {
			return nil, 0, nil, domainerr.WithDetail(ErrFailedPrecondition,
				domainerr.Detail{Reason: domainerr.ReasonBelowLocked, SpecID: spec.ID},
				fmt.Sprintf("已經下單完成 %d 個，數量不能少於 %d", locked, locked))
		}
		total := want.Quantity
		if bundle != nil {
			total = perPerson[spec.ID] // BD-17: across the bundles
		}
		overPerPerson := spec.PerPersonLimit != nil && total > *spec.PerPersonLimit
		if overPerPerson && !slices.Contains(overLimit, spec.ID) {
			overLimit = append(overLimit, spec.ID)
		}
		switch delta := want.Quantity - cur; {
		case delta > 0:
			// PX-16: what was accepted is what the member asked for; more of
			// it is a new proposal. A manager may still add.
			if enforcePerPerson && spec.Proposed {
				return nil, 0, nil, domainerr.WithDetail(ErrFailedPrecondition,
					domainerr.Detail{SpecID: spec.ID}, "提出的商品不能自己加量，要加請再提一筆")
			}
			if enforcePerPerson && overPerPerson {
				return nil, 0, nil, domainerr.WithDetail(ErrResourceExhausted,
					domainerr.Detail{Reason: domainerr.ReasonPerPersonLimit, SpecID: spec.ID},
					fmt.Sprintf("每人最多 %d 個", *spec.PerPersonLimit))
			}
			if bundle != nil {
				if left := max(*spec.BundleQuantity-bundle.Claimed[spec.ID], 0); delta > left {
					return nil, 0, nil, domainerr.WithDetail(ErrResourceExhausted,
						domainerr.Detail{Reason: domainerr.ReasonQuantityExceeded, SpecID: spec.ID, BundleID: bundle.ID, Remaining: left},
						fmt.Sprintf("這一套數量不足，只剩 %d 個", left))
				}
			}
			if spec.MaxQuantity != nil {
				used, err := tx.UsedQuantity(spec.ID)
				if err != nil {
					return nil, 0, nil, err
				}
				if used+delta > *spec.MaxQuantity {
					left := max(*spec.MaxQuantity-used, 0)
					return nil, 0, nil, domainerr.WithDetail(ErrResourceExhausted,
						domainerr.Detail{Reason: domainerr.ReasonQuantityExceeded, SpecID: spec.ID, Remaining: left},
						fmt.Sprintf("數量不足，只剩 %d 個", left))
				}
			}
			item := &groupbuy.OrderItem{
				ID: uuid.NewString(), OrderID: o.ID, ProductID: spec.ProductID, SpecID: spec.ID,
				Quantity: delta, Status: groupbuy.OrderItemStatusUnordered, OrderedAt: now,
				BundleID: want.BundleID,
			}
			if gb.PricingMode != groupbuy.PricingModeWholeOrder {
				// The locked row, not gb.Products, which may be stale.
				price := groupbuy.PriceFor(o.VIP, spec.PriceFinal, spec.VIPPriceFinal)
				item.UnitPrice = &price
				item.UnitFee = spec.ProxyFeeFinal
				if o.VIP && spec.VIPProxyFeeFinal != nil {
					item.UnitFee = *spec.VIPProxyFeeFinal
				}
			}
			w.Insert = append(w.Insert, item)
			remaining++
		case delta < 0:
			for _, ch := range groupbuy.PlanReduction(mine, -delta) {
				w.Changes = append(w.Changes, ch)
				if ch.Quantity == 0 {
					remaining--
				}
			}
		}
	}
	if err := checkOwnersKeepAPiece(o, wants, changed); err != nil {
		return nil, 0, nil, err
	}
	if err := gb.CheckOrderGoods(o, w); err != nil {
		return nil, 0, nil, err
	}
	return w, remaining, overLimit, nil
}

// claimLines are o's live lines of the spec that a want speaks of: in the
// bundle, without what fell to its owner, or all of an ordinary spec's.
func claimLines(o *groupbuy.Order, specID, bundleID string) []*groupbuy.OrderItem {
	lines := o.LiveItems(specID)
	if bundleID == "" {
		return lines
	}
	return slices.DeleteFunc(lines, func(it *groupbuy.OrderItem) bool {
		return it.BundleID != bundleID || it.BundleFallback
	})
}

// claimedAfter is how many of each piece o will have claimed, over every
// bundle, when the wants are applied (BD-17).
func claimedAfter(o *groupbuy.Order, wants []DesiredQuantity) map[string]int {
	out := map[string]int{}
	named := map[[2]string]bool{}
	for _, w := range wants {
		if w.BundleID != "" {
			named[[2]string{w.SpecID, w.BundleID}] = true
			out[w.SpecID] += w.Quantity
		}
	}
	for _, it := range o.Items {
		if it.BundleID != "" && !it.BundleFallback && it.Status != groupbuy.OrderItemStatusFailed &&
			!named[[2]string{it.SpecID, it.BundleID}] {
			out[it.SpecID] += it.Quantity
		}
	}
	return out
}

// checkClaimChange says whether claims in the bundle may still change (BD-18,
// BD-40). A member's own save has already checked that the group buy is open.
func checkClaimChange(gb *groupbuy.GroupBuy, b *groupbuy.Bundle, now time.Time, member bool) error {
	switch {
	case b.FailedAt != nil:
		return domainerr.WithDetail(ErrFailedPrecondition, domainerr.Detail{BundleID: b.ID}, "這一套已經失敗")
	case b.SettledAt != nil:
		return domainerr.WithDetail(ErrFailedPrecondition,
			domainerr.Detail{Reason: domainerr.ReasonBundleSettled, BundleID: b.ID}, "這一套已經結算，認領不能再改")
	case !member && gb.EffectiveStatus(now) != groupbuy.GroupBuyStatusActive:
		return domainerr.WithReason(ErrFailedPrecondition, domainerr.ReasonNotOpen, "團購沒有開放，套組的認領不能改")
	}
	return nil
}

// checkOwnersKeepAPiece refuses leaving a bundle that o's member opened
// themselves without any claim of theirs (BD-20).
func checkOwnersKeepAPiece(o *groupbuy.Order, wants []DesiredQuantity, changed map[string]bool) error {
	for _, b := range o.OwnedBundles {
		if !b.SelfOpened || !changed[b.ID] {
			continue
		}
		kept, named := 0, map[string]bool{}
		for _, w := range wants {
			if w.BundleID == b.ID {
				kept += w.Quantity
				named[w.SpecID] = true
			}
		}
		for _, it := range o.Items {
			if it.BundleID == b.ID && !it.BundleFallback && it.Status != groupbuy.OrderItemStatusFailed && !named[it.SpecID] {
				kept += it.Quantity
			}
		}
		if kept == 0 {
			return domainerr.WithDetail(ErrFailedPrecondition,
				domainerr.Detail{Reason: domainerr.ReasonBundleOwner, BundleID: b.ID},
				fmt.Sprintf("第 %d 套是你開的，至少要認領 1 個；不想開了請取消那一套", b.Number))
		}
	}
	return nil
}

// UpdateMyPickupInput is an UpdateMyPickup request. Pickup nil leaves the
// pickup unchanged; ExternalDone reports that the store's system is filled in.
type UpdateMyPickupInput struct {
	OrderID      string
	Pickup       *PickupInput
	ExternalDone bool
}

// UpdateMyPickup sets or changes the pickup of the caller's order, or
// reports that the convenience-store system is filled in (A-3b, PK-04..06).
// An archived group buy refuses both; otherwise neither the status nor
// whether goods arrived matters. Another user's order is NotFound (AZ-01).
func (s *GroupBuyService) UpdateMyPickup(ctx context.Context, in UpdateMyPickupInput) (*OrderView, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	if in.Pickup == nil && !in.ExternalDone {
		return nil, fmt.Errorf("%w: 請選擇取貨方式或回報已填好", ErrInvalidArgument)
	}
	now := s.now()
	o, gb, err := s.repo.UpdateOrderPickup(ctx, in.OrderID, func(gb *groupbuy.GroupBuy, o *groupbuy.Order) (groupbuy.OrderNotices, error) {
		if o.UserID != c.id {
			return nil, ErrNotFound
		}
		if o.User.Deleted() {
			return nil, ErrUnauthorized
		}
		if gb.Status == groupbuy.GroupBuyStatusArchived {
			return nil, failed("團購已封存，不能再改取貨方式")
		}
		if in.Pickup != nil {
			if o.HasDeliveredItem() {
				return nil, fmt.Errorf("%w: 已有商品發送完成，不能再改取貨方式", ErrFailedPrecondition)
			}
			if err := gb.ApplyPickup(o, *in.Pickup); err != nil {
				return nil, err
			}
			if o.PickupType != groupbuy.PickupTypeStore {
				o.PickupExternalDoneAt = nil // only a store pickup has a store system to fill in
			}
		}
		if in.ExternalDone {
			if gb.StoreLink(o) == "" {
				return nil, fmt.Errorf("%w: 這張訂單還沒有可以填寫的超商連結", ErrFailedPrecondition)
			}
			o.PickupExternalDoneAt = &now
		}
		o.UpdatedAt = now
		return nil, nil
	})
	if err != nil {
		return nil, err
	}
	return s.orderView(gb, o)
}

// GetMyGroupBuyOrder returns the caller's order in the group buy, or nil
// when there is none. The group buy must be visible to the caller, except
// that the owner of an order always sees it (OR-14; e.g. after archiving).
func (s *GroupBuyService) GetMyGroupBuyOrder(ctx context.Context, groupBuyID string) (*OrderView, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	o, gb, err := s.repo.GetUserOrder(ctx, groupBuyID, c.id)
	if err != nil {
		return nil, err
	}
	if o == nil {
		if !c.visible(gb) {
			return nil, ErrNotFound
		}
		return nil, nil
	}
	return s.orderView(gb, o)
}

// myOrderViews loads every order of the caller with its group buy, newest
// first, then by ID.
func (s *GroupBuyService) myOrderViews(ctx context.Context) ([]*OrderView, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	orders, gbs, err := s.repo.ListUserOrders(ctx, c.id)
	if err != nil {
		return nil, err
	}
	views := make([]*OrderView, 0, len(orders))
	for _, o := range orders {
		v, err := s.orderView(gbs[o.GroupBuyID], o)
		if err != nil {
			return nil, err
		}
		views = append(views, v)
	}
	return views, nil
}

// GetMyOrders lists the caller's orders: those with something to do
// (A-15's GetMyTodos conditions) first, then newest first, then by ID.
func (s *GroupBuyService) GetMyOrders(ctx context.Context, limit, offset int) ([]*OrderView, int, error) {
	limit, offset = pageBounds(limit, offset)
	views, err := s.myOrderViews(ctx)
	if err != nil {
		return nil, 0, err
	}
	type entry struct {
		view   *OrderView
		action bool
	}
	entries := make([]entry, 0, len(views))
	for _, v := range views {
		entries = append(entries, entry{view: v, action: v.GroupBuy.NeedsAction(v.Order, v.Amounts)})
	}
	slices.SortStableFunc(entries, func(a, b entry) int {
		if a.action != b.action {
			if a.action {
				return -1
			}
			return 1
		}
		if c := b.view.Order.CreatedAt.Compare(a.view.Order.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.view.Order.ID, b.view.Order.ID)
	})
	total := len(entries)
	start := min(offset, total)
	end := min(start+limit, total)
	out := make([]*OrderView, 0, end-start)
	for _, e := range entries[start:end] {
		out = append(out, e.view)
	}
	return out, total, nil
}
