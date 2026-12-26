package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/domain/money"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// GroupBuyService manages the group buy lifecycle.
type GroupBuyService struct {
	repo   groupbuy.Repository
	now    func() time.Time
	images image.Store // nil: uploads disabled
	mailOn bool        // whether writes record mail notifications
	// discordOn is whether the channel feature is switched on (NT-31).
	discordOn bool
	// tester posts test messages (NT-32).
	tester ChannelTester
}

// WithDiscord switches the channel messages on (NT-31). tester is what
// a test send goes through (NT-32); without one a test send is refused as with
// channels off.
func WithDiscord(tester ...ChannelTester) GroupBuyOption {
	return func(s *GroupBuyService) {
		s.discordOn = true
		for _, t := range tester {
			s.tester = t
		}
	}
}

// WithMail records mail notifications with the group buy's writes (A-20).
func WithMail() GroupBuyOption {
	return func(s *GroupBuyService) { s.mailOn = true }
}

// NewGroupBuyService creates a GroupBuyService backed by the repository;
// now is the clock (algorithms.md: never time.Now directly).
func NewGroupBuyService(repo groupbuy.Repository, now func() time.Time, opts ...GroupBuyOption) *GroupBuyService {
	s := &GroupBuyService{repo: repo, now: now}
	for _, o := range opts {
		o(s)
	}
	return s
}

// GroupBuyView is a group buy as one caller may see it: settings already
// redacted for the caller (A-1b), with the fields computed for the caller.
type GroupBuyView struct {
	// MailEnabled, only when CanManage: the site sends mail (NT-19).
	MailEnabled bool
	// DiscordEnabled, only when CanManage and not in a list: the site posts to Discord
	// channels (NT-25).
	DiscordEnabled  bool
	GroupBuy        *groupbuy.GroupBuy
	EffectiveStatus groupbuy.GroupBuyStatus
	CanManage       bool
	IsCreator       bool
	// ViewerIsVIP: the caller is on the VIP list and a VIP rate is set
	// (VP-08); only GetGroupBuy says so.
	ViewerIsVIP bool
	// ViewerID is the caller, empty for a guest: whose proposed products
	// they may see (PX-18).
	ViewerID string
	// Only when CanManage: the invites (A-1b) and the number of orders.
	Invites    []*groupbuy.ManagerInvite
	OrderCount int
}

// ManagedGroupBuyView is a row of "the group buys I run".
type ManagedGroupBuyView struct {
	GroupBuyView
	ItemQuantity        int
	PendingPaymentCount int // pending payment records over its orders
	// PendingProposalCount counts the proposals waiting for review (PX-36).
	PendingProposalCount int
	// DeliverableOrderCount: orders with an item in arrived_domestic.
	DeliverableOrderCount int
}

// Page sizes: 0 means the default; larger requests are capped (common.proto Page).
const (
	defaultPageLimit = 50
	maxPageLimit     = 200
)

