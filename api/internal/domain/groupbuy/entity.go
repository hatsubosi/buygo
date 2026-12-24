package groupbuy

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/organizer"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/domain/visibility"
)

// GroupBuyStatus is the lifecycle status shared with events.
type GroupBuyStatus = lifecycle.Status

// The stored status. The proto calls them draft, open, closed, archived.
const (
	GroupBuyStatusUnspecified = lifecycle.Unspecified
	GroupBuyStatusDraft       = lifecycle.Draft
	GroupBuyStatusActive      = lifecycle.Open   // open
	GroupBuyStatusEnded       = lifecycle.Closed // closed
	GroupBuyStatusArchived    = lifecycle.Archived
)

// PricingMode says how order amounts are converted (PR-11).
type PricingMode int

const (
	PricingModeUnspecified PricingMode = 0
	PricingModePerItem     PricingMode = 1
	PricingModeWholeOrder  PricingMode = 2
)

// PickupType is one of the three ways to receive goods.
type PickupType int

const (
	PickupTypeUnspecified PickupType = 0
	PickupTypeSelf        PickupType = 1
	PickupTypeHome        PickupType = 2
	PickupTypeStore       PickupType = 3
)

// Label is the word members see for the pickup type (GLOSSARY.md).
func (t PickupType) Label() string {
	switch t {
	case PickupTypeSelf:
		return "自取"
	case PickupTypeHome:
		return "宅配"
	case PickupTypeStore:
		return "店到店"
	}
	return ""
}

// PickupInfoMode says how recipient details are collected.
type PickupInfoMode int

const (
	PickupInfoModeUnspecified  PickupInfoMode = 0
	PickupInfoModeCollect      PickupInfoMode = 1
	PickupInfoModeExternalLink PickupInfoMode = 2
)

// PickupTiming says when members choose how to receive their goods.
type PickupTiming int

const (
	PickupTimingUnspecified PickupTiming = 0
	PickupTimingAtOrder     PickupTiming = 1
	PickupTimingAtArrival   PickupTiming = 2
)

// PaymentTiming says when the organizer collects money.
type PaymentTiming int

const (
	PaymentTimingUnspecified PaymentTiming = 0
	PaymentTimingAtOrder     PaymentTiming = 1
	PaymentTimingAtDelivery  PaymentTiming = 2
)

// PickupOption is one offered way to receive goods; at most one per type.
type PickupOption struct {
	ID          string
	Type        PickupType
	Fee         int64
	InfoMode    PickupInfoMode
	ExternalURL string // the shared link of an external-link store option
	Note        string // empty: none
}