func pageBounds(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = defaultPageLimit
	}
	if limit > maxPageLimit {
		limit = maxPageLimit
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

// caller is the optional identity of a public RPC's caller.
type caller struct {
	id   string
	role user.Role
	ok   bool
}

func callerOf(ctx context.Context) caller {
	id, ok := auth.FromContext(ctx)
	return caller{id: id.UserID, role: id.Role, ok: ok}
}

func (s *GroupBuyService) view(gb *groupbuy.GroupBuy, c caller, access groupbuy.Access) *GroupBuyView {
	return s.viewAs(gb, c, access, false)
}

// viewAs is view for a caller who may be a VIP of gb (VP-08); viewerIsVIP is
// whether they are on the list and a VIP rate is set.
func (s *GroupBuyService) viewAs(gb *groupbuy.GroupBuy, c caller, access groupbuy.Access, viewerIsVIP bool) *GroupBuyView {
	v := &GroupBuyView{
		EffectiveStatus: gb.EffectiveStatus(s.now()),
		CanManage:       c.canManage(gb),
		IsCreator:       c.isCreator(gb),
		ViewerIsVIP:     viewerIsVIP,
		ViewerID:        c.id,
	}
	gb.Redact(access, viewerIsVIP)
	v.MailEnabled = s.mailOn && v.CanManage
	v.DiscordEnabled = s.discordOn && v.CanManage && access == groupbuy.AccessManage
	if !v.DiscordEnabled {
		gb.DiscordSet, gb.DiscordFailed = false, false
	}
	if !v.CanManage {
		gb.UnpaidRemindedAt = nil
	}
	v.GroupBuy = gb
	return v
}

// CreateGroupBuy creates a draft group buy (GB-01: organizers and sysadmins).
// Enum settings left unspecified take the table defaults.
func (s *GroupBuyService) CreateGroupBuy(ctx context.Context, in GroupBuySettingsInput) (*GroupBuyView, error) {
	userID, role, err := requireRole(ctx, user.RoleOrganizer)
	if err != nil {
		return nil, err
	}
	settings, err := parseSettings(in, true)
	if err != nil {
		return nil, err
	}
	imgs, err := s.checkImages(ctx, userID, role, []imageKeyUse{{in.CoverImageKey, image.PurposeCover}})
	if err != nil {
		return nil, err
	}
	if err := imgs.check("cover_image_key", image.PurposeCover, in.CoverImageKey, ""); err != nil {
		return nil, err
	}

	now := s.now()
	gb := &groupbuy.GroupBuy{
		ID:        uuid.New().String(),
		CreatorID: userID,
		Status:    groupbuy.GroupBuyStatusDraft,
		CreatedAt: now,
		UpdatedAt: now,
	}
	settings.applyTo(gb, nil)
	if err := s.repo.Create(ctx, gb); err != nil {
		return nil, err
	}
	created, err := s.repo.GetByID(ctx, gb.ID)
	if err != nil {
		return nil, err
	}
	return s.view(created, caller{id: userID, role: role, ok: true}, groupbuy.AccessManage), nil
}

// GetGroupBuy returns a group buy as the caller may see it: drafts
// only to their managers, archived ones also to those with an order (GB-05,
// GB-06; others get NotFound), private settings redacted (GB-19). One only
// signed-in people can see (GB-25) answers a guest Unauthenticated, after those
// checks.
func (s *GroupBuyService) GetGroupBuy(ctx context.Context, id string) (*GroupBuyView, error) {
	gb, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	c := callerOf(ctx)
	access := groupbuy.AccessPublic
	switch {
	case c.canManage(gb):
		access = groupbuy.AccessManage
	case c.ok:
		ordered, err := s.repo.HasOrder(ctx, gb.ID, c.id)
		if err != nil {
			return nil, err
		}
		if ordered {
			access = groupbuy.AccessOrdered
		}
	}
	if !c.readable(gb, access == groupbuy.AccessOrdered) {
		return nil, ErrNotFound
	}
	// GB-25, after GB-05 and GB-06: only a guest who could read it as a
	// member is told to sign in, so a draft or archived one stays NotFound.
	if !gb.Visibility.ReadableBy(c.ok) {
		return nil, ErrUnauthorized
	}

	viewerIsVIP := false
	if c.ok && gb.VIPExchangeRate != nil {
		if viewerIsVIP, err = s.repo.IsVip(ctx, gb.ID, c.id); err != nil {
			return nil, err
		}
	}
	v := s.viewAs(gb, c, access, viewerIsVIP)
	if access == groupbuy.AccessManage {
		if v.Invites, err = s.repo.ListInvites(ctx, gb.ID, s.now()); err != nil {
			return nil, err
		}
		if v.OrderCount, err = s.repo.CountOrders(ctx, gb.ID); err != nil {
			return nil, err
		}
	}
	return v, nil
}

// ListGroupBuys lists the effectively open and closed group buys in the
// order of A-15, always without private settings.
func (s *GroupBuyService) ListGroupBuys(ctx context.Context, limit, offset int) ([]*GroupBuyView, int, error) {
	limit, offset = pageBounds(limit, offset)
	gbs, total, err := s.repo.ListPublic(ctx, s.now(), limit, offset)
	if err != nil {
		return nil, 0, err
	}
	c := callerOf(ctx)
	views := make([]*GroupBuyView, 0, len(gbs))
	for _, gb := range gbs {
		views = append(views, s.view(gb, c, groupbuy.AccessList))
	}
	return views, total, nil
}

// ListManagerGroupBuys lists the group buys the caller created or manages,
// newest first; archived ones only when asked.
func (s *GroupBuyService) ListManagerGroupBuys(ctx context.Context, includeArchived bool, limit, offset int) ([]*ManagedGroupBuyView, int, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, 0, err
	}
	limit, offset = pageBounds(limit, offset)
	rows, total, err := s.repo.ListManaged(ctx, userID, includeArchived, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	c := caller{id: userID, role: role, ok: true}
	views := make([]*ManagedGroupBuyView, 0, len(rows))
	for _, row := range rows {
		v := s.view(row.GroupBuy, c, groupbuy.AccessManageList)
		v.OrderCount = row.OrderCount
		views = append(views, &ManagedGroupBuyView{GroupBuyView: *v, ItemQuantity: row.ItemQuantity, PendingPaymentCount: row.PendingPaymentCount, DeliverableOrderCount: row.DeliverableOrderCount,
			PendingProposalCount: row.PendingProposalCount})
	}
	return views, total, nil
}

// ListAllGroupBuys lists every group buy for a sysadmin, newest first,
// filtered by title when query is not empty, with their order counts (SA-02).
func (s *GroupBuyService) ListAllGroupBuys(ctx context.Context, query string, limit, offset int) ([]*GroupBuyView, int, error) {
	userID, role, err := requireRole(ctx, user.RoleSysAdmin)
	if err != nil {
		return nil, 0, err
	}
	limit, offset = pageBounds(limit, offset)
	gbs, total, err := s.repo.ListAll(ctx, strings.TrimSpace(query), limit, offset)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]string, 0, len(gbs))
	for _, gb := range gbs {
		ids = append(ids, gb.ID)
	}
	orders, err := s.repo.CountOrdersOf(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	c := caller{id: userID, role: role, ok: true}
	views := make([]*GroupBuyView, 0, len(gbs))
	for _, gb := range gbs {
		v := s.view(gb, c, groupbuy.AccessManageList)
		v.OrderCount = orders[gb.ID]
		views = append(views, v)
	}
	return views, total, nil
}