type GroupBuy struct {
	ID         string
	CreatorID  string
	Creator    *user.User
	ManagerIDs []string // the managers besides the creator
	Managers   []*user.User

	Title         string
	Description   string
	CoverImageKey string
	Status        GroupBuyStatus
	Deadline      *time.Time

	SourceCurrency     string
	ExchangeRate       decimal.Decimal  // the quoted rate
	ActualExchangeRate *decimal.Decimal // nil: unknown
	Rounding           *RoundingConfig
	PricingMode        PricingMode
	// VIPExchangeRate is the second quoted rate, for the members on the VIP
	// list (VP-01); nil: none. The list itself is not on the group buy: each
	// order says whether its member is on it (Order.VIP).
	VIPExchangeRate *decimal.Decimal

	NoticeText          string
	ExpectedArrivalText string
	PickupTiming        PickupTiming
	PaymentTiming       PaymentTiming
	// When the payment timing last changed (GB-14); nil if never.
	PaymentTimingChangedAt *time.Time

	CashEnabled          bool
	TransferEnabled      bool
	TransferInstructions string

	// Whether members may propose things to be bought, and how many of one
	// member's proposals may wait for review (PX-01).
	ProposalsOpen        bool
	ProposalPendingLimit int
	// ProxyFee is what proposed products are charged (PX-24).
	ProxyFee ProxyFee

	PickupOptions []*PickupOption
	Products      []*Product
	// How to reach the organizer (GB-23).
	OrganizerContacts organizer.Contacts
	// Who can see it (GB-25); the zero value is read as Everyone.
	Visibility visibility.Visibility
	// When it was archived; nil unless it is (GB-22).
	ArchivedAt *time.Time
	// UnpaidRemindedAt is when 通知還沒付清的人 last told somebody (NT-19);
	// only the people who run it are shown it.
	UnpaidRemindedAt *time.Time
	// DiscordSet and DiscordFailed say whether a channel webhook is set and
	// whether it stopped working (NT-25). No domain object holds the address:
	// a read of the whole row fetches the column too, and it is dropped there.
	DiscordSet    bool
	DiscordFailed bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// EffectiveStatus applies the deadline to the stored status (A-1, GB-03): an
// open group buy whose deadline has passed counts as closed.
func (g *GroupBuy) EffectiveStatus(now time.Time) GroupBuyStatus {
	return lifecycle.Effective(g.Status, g.Deadline, now)
}

// Owner is the creator's user ID.
func (g *GroupBuy) Owner() string { return g.CreatorID }

// Lifecycle is the stored status.
func (g *GroupBuy) Lifecycle() lifecycle.Status { return g.Status }

// PickupOption returns the offered option of the type, or nil.
func (g *GroupBuy) PickupOption(t PickupType) *PickupOption {
	for _, o := range g.PickupOptions {
		if o.Type == t {
			return o
		}
	}
	return nil
}

// Access is what a caller may see of a group buy's settings (A-1b, GB-19).
type Access int

const (
	// AccessList: every list a guest or member reads (ListGroupBuys): the
	// public settings only, and never the organizer contacts.
	AccessList Access = iota
	// AccessPublic: guests and members without an order.
	AccessPublic
	// AccessOrdered: a member who has an order in this group buy.
	AccessOrdered
	// AccessManage: the creator, its managers and sysadmins.
	AccessManage
	// AccessManageList: AccessManage in a list (the managers' own lists, the
	// sysadmin's list of all): everything but the organizer contacts.
	AccessManageList
)

// MaxVips is the size of one group buy's VIP list (VP-07).
const MaxVips = 200

// Redact blanks the settings the access level may not see (A-1b, GB-19):
// the actual exchange rate for everyone but managers; the transfer
// instructions and the shared store links for everyone without an order.
// The managers are cleared for everyone but managers. The organizer contacts
// (GB-23) go to everyone with an order, and to everyone when the creator chose
// so; no list carries them. The VIP rate and every VIP price go only to
// managers and to a caller who is a VIP of this group buy (VP-08).
func (g *GroupBuy) Redact(a Access, viewerIsVIP bool) {
	if a < AccessManage && !viewerIsVIP {
		g.hideVipPrices()
	}
	if a < AccessManage {
		for _, p := range g.Products {
			p.Proposer = nil
		}
	}
	switch a {
	case AccessManage:
		return
	case AccessList, AccessManageList:
		g.OrganizerContacts = organizer.Contacts{}
	default:
		g.OrganizerContacts = g.OrganizerContacts.Redacted(a >= AccessOrdered)
	}
	if a >= AccessManage {
		return
	}
	g.ActualExchangeRate = nil
	g.ManagerIDs = nil
	g.Managers = nil
	if a >= AccessOrdered {
		return
	}
	g.TransferInstructions = ""
	for _, o := range g.PickupOptions {
		o.ExternalURL = ""
	}
}

// ListedProducts are the products everyone who can read the group buy sees
// (PX-18). Products holds the proposed ones too: amounts need their prices.
func (g *GroupBuy) ListedProducts() []*Product {
	var out []*Product
	for _, p := range g.Products {
		if p.ProposedBy == "" {
			out = append(out, p)
		}
	}
	return out
}

// ProposedProducts are the proposed products the viewer may see (PX-18): all
// of them when they run the group buy, else their own.
func (g *GroupBuy) ProposedProducts(viewerID string, manages bool) []*Product {
	var out []*Product
	for _, p := range g.Products {
		if p.ProposedBy != "" && (manages || p.ProposedBy == viewerID) {
			out = append(out, p)
		}
	}
	return out
}

// hideVipPrices blanks the VIP rate and the VIP price of every product and
// spec.
func (g *GroupBuy) hideVipPrices() {
	g.VIPExchangeRate = nil
	for _, p := range g.Products {
		p.VIPPriceFinal = nil
		for _, s := range p.Specs {
			s.VIPPriceFinal = nil
			s.VIPProxyFeeFinal = nil
		}
	}
}

// Product is one item of a group buy. ImageKey is an uploaded image;
// ExternalImageURL an image elsewhere, shown while there is no ImageKey.
type Product struct {
	ID               string
	GroupBuyID       string
	Name             string
	Description      string
	ImageKey         string
	ExternalImageURL string
	SourceURL        string
	PriceOriginal    decimal.Decimal
	ExchangeRate     *decimal.Decimal // nil: the group buy's rate
	PriceFinal       int64
	// VIPPriceFinal is what a VIP pays; nil when the group buy has no VIP
	// rate or the product has its own rate (VP-01). Set by Reprice.
	VIPPriceFinal *int64
	Rounding      *RoundingConfig // nil: the group buy's rounding
	SortOrder     int
	Specs         []*ProductSpec
	// ProposedBy is the member a proposed product belongs to: only they and
	// the people who run the group buy see it (PX-18). Empty: listed.
	ProposedBy string
	Proposer   *user.User // loaded with ProposedBy
	// BundleOpening says who may open a bundle of a bundle product; empty
	// for an ordinary one. BundleMax is how many at most (BD-01).
	BundleOpening BundleOpening
	BundleMax     int
	// Bundles are the opened bundles of a bundle product, by number, the
	// failed ones included.
	Bundles []*Bundle
}

// Overrides reports whether the product has its own rate or rounding.
func (p *Product) Overrides() bool {
	return p.ExchangeRate != nil || p.Rounding != nil
}

type RoundingMethod int

const (
	RoundingMethodUnspecified RoundingMethod = 0
	RoundingMethodFloor       RoundingMethod = 1
	RoundingMethodCeil        RoundingMethod = 2
	RoundingMethodRound       RoundingMethod = 3
)

type RoundingConfig struct {
	Method RoundingMethod
	Digit  int
}

// ProductSpec is a variant of a product. The spec with the empty name is
// the default spec of a product without variants (PR-01).
type ProductSpec struct {
	ID               string
	ProductID        string
	Name             string // empty for the default spec
	IsDefault        bool
	MaxQuantity      *int // nil: unlimited
	PerPersonLimit   *int // nil: no limit per person
	ImageKey         string
	ExternalImageURL string
	SourceURL        string
	SortOrder        int
	// PriceOriginal is the spec's own original price; nil means the
	// product's. Always nil for the default spec (PR-13).
	PriceOriginal *decimal.Decimal
	// PriceFinal is what one unit of the spec costs in TWD, set by
	// Product.Reprice.
	PriceFinal int64
	// VIPPriceFinal is what one unit costs a VIP, set by Product.Reprice;
	// nil: the same as PriceFinal (VP-01).
	VIPPriceFinal *int64
	// ProxyFeeFinal is the fee of one unit of a proposed product, and
	// VIPProxyFeeFinal the one at the VIP price (nil: no VIP price), set by
	// Product.Reprice under per-item pricing (PX-25); 0 and nil for every
	// other product.
	ProxyFeeFinal    int64
	VIPProxyFeeFinal *int64
	// OrderedQuantity is the quantity of the non-failed order items of this
	// spec, read with the spec; it is never written.
	OrderedQuantity int
	// BundleQuantity is how many of the spec one bundle holds; nil outside a
	// bundle product.
	BundleQuantity *int
}

// Remaining is MaxQuantity - OrderedQuantity, nil when unlimited.
func (s *ProductSpec) Remaining() *int {
	if s.MaxQuantity == nil {
		return nil
	}
	r := *s.MaxQuantity - s.OrderedQuantity
	return &r
}

// ProductTx answers questions about one product's order items inside an
// UpdateProduct or DeleteProduct transaction, after its specs are locked.
type ProductTx interface {
	// ReferencedSpecs returns the IDs of the product's specs that any order
	// item refers to, failed ones included (PR-05).
	ReferencedSpecs() (map[string]bool, error)
	// Referenced reports whether any order item refers to the product or to
	// one of its specs.
	Referenced() (bool, error)
	// BundleCounts counts the product's opened bundles: all of them, and
	// those that have not failed (BD-05, BD-06).
	BundleCounts() (all, live int, err error)
}

// NewManagerInvite is an invite to store; TokenHash is the hash of the
// secret, never the secret.
type NewManagerInvite struct {
	ID         string
	GroupBuyID string
	TokenHash  []byte
	CreatedBy  string
	ExpiresAt  time.Time
	CreatedAt  time.Time
}

// ManagerInvite is an invite link's state, shared with events.
type ManagerInvite = user.ManagerInvite

// OrderItemStatus is where an order item is on its way to the buyer
// (order_items.status).
type OrderItemStatus string

const (
	OrderItemStatusUnordered       OrderItemStatus = "unordered"
	OrderItemStatusOrdered         OrderItemStatus = "ordered"
	OrderItemStatusArrivedOverseas OrderItemStatus = "arrived_overseas"
	OrderItemStatusShippedOverseas OrderItemStatus = "shipped_overseas"
	OrderItemStatusArrivedDomestic OrderItemStatus = "arrived_domestic"
	OrderItemStatusDelivered       OrderItemStatus = "delivered"
	OrderItemStatusFailed          OrderItemStatus = "failed"
)

// Order Entity. This is the row's shape; the order logic is in the service.
type Order struct {
	ID                   string
	GroupBuyID           string
	UserID               string
	User                 *user.User // loaded with the order where shown
	ContactPlatform      string
	ContactHandle        string
	Note                 string
	PickupType           PickupType // PickupTypeUnspecified until one is chosen
	ShippingFee          int64
	RecipientName        string
	RecipientPhone       string
	Address              string
	StoreBrand           string
	StoreName            string
	PickupExternalURL    string
	PickupExternalDoneAt *time.Time
	NoticeAgreedAt       *time.Time
	// PickupCode is the code behind the order's pickup QR: random, set when the
	// order is created and never changed (QR-03).
	PickupCode string
	// VIP says whether the member is on the group buy's VIP list, as read with
	// the order; it is never written with the order.
	VIP         bool
	Items       []*OrderItem
	Payments    []*payment.Record // loaded only where the amounts are needed
	Adjustments []*Adjustment     // loaded with Payments
	CostShares  []*OrderCostShare // the confirmed ones, loaded with Payments
	// OwnedBundles are the bundles of the group buy the member owns that
	// have not failed, loaded with Payments and never written with the order.
	OwnedBundles    []*Bundle
	TrackingNumbers []*TrackingNumber // the domestic ones (TN-01), loaded with Payments
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// Adjustment is an extra charge (positive) or discount (negative) a
// manager puts on one order (AJ-05). Its amount is never 0.
type Adjustment struct {
	ID        string
	OrderID   string
	Label     string
	Amount    int64
	CreatedBy string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type OrderItem struct {
	ID        string
	OrderID   string
	ProductID string
	SpecID    string
	Quantity  int
	UnitPrice *int64 // nil until the price is fixed
	// UnitFee is the proxy fee of one unit, pinned with UnitPrice (PX-25);
	// 0 on a line without one.
	UnitFee   int64
	Status    OrderItemStatus
	OrderedAt time.Time
	// BundleID is the opened bundle a piece of a bundle product is in, empty
	// for an ordinary line. BundleFallback: nobody claimed it and it fell to
	// the bundle's owner. Both travel with the line wherever it is copied
	// (BD-41). BundleNumber and BundleSettled are read with the line and
	// never written.
	BundleID       string
	BundleFallback bool
	BundleNumber   int
	BundleSettled  bool
}

// IsManager checks if the given user is the creator or a manager of this group buy.
func (gb *GroupBuy) IsManager(userID string) bool {
	return user.CheckIsManager(gb.CreatorID, gb.ManagerIDs, userID)
}

// ManagedGroupBuy is a row of "the group buys I run" (A-15).
type ManagedGroupBuy struct {
	GroupBuy     *GroupBuy
	OrderCount   int
	ItemQuantity int // non-failed order item quantities
	// PendingPaymentCount counts pending payment records over its orders.
	PendingPaymentCount int
	// PendingProposalCount counts the proposals waiting for review (PX-36).
	PendingProposalCount int
	// DeliverableOrderCount counts the orders with an item that arrived
	// domestically and is not delivered yet (A-18).
	DeliverableOrderCount int
}

// SettingsTx answers what UpdateSettings' checks need to know, inside its
// transaction, after the group buy row is locked.
type SettingsTx interface {
	// HasOrderItems reports whether any order of the group buy has an item (GB-17).
	HasOrderItems() (bool, error)
	// HasBundles reports whether a product of the group buy has an opened
	// bundle (BD-06).
	HasBundles() (bool, error)
	// HasPendingProposals reports whether a proposal waits for review (PX-34).
	HasPendingProposals() (bool, error)
	// CountOrdersWithPickup counts the orders that chose the pickup type (GB-20).
	CountOrdersWithPickup(t PickupType) (int, error)
	// Costs lists the group buy's costs, without their shares. The group
	// buy row is held FOR UPDATE, so no cost write runs meanwhile.
	Costs() ([]*Cost, error)
	// StoreOrders lists the orders that chose a store pickup, with only
	// what StoreLink reads and whose they are.
	StoreOrders() ([]*Order, error)
	// Notify hands over letters to record with the settings.
	Notify(rows []notify.Pending)
	// TakeBackFallen has the write also undo the settling of every bundle
	// not yet ordered, for settings that leave the group buy open (BD-34).
	TakeBackFallen()
}

// LifecycleTx answers what a status change or a delete needs to know, inside
// its transaction, after the group buy row is locked.
type LifecycleTx interface {
	// CountOrders counts the orders of the group buy.
	CountOrders() (int, error)
	// HasPendingProposals reports whether a proposal waits for review (PX-34).
	HasPendingProposals() (bool, error)
	// HasBundles reports whether a product of the group buy has an opened
	// bundle (BD-06).
	HasBundles() (bool, error)
	// SettleBundles settles every unsettled bundle of the group buy, its
	// fallen lines carrying at, stamped settled at now (BD-27).
	SettleBundles(at, now time.Time) ([]SettledBundle, error)
	// TakeBackFallen undoes the settling of every bundle not yet ordered
	// (BD-34).
	TakeBackFallen(now time.Time) error
	// Announce records a channel message with the write (NT-26). With
	// oncePerDeadline it does so only if the closing at the current deadline
	// has not been said, and marks it said.
	Announce(row notify.Pending, oncePerDeadline bool)
	// Notify records letters with the write, in one statement with what was
	// announced (A-20).
	Notify(rows []notify.Pending)
}

// Repository Port
type Repository interface {
	// WaitingPayments lists what userID created or manages that has pending
	// payments, newest first, archived ones too (PY-14).
	WaitingPayments(ctx context.Context, userID string) ([]payment.Waiting, error)
	// WaitingProposals is WaitingPayments for the proposals waiting for
	// review, without the archived group buys (PX-36).
	WaitingProposals(ctx context.Context, userID string) ([]payment.Waiting, error)
	// RemindUnpaid locks the group buy row, lets due pick who to tell from
	// every order of it, and when that is anybody stamps unpaid_reminded_at
	// with now and records the rows, all in one transaction. It returns how
	// many rows due gave. ErrNotFound if there is no such group buy.
	RemindUnpaid(ctx context.Context, id string, now time.Time, due func(gb *GroupBuy, orders []*Order) ([]notify.Pending, error)) (int, error)
	// Create stores a new group buy with its pickup options and managers.
	Create(ctx context.Context, gb *GroupBuy) error
	// GetByID loads a group buy with its creator, managers, pickup options
	// and products (with specs), in sort order. ErrNotFound if missing.
	GetByID(ctx context.Context, id string) (*GroupBuy, error)
	// ListPublic lists the group buys that are effectively open or closed at
	// now, in the order of A-15, and the total count.
	ListPublic(ctx context.Context, now time.Time, limit, offset int) ([]*GroupBuy, int, error)
	// GetFeatured returns the group buy to feature on the home page (A-15):
	// the first effectively open one in ListPublic's order, or nil when none
	// is open.
	GetFeatured(ctx context.Context, now time.Time) (*GroupBuy, error)
	// ListManaged lists the group buys userID created or manages, newest
	// first, with their order counts.
	ListManaged(ctx context.Context, userID string, includeArchived bool, limit, offset int) ([]*ManagedGroupBuy, int, error)
	// ListPastBundles lists the bundle products of the group buys userID
	// created or manages, latest group buy first; name, when not empty, is
	// matched trimmed, and excludeGroupBuyID left out (BD-08).
	ListPastBundles(ctx context.Context, userID, name, excludeGroupBuyID string, limit, offset int) ([]*PastBundle, int, error)
	// ListAll lists every group buy whose title contains query (all when
	// empty), newest first.
	ListAll(ctx context.Context, query string, limit, offset int) ([]*GroupBuy, int, error)
	// DueSettlements lists the group buys that are no longer effectively
	// open at now and have a live bundle to settle (BD-25).
	DueSettlements(ctx context.Context, now time.Time) ([]string, error)
	// SettleDue settles the group buy's bundles, with its row FOR SHARE, if
	// it is still no longer effectively open at now (A-23).
	SettleDue(ctx context.Context, groupBuyID string, now time.Time, notices SettleNotices) ([]SettledBundle, error)
	// UpdateSettings locks the group buy row (FOR UPDATE), loads it, and
	// calls change in the same transaction. If change returns a group buy,
	// its settings, pickup options and product prices are written; if it
	// returns an error, nothing is.
	UpdateSettings(ctx context.Context, id string, change func(tx SettingsTx, current *GroupBuy) (*GroupBuy, error)) (*GroupBuy, error)
	// UpdateStatus locks the group buy row (FOR UPDATE), loads it, and calls
	// change in the same transaction. If change returns a group buy, its
	// status, deadline and updated_at are written; if it returns an error,
	// nothing is.
	UpdateStatus(ctx context.Context, id string, change func(tx LifecycleTx, current *GroupBuy) (*GroupBuy, error)) (*GroupBuy, error)
	// SetDiscordWebhook locks the group buy, lets check decide, and stores
	// the webhook address, "" for none.
	SetDiscordWebhook(ctx context.Context, id, url string, check func(current *GroupBuy) error) (*GroupBuy, error)
	// Delete locks the group buy row (FOR UPDATE), loads it, and calls check
	// in the same transaction; when check returns nil it deletes the group
	// buy with its pickup options, products, managers and invites. A foreign
	// key that still points at it is domainerr.ErrFailedPrecondition.
	Delete(ctx context.Context, id string, check func(tx LifecycleTx, current *GroupBuy) error) error
	// Transfer locks the group buy row (FOR UPDATE), loads it, and calls
	// check; when check returns nil it makes newCreatorID the creator (and
	// sets updated_at to now), the old creator a manager, and removes newCreatorID from the managers.
	// domainerr.ErrNotFound if the group buy or the new creator does not exist.
	Transfer(ctx context.Context, id, newCreatorID string, now time.Time, check func(current *GroupBuy) error, notices ...notify.Pending) (*GroupBuy, error)
	// CountOrders counts the orders of the group buy.
	CountOrders(ctx context.Context, groupBuyID string) (int, error)
	// CountOrdersOf counts the orders of each of the group buys, by group
	// buy ID; one without orders is left out.
	CountOrdersOf(ctx context.Context, groupBuyIDs []string) (map[string]int, error)
	// GetOrder loads an order with its items (by ordered_at) and its payment
	// records (by created_at). domainerr.ErrNotFound if it does not exist.
	GetOrder(ctx context.Context, orderID string) (*Order, error)
	// GetOrderByPickupCode finds the order with this pickup code: its ID and its
	// group buy, from one snapshot. domainerr.ErrNotFound if no order has it.
	GetOrderByPickupCode(ctx context.Context, code string) (orderID string, gb *GroupBuy, err error)
	// Propose locks the group buy FOR SHARE, lets prepare check it and give
	// what a first proposal's proposers row starts with (nil: nothing to
	// start one with), locks that row FOR UPDATE and lets decide make the
	// proposal from what is then read; a row decide returns is written back.
	Propose(ctx context.Context, groupBuyID, userID string, now time.Time,
		prepare func(gb *GroupBuy, order *ProposerContact) (*ProposerContact, error),
		decide func(gb *GroupBuy, state ProposeState) (*ProposerContact, *Proposal, error)) (*Proposal, *GroupBuy, error)
	// EditProposal locks the proposal's group buy FOR SHARE and the proposal
	// FOR UPDATE, and writes what change left of its fields, version and
	// updated_at. domainerr.ErrNotFound if there is no such proposal.
	EditProposal(ctx context.Context, id string, change func(gb *GroupBuy, p *Proposal) error) (*Proposal, *GroupBuy, error)
	// WithdrawProposal locks as EditProposal does and deletes the proposal
	// when check returns nil.
	WithdrawProposal(ctx context.Context, id string, check func(gb *GroupBuy, p *Proposal) error) error
	// MemberProposals lists a page of one member's proposals, newest first,
	// and counts them.
	MemberProposals(ctx context.Context, groupBuyID, userID string, limit, offset int) ([]*Proposal, int, error)
	// ProposerContacts are the member's proposers row and their order's
	// contact in the group buy, each nil when there is none.
	ProposerContacts(ctx context.Context, groupBuyID, userID string) (row, order *ProposerContact, err error)
	// GroupBuyProposals lists a page of the proposals in status (all when 0),
	// waiting ones first, and counts them and the waiting ones.
	GroupBuyProposals(ctx context.Context, groupBuyID string, status ProposalStatus, limit, offset int) ([]*Proposal, int, int, error)
	// AcceptProposal accepts a proposal in one transaction (algorithms.md
	// A-22): the group buy FOR SHARE, the proposal FOR UPDATE, then check;
	// then the proposer's and reviewer's user rows FOR KEY SHARE by ID, the
	// proposer's order (inserted from newOrder when there is none) FOR
	// UPDATE, and what build returns: the new product, with the order's new
	// line. domainerr.ErrNotFound for no such proposal, ErrUnauthorized for
	// a deleted reviewer.
	AcceptProposal(ctx context.Context, id, reviewerID string,
		check func(gb *GroupBuy, p *Proposal) error,
		newOrder func(gb *GroupBuy, p *Proposal, contact *ProposerContact) (*Order, error),
		build func(tx OrderTx, gb *GroupBuy, p *Proposal, o *Order, isNew, suspended bool) (*Product, *OrderWrite, error),
	) (*Proposal, *Order, *GroupBuy, error)
	// RejectProposal locks as EditProposal does and writes what reject left
	// of the status, reason and decision, then records the letters it
	// returns.
	RejectProposal(ctx context.Context, id, reviewerID string, reject func(gb *GroupBuy, p *Proposal) ([]notify.Pending, error)) (*Proposal, *GroupBuy, error)
	// ConvertProposedProduct locks the product's group buy FOR UPDATE, its
	// specs and then the orders holding it, and when check returns nil lists
	// it after the other listed products (PX-32).
	ConvertProposedProduct(ctx context.Context, productID string, check func(gb *GroupBuy, p *Product) error) (*Product, error)
	// LocateProduct is the group buy of a product; LocateBundle the product
	// and group buy of an opened bundle. domainerr.ErrNotFound when there is
	// none.
	LocateProduct(ctx context.Context, productID string) (groupBuyID string, err error)
	LocateBundle(ctx context.Context, bundleID string) (productID, groupBuyID string, err error)
	// WriteBundles runs a manager's write of bundles in one transaction,
	// with the group buy row FOR SHARE.
	WriteBundles(ctx context.Context, groupBuyID string, write func(tx BundleTx) error) error
	// LocateItem finds the group buy, product and bundle of an order line;
	// the bundle is empty for an ordinary line.
	LocateItem(ctx context.Context, itemID string) (groupBuyID, productID, bundleID string, err error)
	// ReadBundleChange reads, in one snapshot, what a change of a bundle
	// would read; it writes nothing.
	ReadBundleChange(ctx context.Context, groupBuyID string, read func(tx BundleTx) error) error
	// ReadBundles reads the group buy, as GetByID does, and whether userID
	// has an order in it, hands both to pick, and loads the orders of the
	// owners and claimers of the bundles pick returns, with the owners' names
	// by user ID, all from one snapshot, so what is shown never mixes two
	// moments. pick's error is returned as it is.
	ReadBundles(ctx context.Context, groupBuyID, userID string,
		pick func(gb *GroupBuy, hasOrder bool) ([]*Bundle, error),
	) (orders []*Order, ownerNames map[string]string, err error)
	// SaveOrder runs an order save (a member's SaveMyOrder, a manager's
	// AdjustOrder for userID, opening or cancelling a bundle) in one transaction, in the lock order of
	// algorithms.md: the group buy row FOR SHARE (loaded and passed to
	// prepare, which checks it and returns the order row to create if userID
	// has none, or nil to create none); then the specs in specIDs FOR UPDATE
	// by ID, together with every spec of each product in bundleProducts (a
	// bundle is written only with all of them locked; a spec gained meanwhile
	// is a conflict), each of which must belong to the group buy and be a listed
	// product's or userID's own proposed one (else domainerr.ErrNotFound, PX-20); then INSERT ... ON CONFLICT DO NOTHING of that
	// order row and userID's order row FOR UPDATE, loaded with its items,
	// payments and adjustments. change gets all of it, whether the order was
	// just created, and returns what to write; o is nil when userID has no
	// order and prepare asked for none. It returns the order as stored (nil when deleted) and the group
	// buy; on any error nothing is written. A conditional write that hits no
	// row, a deadlock or a serialization failure is domainerr.ErrAborted.
	SaveOrder(ctx context.Context, groupBuyID, userID string, specIDs, bundleProducts []string,
		prepare func(tx OrderTx, gb *GroupBuy) (*Order, error),
		change func(tx OrderTx, gb *GroupBuy, specs map[string]*LockedSpec, o *Order, isNew bool) (*OrderWrite, error),
	) (*Order, *GroupBuy, error)
	// UpdateOrderPickup runs a pickup change in one transaction, in the lock
	// order of algorithms.md A-3b: the group buy row of the order FOR SHARE,
	// then the order row FOR UPDATE, loaded as GetOrder does. change gets
	// both and edits the order's pickup fields in place (pickup type, fee,
	// recipient, address, store, the individual store link, the external-done
	// time); they are written
	// with updated_at. It returns the order as stored and the group buy as
	// read after the write. domainerr.ErrNotFound when the order does not
	// exist; on any error nothing is written.
	UpdateOrderPickup(ctx context.Context, orderID string, change func(gb *GroupBuy, o *Order) (OrderNotices, error)) (*Order, *GroupBuy, error)
	// WriteOrderPayment changes a payment record of an order: the order is
	// orderID, or the one paymentID belongs to (a payment of a registration
	// is NotFound). It locks the order row, then the payment row (A-6b), then
	// hands change the group buy and the order with its payments; a
	// conditional write (pending-only edit or delete, a review from the
	// status and amount read) that touches no row is Aborted with CONFLICT. It returns the order as
	// stored and the group buy.
	WriteOrderPayment(ctx context.Context, orderID, paymentID string, change func(gb *GroupBuy, o *Order) (*payment.Write, error)) (*Order, *GroupBuy, error)
	// WriteOrderAdjustment changes an adjustment of an order: the order is
	// orderID, or the one adjustmentID belongs to (domainerr.ErrNotFound if
	// none). It locks the order row, then hands change the group buy and the
	// order with its adjustments; an edit or delete that touches no row is
	// Aborted with CONFLICT. It returns the order as stored and the group buy.
	WriteOrderAdjustment(ctx context.Context, orderID, adjustmentID string, change func(gb *GroupBuy, o *Order) (*AdjustmentWrite, error)) (*Order, *GroupBuy, error)
	// WriteTrackingNumber changes a tracking number (TN-01): the owner is
	// target (exactly one of group buy and order), or the owner of
	// trackingID (domainerr.ErrNotFound if none; target is then ignored).
	// It locks the owner's row (the order FOR UPDATE for a domestic number,
	// the group buy FOR UPDATE for an overseas one, algorithms.md A-19),
	// re-reads the number, and hands change the group buy, the owner's
	// numbers now (oldest first) and, for an edit or deletion, the number
	// itself. It returns the owner's numbers after the write, oldest first.
	WriteTrackingNumber(ctx context.Context, target TrackingTarget, trackingID string,
		change func(gb *GroupBuy, current []*TrackingNumber, existing *TrackingNumber) (*TrackingWrite, error)) ([]*TrackingNumber, error)

	// ListCosts reads the group buy and one page of its costs, oldest first,
	// then by ID, each with its confirmed shares (ordered by member name, then
	// order ID), and the total number of costs, from one snapshot; check runs
	// on the group buy before the costs are read.
	ListCosts(ctx context.Context, groupBuyID string, limit, offset int, check func(gb *GroupBuy) error) (*GroupBuy, []*Cost, int, error)
	// CostShareBasis reads, from one snapshot, the group buy costID belongs
	// to (domainerr.ErrNotFound if none), the cost, and every order of the
	// group buy as a split sees it, from one query (A-9); check runs on the
	// group buy and the cost before the orders are read.
	CostShareBasis(ctx context.Context, costID string, check func(gb *GroupBuy, c *Cost) error) (*GroupBuy, *Cost, []OrderBasis, error)
	// OrderBasis reads, from one snapshot, the group buy and every order
	// of it with its totals, by order ID; check runs on the group buy
	// before the orders are read.
	OrderBasis(ctx context.Context, groupBuyID string, check func(gb *GroupBuy) error) (*GroupBuy, []OrderBasis, error)
	// RepriceOrders re-prices every non-failed item of the group buy at
	// its spec's current price (A-10): the group buy FOR SHARE, check,
	// every spec FOR UPDATE by ID, the orders before, the UPDATE, the
	// orders after.
	RepriceOrders(ctx context.Context, groupBuyID string, check func(gb *GroupBuy) error, notices func(gb *GroupBuy, before, after []OrderBasis) []notify.Pending) (gb *GroupBuy, before, after []OrderBasis, err error)
	// ProfitBasis reads, from one snapshot, the group buy, every order of
	// it with its totals and every cost with its confirmed shares (A-11).
	ProfitBasis(ctx context.Context, groupBuyID string, check func(gb *GroupBuy) error) (*GroupBuy, []OrderBasis, []*Cost, error)
	// CreateCost locks the group buy row FOR SHARE, hands build the group
	// buy and inserts the cost it returns.
	CreateCost(ctx context.Context, groupBuyID string, build func(gb *GroupBuy) (*Cost, error)) (*Cost, error)
	// WriteCost locks the group buy row FOR SHARE, then the cost row FOR
	// UPDATE (A-9), and hands change both; change returns the edited cost,
	// or nil to delete it. It returns the cost as stored (nil once deleted)
	// and the group buy.
	WriteCost(ctx context.Context, costID string, change func(gb *GroupBuy, c *Cost) (*Cost, error)) (*Cost, *GroupBuy, error)
	// ConfirmCostShare confirms a cost's sharing (A-9): the group buy row FOR
	// SHARE, the cost row FOR UPDATE, check, then every order of the group
	// buy FOR UPDATE by ID, then the orders as a split sees them, in one
	// query, for split; it writes the shares split returns and sets
	// share_confirmed_at to now. It returns the cost with its confirmed
	// shares, and the group buy.
	ConfirmCostShare(ctx context.Context, costID string, now time.Time, check func(gb *GroupBuy, c *Cost) error,
		split func(gb *GroupBuy, c *Cost, basis []OrderBasis) ([]*CostShare, []notify.Pending, error)) (*Cost, *GroupBuy, error)
	// UnconfirmCostShare locks like WriteCost and, if check passes, deletes
	// the cost's shares and clears share_confirmed_at.
	UnconfirmCostShare(ctx context.Context, costID string, now time.Time, check func(gb *GroupBuy, c *Cost) error) (*Cost, *GroupBuy, error)
	// CancelOrder deletes the order, with its items and payments, if check
	// passes (A-3c): the group buy row FOR SHARE, the specs its items touch
	// FOR UPDATE by id, then the order row FOR UPDATE; check gets the group
	// buy and the order with its items and payments as they are under the
	// locks.
	CancelOrder(ctx context.Context, orderID string, check func(gb *GroupBuy, o *Order) error) error
	// GetSpecSummary loads the group buy, calls check with it, and returns
	// the A-18 overview of every spec, all from one snapshot.
	// domainerr.ErrNotFound if the group buy does not exist.
	GetSpecSummary(ctx context.Context, groupBuyID string, check func(gb *GroupBuy) error) (*SpecSummary, error)
	// AllocateItems runs A-7 (or A-8 with LatestFirst) for req.Lines; see
	// AllocateRequest.
	AllocateItems(ctx context.Context, req AllocateRequest, check func(gb *GroupBuy) error) ([]*Allocation, error)
	// FailOrderItem marks one item, or part of it, failed (A-8) in one
	// transaction: it finds the item's group buy, locks that row FOR SHARE,
	// loads it and calls check; then locks the item's spec FOR UPDATE, its
	// order FOR KEY SHARE and the item FOR UPDATE, and asks plan how many
	// units fail. The whole item gets status failed, or that many split off
	// into a new item with newID() as AllocateRequest describes. It returns
	// the order as stored (as GetOrder loads it) and the group buy.
	// domainerr.ErrNotFound when the item does not exist.
	FailOrderItem(ctx context.Context, itemID string, newID func() string,
		check func(gb *GroupBuy) error, plan func(it *OrderItem) (int, error)) (*Order, *GroupBuy, error)
	// MarkDelivered hands items of one order over (A-8b, IT-11): it finds the
	// order's group buy, locks it FOR SHARE, loads it and calls check; locks
	// the specs the order's items touch FOR UPDATE by id, then the order row
	// FOR UPDATE; reads the order (as GetOrder does) after the locks and
	// sets the items PlanDelivery picks to delivered, each UPDATE conditional
	// on the status read (no row: domainerr.ErrAborted). It returns the order
	// as stored and the group buy. domainerr.ErrNotFound when the order does
	// not exist.
	MarkDelivered(ctx context.Context, orderID string, itemIDs []string,
		check func(gb *GroupBuy) error) (*Order, *GroupBuy, error)
	// ListOrdersForManager loads, from one snapshot, the group buy, calls
	// check with it, then returns every order of it (items, payments and
	// user loaded as GetOrder does), oldest created first then by id, and
	// the per-order sums of ListOrderTotals, in a fixed number of statements.
	// domainerr.ErrNotFound if the group buy does not exist.
	ListOrdersForManager(ctx context.Context, groupBuyID string, check func(gb *GroupBuy) error) (*GroupBuy, []*Order, map[string]OrderTotals, error)
	// GetUserOrder loads userID's order in the group buy (as GetOrder does,
	// with its user) and the group buy (as GetByID does) from one snapshot.
	// The order is nil when there is none; domainerr.ErrNotFound when the
	// group buy does not exist.
	GetUserOrder(ctx context.Context, groupBuyID, userID string) (*Order, *GroupBuy, error)
	// ListUserOrders loads every order of userID, with items, payments and
	// user, and the group buys they belong to (keyed by ID), from one snapshot.
	ListUserOrders(ctx context.Context, userID string) ([]*Order, map[string]*GroupBuy, error)
	// GetOrderForAmounts loads the order as GetOrder does and its group buy
	// as GetByID does, both from one snapshot.
	GetOrderForAmounts(ctx context.Context, orderID string) (*Order, *GroupBuy, error)
	// ListOrderTotals reads the group buy's pricing and sums every order of
	// it in one aggregate query, keyed by order ID, from one snapshot; the
	// sums equal GroupBuy.OrderTotals of each loaded order.
	// domainerr.ErrNotFound if the group buy does not exist.
	ListOrderTotals(ctx context.Context, groupBuyID string) (Pricing, map[string]OrderTotals, error)
	// SetVipRate locks the group buy row (FOR UPDATE), loads it, and calls
	// change in the same transaction. If change returns a group buy, its VIP
	// rate, updated_at and every product's prices are written; if it returns
	// an error, nothing is.
	SetVipRate(ctx context.Context, id string, change func(current *GroupBuy) (*GroupBuy, error)) (*GroupBuy, error)
	// ListVips reads, from one snapshot, the group buy, calls check with it,
	// and returns one page of the VIPs by display name, then user ID, and the
	// total.
	ListVips(ctx context.Context, groupBuyID string, limit, offset int, check func(gb *GroupBuy) error) ([]*user.User, int, error)
	// AddVips locks the group buy row (FOR UPDATE), loads it, calls check, and
	// then puts userIDs (distinct) on the VIP list: each user's row is locked
	// as a live one (domainerr.ErrNotFound), and when listOwnerID is not empty
	// every ID must be on that user's favourite-VIP list (ErrNotFound,
	// nobody added). Someone already listed is no error. More than MaxVips is
	// domainerr.ErrFailedPrecondition and nobody is added.
	AddVips(ctx context.Context, groupBuyID, listOwnerID string, userIDs []string, now time.Time, check func(current *GroupBuy) error) error
	// RemoveVip locks the group buy row (FOR UPDATE), loads it, calls check,
	// and takes userID off the VIP list; domainerr.ErrNotFound if not on it.
	RemoveVip(ctx context.Context, groupBuyID, userID string, check func(current *GroupBuy) error) error
	// IsVip reports whether userID is on the group buy's VIP list.
	IsVip(ctx context.Context, groupBuyID, userID string) (bool, error)
	// HasOrder reports whether userID has an order in the group buy.
	HasOrder(ctx context.Context, groupBuyID, userID string) (bool, error)
	// ListInvites lists the invites that are not revoked and are unexpired at
	// now or already used, newest first (A-1b).
	ListInvites(ctx context.Context, groupBuyID string, now time.Time) ([]*ManagerInvite, error)
	// CreateInvite locks the group buy row (FOR UPDATE), loads it, and calls
	// check; when check returns nil it stores the invite. domainerr.ErrNotFound
	// if the group buy does not exist.
	CreateInvite(ctx context.Context, in NewManagerInvite, check func(current *GroupBuy) error) (*ManagerInvite, error)
	// RevokeInvite sets revoked_at = now on a group buy invite. It locks the
	// invite's group buy row (FOR SHARE, the lock order of algorithms.md),
	// then the invite row (FOR UPDATE), loads the group buy and calls check.
	// domainerr.ErrNotFound if the invite does not exist or belongs to an
	// event. An invite that is already revoked is left as it is; one that is
	// already used is domainerr.ErrFailedPrecondition.
	RevokeInvite(ctx context.Context, inviteID string, now time.Time, check func(current *GroupBuy) error) error
	// RemoveManager locks the group buy row (FOR UPDATE), loads it, calls
	// check, then removes userID from the managers and revokes (at now)
	// the invites userID made for this group buy that are neither used nor
	// revoked (GB-24). It does not touch favourite managers. domainerr.ErrNotFound if userID is not a manager
	// (the creator is not in the managers table).
	RemoveManager(ctx context.Context, groupBuyID, userID string, now time.Time, check func(current *GroupBuy) error) error
	// AddManagersFromFavorites locks the group buy row (FOR UPDATE), loads it,
	// calls check, and then makes userIDs (distinct) managers. Every ID must be
	// on ownerID's own favourite list, else domainerr.ErrNotFound and nobody is
	// added. The creator and existing managers are skipped. A foreign key
	// violation (a user or the group buy deleted meanwhile) is
	// domainerr.ErrNotFound. It returns the group buy as it is afterwards.
	AddManagersFromFavorites(ctx context.Context, groupBuyID, ownerID string, userIDs []string, check func(current *GroupBuy) error, notices ...notify.Pending) (*GroupBuy, error)
	// PurgeExpiredInvites deletes the invites (group buy and event) with
	// expires_at <= now - 30 days and returns how many.
	PurgeExpiredInvites(ctx context.Context, now time.Time) (int64, error)
	// ClearArchivedPersonalData clears the recipient fields and account digits
	// of every group buy and event with archived_at <= before, each in its own
	// transaction, and returns how many it cleared something of. One that
	// fails does not stop the others; their errors come back joined.
	ClearArchivedPersonalData(ctx context.Context, before time.Time) (int64, error)

	// CreateProduct locks the group buy row FOR SHARE, loads it, and lets
	// build make the product from it; the product is stored after the group
	// buy's other products, with the IDs build gave it. It returns the stored
	// product. domainerr.ErrNotFound if the group buy does not exist.
	CreateProduct(ctx context.Context, groupBuyID string, build func(current *GroupBuy) (*Product, error)) (*Product, error)
	// CreateProducts is CreateProduct for many: under the same lock build
	// returns the products to store and whether to store them at all (false
	// leaves everything untouched, for a dry run or a failed check). They are
	// stored in order after the group buy's other products, in one
	// transaction, and returned as stored. domainerr.ErrNotFound if the group
	// buy does not exist.
	CreateProducts(ctx context.Context, groupBuyID string, build func(current *GroupBuy) (products []*Product, write bool, err error)) ([]*Product, error)
	// UpdateProduct finds the product's group buy, locks its row FOR SHARE,
	// then the product's spec rows FOR UPDATE in ID order (algorithms.md, lock
	// order and rule 1), loads both and lets change return the product as it
	// should be. Specs whose ID the product has are updated, the others
	// inserted, and the product's specs missing from it deleted; change has
	// checked that none of those is referenced. A foreign key violation is
	// domainerr.ErrFailedPrecondition. It returns the stored product.
	// domainerr.ErrNotFound if the product does not exist.
	UpdateProduct(ctx context.Context, productID string, change func(tx ProductTx, gb *GroupBuy, current *Product) (*Product, error)) (*Product, error)
	// DeleteProduct takes the same locks as UpdateProduct, calls check, and
	// deletes the product with its specs. A foreign key violation is
	// domainerr.ErrFailedPrecondition. domainerr.ErrNotFound if the product
	// does not exist.
	DeleteProduct(ctx context.Context, productID string, check func(tx ProductTx, gb *GroupBuy, current *Product) error) error

	// Templates (PR-09, PR-10). Lists are oldest first, then by ID, one page
	// with the total (PG-01). Update and Delete give domainerr.ErrNotFound
	// when the template does not exist.
	ListRateRoundingTemplates(ctx context.Context, limit, offset int) ([]*RateRoundingTemplate, int, error)
	CreateRateRoundingTemplate(ctx context.Context, t *RateRoundingTemplate) error
	UpdateRateRoundingTemplate(ctx context.Context, t *RateRoundingTemplate) error
	DeleteRateRoundingTemplate(ctx context.Context, id string) error
	ListSpecTemplates(ctx context.Context, limit, offset int) ([]*SpecTemplate, int, error)
	CreateSpecTemplate(ctx context.Context, t *SpecTemplate) error
	UpdateSpecTemplate(ctx context.Context, t *SpecTemplate) error
	DeleteSpecTemplate(ctx context.Context, id string) error

	// ManagesAnything reports whether the user is the creator or a current
	// manager of any group buy or event (the same answer as
	// user.ManagementRepository).
	ManagesAnything(ctx context.Context, userID string) (bool, error)
}

// LockedSpec is a spec row as SaveOrder read it after locking it: the
// values the quantity checks and the pinned price use.
type LockedSpec struct {
	ID               string
	ProductID        string
	MaxQuantity      *int
	PerPersonLimit   *int
	PriceFinal       int64
	VIPPriceFinal    *int64
	ProxyFeeFinal    int64
	VIPProxyFeeFinal *int64
	// Proposed: the order owner's own proposed product (PX-16).
	Proposed bool
	// BundleQuantity is set for a piece of a bundle product (BD-15).
	BundleQuantity *int
}

// OrderTx answers what an order save needs to know inside its transaction,
// after the specs are locked.
type OrderTx interface {
	// UsedQuantity sums the non-failed quantity of the spec over every
	// order (A-4).
	UsedQuantity(specID string) (int, error)
	// Bundle is the opened bundle with the ID, nil when there is none.
	Bundle(id string) (*Bundle, error)
	// InsertBundle stores a new bundle; false when the ID is taken.
	InsertBundle(b *Bundle) (bool, error)
	// User loads a user by ID; nil when there is none.
	User(id string) (*user.User, error)
}

// BundleTx is what a manager's write of bundles does inside its transaction.
// The caller takes the locks in the order of algorithms.md: LockProducts,
// then LockOrders, once each, and reads again after them.
type BundleTx interface {
	// GroupBuy reads the group buy of the transaction as it is now.
	GroupBuy() (*GroupBuy, error)
	// LockProducts locks every spec of the products, in one statement by ID
	// (layer 3), which holds their bundles still.
	LockProducts(productIDs []string) error
	// LockOrders locks FOR UPDATE, in one statement by ID (layer 4), the
	// group buy's orders of these members and those with a line in these
	// bundles, and reads them.
	LockOrders(userIDs, bundleIDs []string) ([]*Order, error)
	// ShareOrders is LockOrders FOR KEY SHARE, for a write of lines that
	// leaves the order rows as they are.
	ShareOrders(userIDs, bundleIDs []string) ([]*Order, error)
	// Orders reads the orders LockOrders would lock, without locking.
	Orders(userIDs, bundleIDs []string) ([]*Order, error)
	// UserNames are the display names of the users.
	UserNames(userIDs []string) (map[string]string, error)
	// User loads a user by ID; nil when there is none.
	User(id string) (*user.User, error)
	// VIP says whether the user is on the group buy's VIP list.
	VIP(userID string) (bool, error)
	// InsertOrder stores the order unless its member already has one.
	InsertOrder(o *Order) error
	// MoveFallen moves these fallen lines, still unordered and with their
	// quantity, from one order to another at their UnitPrice; a conflict when
	// one of them is not as it was.
	MoveFallen(lines []*OrderItem, fromOrderID, toOrderID string) error
	// MoveItem takes line.Quantity off from, still unordered and as read,
	// deleting it when nothing is left, and stores line; a conflict when from
	// is not as it was.
	MoveItem(from, line *OrderItem) error
	// ChangeOwner gives the bundle, not yet ordered or failed, from one
	// member to another; a conflict otherwise.
	ChangeOwner(bundleID, from, to string) error
	// TouchOrders records that the orders changed at now.
	TouchOrders(orderIDs []string, now time.Time) error
	// Settle settles those of the bundles that are still unsettled; the
	// caller holds their specs and every order it will touch.
	Settle(bundleIDs []string, at, now time.Time) ([]SettledBundle, error)
	// AdvanceLines moves the lines with these IDs from one status to the
	// other; a conflict when one of them is no longer in from.
	AdvanceLines(itemIDs []string, from, to OrderItemStatus) error
	// HasConfirmedShare says whether a cost of the group buy has a confirmed
	// share; read after the order locks, which hold confirming off.
	HasConfirmedShare() (bool, error)
	// Fail marks these lines and the bundle failed; a conflict when one of
	// the lines is failed or delivered by now, or the bundle already failed.
	Fail(bundleID string, itemIDs []string, now time.Time) error
	// MarkOrdered records that these settled bundles were ordered at now.
	MarkOrdered(bundleIDs []string, now time.Time) error
	// Notify records the rows in the outbox, the last thing written.
	Notify(rows []notify.Pending) error
}

// OrderWrite is what SaveOrder writes: the order row's fields from Order
// (contact, note, pickup, shipping fee, notice agreement, updated_at), the
// new items, and changes to unordered items, each conditional on the item
// still being unordered. Delete removes the whole order instead.
type OrderWrite struct {
	Order   *Order
	Insert  []*OrderItem
	Changes []ItemChange
	Delete  bool
	// DeleteBundleID, when set, is a bundle of the order's member that is
	// removed after Changes took its lines.
	DeleteBundleID string
	// Notices, when set, is recorded with the write (not with a Delete).
	Notices OrderNotices
}