// UpdateGroupBuy replaces all settings of a group buy. With the group buy row
// locked it checks, in this order (A-1): archived, GB-18, GB-17, VP-09, PR-12,
// GB-20, GB-21; the first failure rejects the whole change. A new quoted rate or
// rounding reprices the products that do not override it (PR-04); a new
// payment timing records when it changed (GB-14). It returns the group buy
// and the products whose final price changed.
func (s *GroupBuyService) UpdateGroupBuy(ctx context.Context, id string, in GroupBuySettingsInput) (*GroupBuyView, []*groupbuy.Product, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, nil, err
	}
	settings, err := parseSettings(in, false)
	if err != nil {
		return nil, nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	imgs, err := s.checkImages(ctx, userID, role, []imageKeyUse{{settings.coverImageKey, image.PurposeCover}})
	if err != nil {
		return nil, nil, err
	}

	var repriced []*groupbuy.Product
	updated, err := s.repo.UpdateSettings(ctx, id, func(tx groupbuy.SettingsTx, gb *groupbuy.GroupBuy) (*groupbuy.GroupBuy, error) {
		if !c.visible(gb) {
			return nil, ErrNotFound
		}
		if !c.canManage(gb) {
			return nil, ErrPermissionDenied
		}
		now := s.now()
		if gb.Status == groupbuy.GroupBuyStatusArchived {
			return nil, failed("團購已封存，請先還原成已截止")
		}
		// GB-18: a new deadline must not quietly reopen a group buy that is
		// closed only because its deadline passed.
		if gb.Status == groupbuy.GroupBuyStatusActive && gb.EffectiveStatus(now) == groupbuy.GroupBuyStatusEnded &&
			(settings.deadline == nil || settings.deadline.After(now)) {
			return nil, failed("這個截止時間會讓團購重新開放；要重新開放請用改狀態")
		}
		if err := imgs.check("cover_image_key", image.PurposeCover, settings.coverImageKey, gb.CoverImageKey); err != nil {
			return nil, err
		}
		// GB-17: pricing mode and source currency are fixed once any order item exists.
		if settings.pricingMode != gb.PricingMode || settings.sourceCurrency != gb.SourceCurrency {
			has, err := tx.HasOrderItems()
			if err != nil {
				return nil, err
			}
			if has {
				return nil, failed("團購已經有人下單，計價方式與來源幣別不能再改")
			}
			// BD-06: a bundle counts even while nobody holds a piece of it.
			if has, err = tx.HasBundles(); err != nil {
				return nil, err
			}
			if has {
				return nil, failed("團購開過套組，計價方式與來源幣別不能再改")
			}
			// PX-34: a waiting proposal quotes a price in this currency.
			if has, err = tx.HasPendingProposals(); err != nil {
				return nil, err
			}
			if has {
				return nil, failed("團購有待審核的提出，計價方式與來源幣別不能改")
			}
		}
		// VP-09: the stored VIP rate is kept, and was quoted for this currency.
		// After GB-17: clearing the rate is no help once someone has ordered.
		if settings.sourceCurrency != gb.SourceCurrency && gb.VIPExchangeRate != nil {
			return nil, failed("請先清掉 VIP 匯率")
		}
		// PR-12: no switch to whole-order pricing while products override.
		if settings.pricingMode == groupbuy.PricingModeWholeOrder && gb.PricingMode != groupbuy.PricingModeWholeOrder {
			var names []string
			for _, p := range gb.Products {
				if p.Overrides() {
					names = append(names, p.Name)
				}
			}
			if len(names) > 0 {
				return nil, failed("這些商品有自己的匯率或進位，請先到商品頁清掉：" + listNames(names, 10))
			}
		}
		// GB-20: a pickup type that orders chose cannot be removed.
		var inUse []string
		for _, old := range gb.PickupOptions {
			if settings.hasPickup(old.Type) {
				continue
			}
			n, err := tx.CountOrdersWithPickup(old.Type)
			if err != nil {
				return nil, err
			}
			if n > 0 {
				inUse = append(inUse, fmt.Sprintf("有 %d 張訂單選了%s，不能拿掉", n, old.Type.Label()))
			}
		}
		if len(inUse) > 0 {
			return nil, failed(strings.Join(inUse, "；"))
		}
		// GB-21: once opened, at least one pickup option and one payment method stay.
		if gb.Status != groupbuy.GroupBuyStatusDraft &&
			(len(settings.pickupOptions) == 0 || (!settings.cashEnabled && !settings.transferEnabled)) {
			return nil, failed("團購已經開放過，取貨方式與付款方式都至少要留一種")
		}

		before := make(map[string][]int64, len(gb.Products))
		for _, p := range gb.Products {
			before[p.ID] = prices(p)
		}
		if settings.paymentTiming != gb.PaymentTiming {
			gb.PaymentTimingChangedAt = &now
		}
		// Which store orders have no link yet, before the settings change gb.
		var unlinked []*groupbuy.Order
		if s.mailOn {
			orders, err := tx.StoreOrders()
			if err != nil {
				return nil, err
			}
			for _, o := range orders {
				if gb.StoreLink(o) == "" {
					unlinked = append(unlinked, o)
				}
			}
		}
		oldDeadline := gb.Deadline
		settings.applyTo(gb, gb.PickupOptions)
		gb.UpdatedAt = now
		// BD-34: GB-18 let this pass by our clock, but another may have
		// settled at the old deadline. What fell at a deadline that stays
		// is left as it is.
		if !sameDeadline(oldDeadline, gb.Deadline) && gb.EffectiveStatus(now) == groupbuy.GroupBuyStatusActive {
			tx.TakeBackFallen()
		}
		for _, o := range unlinked {
			if gb.StoreLink(o) != "" {
				tx.Notify(notices(notify.KindStoreLink, c.id, o.ID, o.ID, now, o.UserID))
			}
		}
		gb.RecomputePrices()
		for _, p := range gb.Products {
			if errs := priceLimitErrors(p); len(errs) > 0 {
				return nil, invalid("商品「%s」%s", p.Name, errs[0].Message)
			}
		}
		// A-9, CO-06: a cost is in TWD or the source currency, and stays
		// within the limit at the new rates.
		costs, err := tx.Costs()
		if err != nil {
			return nil, err
		}
		for _, c := range costs {
			if c.Currency != "TWD" && c.Currency != gb.SourceCurrency {
				return nil, failed(fmt.Sprintf("費用「%s」是以 %s 記的，來源幣別不能改；請先修改或刪除這筆費用", c.Name, c.Currency))
			}
			if err := money.CheckAmount(fmt.Sprintf("費用「%s」換成台幣後", c.Name), gb.CostTWD(c)); err != nil {
				return nil, err
			}
		}
		for _, p := range gb.Products {
			if !slices.Equal(prices(p), before[p.ID]) {
				repriced = append(repriced, p)
			}
		}
		return gb, nil
	})
	if err != nil {
		return nil, nil, err
	}
	return s.view(updated, c, groupbuy.AccessManage), repriced, nil
}

func failed(msg string) error {
	return fmt.Errorf("%w: %s", ErrFailedPrecondition, msg)
}

// listNames joins names with 、, at most max of them, then 「等 N 項」.
func listNames(names []string, max int) string {
	if len(names) <= max {
		return strings.Join(names, "、")
	}
	return strings.Join(names[:max], "、") + fmt.Sprintf(" 等 %d 項", len(names))
}

// prices is a product's TWD price followed by its specs' prices and proxy fees,
// the VIP ones included (-1 where there is none), so a change to any of them
// counts as the product being repriced (PR-04, PR-13, VP-02, PX-25).
func prices(p *groupbuy.Product) []int64 {
	vip := func(v *int64) int64 {
		if v == nil {
			return -1
		}
		return *v
	}
	out := []int64{p.PriceFinal, vip(p.VIPPriceFinal)}
	for _, s := range p.Specs {
		out = append(out, s.PriceFinal, vip(s.VIPPriceFinal), s.ProxyFeeFinal, vip(s.VIPProxyFeeFinal))
	}
	return out
}

// sameDeadline compares two deadlines to the microsecond the database keeps.
func sameDeadline(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Truncate(time.Microsecond).Equal(b.Truncate(time.Microsecond))
}
