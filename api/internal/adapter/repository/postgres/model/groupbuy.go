package model

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/domain/visibility"
)

// GroupBuy is a row of group_buys. Optional text columns hold "" rather
// than NULL; the CHECKs allow both.
type GroupBuy struct {
	ID               string `gorm:"primaryKey"`
	CreatorID        string
	Creator          *User   `gorm:"foreignKey:CreatorID"`
	Managers         []*User `gorm:"many2many:group_buy_managers;"`
	Title            string
	Description      string
	CoverImageKey    string
	Status           string
	Deadline         *time.Time
	ArchivedAt       *time.Time
	UnpaidRemindedAt *time.Time `gorm:"->"` // written only by RemindUnpaid
	// Read only when one row is loaded with its flags (webhookFlags): the
	// webhook address itself has no field (NT-25).
	DiscordSet                 bool `gorm:"->;-:migration"`
	DiscordFailed              bool `gorm:"->;-:migration"`
	SourceCurrency             string
	ExchangeRate               decimal.Decimal
	VIPExchangeRate            *decimal.Decimal `gorm:"column:vip_exchange_rate"`
	ActualExchangeRate         *decimal.Decimal
	RoundingMethod             string
	RoundingDigit              int
	PricingMode                string
	NoticeText                 string
	ExpectedArrivalText        string
	PickupTiming               string
	PaymentTiming              string
	PaymentTimingChangedAt     *time.Time
	PaymentCashEnabled         bool
	PaymentTransferEnabled     bool
	TransferInstructions       string
	OrganizerContacts          []OrganizerContact `gorm:"serializer:json"`
	OrganizerContactVisibility string
	Visibility                 string
	ProposalsOpen              bool
	// A group buy built without one takes the column's default.
	ProposalPendingLimit int `gorm:"default:20"`
	ProxyFeeKind         string
	ProxyFeeAmount       *int64
	ProxyFeePercent      *decimal.Decimal
	PickupOptions        []*PickupOption `gorm:"foreignKey:GroupBuyID"`
	Products             []*Product      `gorm:"foreignKey:GroupBuyID"`
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// PickupOption is a row of pickup_options. An empty note is NULL (the
// column requires 1 to 30 characters otherwise).
type PickupOption struct {
	ID          string `gorm:"primaryKey"`
	GroupBuyID  string
	Type        string
	Fee         int64
	InfoMode    string
	ExternalURL string
	Note        *string
}

// Product is a row of products. A NULL exchange rate or rounding means the
// group buy's.
type Product struct {
	ID               string `gorm:"primaryKey"`
	GroupBuyID       string
	Name             string
	Description      string
	ImageKey         string
	ExternalImageURL string
	SourceURL        string
	PriceOriginal    decimal.Decimal
	ExchangeRate     *decimal.Decimal
	RoundingMethod   *string
	RoundingDigit    *int
	PriceFinal       int64
	VIPPriceFinal    *int64 `gorm:"column:vip_price_final"`
	SortOrder        int
	Specs            []*ProductSpec `gorm:"foreignKey:ProductID"`
	CreatedAt        time.Time
	ProposedBy       *string // NULL: a listed product
	Proposer         *User   `gorm:"foreignKey:ProposedBy"`
	BundleOpening    *string
	BundleMax        *int
}

// ProductSpec is a row of product_specs. The spec named "" is the product's
// default spec. OrderedQuantity is no column: the repository fills it from
// order_items.
type ProductSpec struct {
	ID               string `gorm:"primaryKey"`
	ProductID        string
	Name             string
	IsDefault        bool
	MaxQuantity      *int
	PerPersonLimit   *int
	ImageKey         string
	ExternalImageURL string
	SourceURL        string
	PriceOriginal    *decimal.Decimal
	PriceFinal       int64
	VIPPriceFinal    *int64 `gorm:"column:vip_price_final"`
	ProxyFeeFinal    int64
	VIPProxyFeeFinal *int64 `gorm:"column:vip_proxy_fee_final"`
	SortOrder        int
	OrderedQuantity  int `gorm:"-"`
	BundleQuantity   *int
}

type Order struct {
	ID                   string `gorm:"primaryKey"`
	GroupBuyID           string
	UserID               string
	User                 *User `gorm:"foreignKey:UserID"`
	ContactPlatform      string
	ContactHandle        string
	Note                 *string
	PickupType           *string // NULL until a pickup type is chosen
	ShippingFee          int64
	RecipientName        *string
	RecipientPhone       *string
	Address              *string
	StoreBrand           *string
	StoreName            *string
	PickupExternalURL    *string
	PickupExternalDoneAt *time.Time
	NoticeAgreedAt       *time.Time
	PickupCode           string
	Items                []*OrderItem `gorm:"foreignKey:OrderID"`
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

type OrderItem struct {
	ID        string `gorm:"primaryKey"`
	OrderID   string
	ProductID string
	SpecID    string
	Quantity  int
	UnitPrice *int64 // NULL until the price is fixed
	UnitFee   int64
	Status    string
	OrderedAt time.Time
	// BundleID is NULL for an ordinary line.
	BundleID       *string
	BundleFallback bool
}

// Payment is a row of payments: a member's record that they paid an order
// or a registration, exactly one of the two.
type Payment struct {
	ID             string `gorm:"primaryKey"`
	OrderID        *string
	RegistrationID *string
	Method         string
	AccountLast5   *string
	Amount         int64
	PaidAt         time.Time
	Status         string
	RejectReason   *string
	ConfirmedAt    *time.Time
	ConfirmedBy    *string
	RecordedBy     string
	CreatedAt      time.Time
}

// OrderAdjustment is an order_adjustments row (AJ-05).
type OrderAdjustment struct {
	ID        string `gorm:"primaryKey"`
	OrderID   string
	Label     string
	Amount    int64
	CreatedBy string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ToDomain maps an order_adjustments row.
func (a *OrderAdjustment) ToDomain() *groupbuy.Adjustment {
	return &groupbuy.Adjustment{ID: a.ID, OrderID: a.OrderID, Label: a.Label, Amount: a.Amount,
		CreatedBy: a.CreatedBy, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt}
}

// FromDomainAdjustment maps an adjustment to its row.
func FromDomainAdjustment(a *groupbuy.Adjustment) *OrderAdjustment {
	return &OrderAdjustment{ID: a.ID, OrderID: a.OrderID, Label: a.Label, Amount: a.Amount,
		CreatedBy: a.CreatedBy, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt}
}

// TrackingNumber is a tracking_numbers row with exactly one owner: GroupBuyID
// for an overseas number, OrderID for a domestic one.
type TrackingNumber struct {
	ID         string `gorm:"primaryKey"`
	GroupBuyID *string
	OrderID    *string
	Number     string
	Note       string
	CreatedBy  string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// ToDomain maps a tracking_numbers row.
func (n *TrackingNumber) ToDomain() *groupbuy.TrackingNumber {
	out := &groupbuy.TrackingNumber{ID: n.ID, Number: n.Number, Note: n.Note,
		CreatedBy: n.CreatedBy, CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt}
	if n.GroupBuyID != nil {
		out.GroupBuyID = *n.GroupBuyID
	}
	if n.OrderID != nil {
		out.OrderID = *n.OrderID
	}
	return out
}

// FromDomainTrackingNumber maps a tracking number to its row; the owner is
// the order when OrderID is set, else the group buy.
func FromDomainTrackingNumber(n *groupbuy.TrackingNumber) *TrackingNumber {
	out := &TrackingNumber{ID: n.ID, Number: n.Number, Note: n.Note,
		CreatedBy: n.CreatedBy, CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt}
	if n.OrderID != "" {
		out.OrderID = &n.OrderID
	} else {
		out.GroupBuyID = &n.GroupBuyID
	}
	return out
}

// Mappers

func (gb *GroupBuy) ToDomain() *groupbuy.GroupBuy {
	var managers []*user.User
	var managerIDs []string
	for _, m := range gb.Managers {
		managers = append(managers, m.ToDomain())
		managerIDs = append(managerIDs, m.ID)
	}

	var products []*groupbuy.Product
	for _, prod := range gb.Products {
		products = append(products, prod.ToDomain())
	}

	var options []*groupbuy.PickupOption
	for _, o := range gb.PickupOptions {
		options = append(options, o.ToDomain())
	}

	return &groupbuy.GroupBuy{
		ID:                     gb.ID,
		CreatorID:              gb.CreatorID,
		Creator:                gb.Creator.ToDomainValid(),
		ManagerIDs:             managerIDs,
		Managers:               managers,
		Title:                  gb.Title,
		Description:            gb.Description,
		CoverImageKey:          gb.CoverImageKey,
		Status:                 groupBuyStatusFromText(gb.Status),
		Deadline:               gb.Deadline,
		ArchivedAt:             gb.ArchivedAt,
		UnpaidRemindedAt:       gb.UnpaidRemindedAt,
		DiscordSet:             gb.DiscordSet,
		DiscordFailed:          gb.DiscordFailed,
		SourceCurrency:         gb.SourceCurrency,
		ExchangeRate:           gb.ExchangeRate,
		VIPExchangeRate:        gb.VIPExchangeRate,
		ActualExchangeRate:     gb.ActualExchangeRate,
		Rounding:               &groupbuy.RoundingConfig{Method: roundingMethodFromText(gb.RoundingMethod), Digit: gb.RoundingDigit},
		PricingMode:            pricingModeFromText(gb.PricingMode),
		NoticeText:             gb.NoticeText,
		ExpectedArrivalText:    gb.ExpectedArrivalText,
		PickupTiming:           pickupTimingFromText(gb.PickupTiming),
		PaymentTiming:          paymentTimingFromText(gb.PaymentTiming),
		PaymentTimingChangedAt: gb.PaymentTimingChangedAt,
		CashEnabled:            gb.PaymentCashEnabled,
		TransferEnabled:        gb.PaymentTransferEnabled,
		TransferInstructions:   gb.TransferInstructions,
		OrganizerContacts:      organizerContactsToDomain(gb.OrganizerContacts, gb.OrganizerContactVisibility),
		Visibility:             visibility.Visibility(gb.Visibility),
		ProposalsOpen:          gb.ProposalsOpen,
		ProposalPendingLimit:   gb.ProposalPendingLimit,
		ProxyFee:               proxyFeeToDomain(gb),
		PickupOptions:          options,
		Products:               products,
		CreatedAt:              gb.CreatedAt,
		UpdatedAt:              gb.UpdatedAt,
	}
}

// FromDomainGroupBuy maps a group buy and its pickup options. Products and
// managers are written by their own repository calls.
func FromDomainGroupBuy(gb *groupbuy.GroupBuy) *GroupBuy {
	method, digit := groupbuy.RoundingMethodUnspecified, 0
	if gb.Rounding != nil {
		method, digit = gb.Rounding.Method, gb.Rounding.Digit
	}
	var options []*PickupOption
	for _, o := range gb.PickupOptions {
		m := FromDomainPickupOption(o)
		m.GroupBuyID = gb.ID
		options = append(options, m)
	}
	return &GroupBuy{
		ID:                         gb.ID,
		CreatorID:                  gb.CreatorID,
		Title:                      gb.Title,
		Description:                gb.Description,
		CoverImageKey:              gb.CoverImageKey,
		Status:                     groupBuyStatusText(gb.Status),
		Deadline:                   gb.Deadline,
		ArchivedAt:                 gb.ArchivedAt,
		SourceCurrency:             gb.SourceCurrency,
		ExchangeRate:               gb.ExchangeRate,
		VIPExchangeRate:            gb.VIPExchangeRate,
		ActualExchangeRate:         gb.ActualExchangeRate,
		RoundingMethod:             roundingMethodText(method),
		RoundingDigit:              digit,
		PricingMode:                pricingModeText(gb.PricingMode),
		NoticeText:                 gb.NoticeText,
		ExpectedArrivalText:        gb.ExpectedArrivalText,
		PickupTiming:               pickupTimingText(gb.PickupTiming),
		PaymentTiming:              paymentTimingText(gb.PaymentTiming),
		PaymentTimingChangedAt:     gb.PaymentTimingChangedAt,
		PaymentCashEnabled:         gb.CashEnabled,
		PaymentTransferEnabled:     gb.TransferEnabled,
		TransferInstructions:       gb.TransferInstructions,
		OrganizerContacts:          organizerContactsFromDomain(gb.OrganizerContacts),
		OrganizerContactVisibility: organizerVisibilityFromDomain(gb.OrganizerContacts),
		Visibility:                 visibilityFromDomain(gb.Visibility),
		ProposalsOpen:              gb.ProposalsOpen,
		ProposalPendingLimit:       gb.ProposalPendingLimit,
		ProxyFeeKind:               proxyFeeKindText(gb.ProxyFee.Kind),
		ProxyFeeAmount:             proxyFeeAmount(gb.ProxyFee),
		ProxyFeePercent:            proxyFeePercent(gb.ProxyFee),
		PickupOptions:              options,
		CreatedAt:                  gb.CreatedAt,
		UpdatedAt:                  gb.UpdatedAt,
	}
}

func (o *PickupOption) ToDomain() *groupbuy.PickupOption {
	note := ""
	if o.Note != nil {
		note = *o.Note
	}
	return &groupbuy.PickupOption{
		ID:          o.ID,
		Type:        pickupTypeFromText(o.Type),
		Fee:         o.Fee,
		InfoMode:    pickupInfoModeFromText(o.InfoMode),
		ExternalURL: o.ExternalURL,
		Note:        note,
	}
}

func FromDomainPickupOption(o *groupbuy.PickupOption) *PickupOption {
	var note *string
	if o.Note != "" {
		n := o.Note
		note = &n
	}
	return &PickupOption{
		ID:          o.ID,
		Type:        PickupTypeText(o.Type),
		Fee:         o.Fee,
		InfoMode:    pickupInfoModeText(o.InfoMode),
		ExternalURL: o.ExternalURL,
		Note:        note,
	}
}

func (p *Product) ToDomain() *groupbuy.Product {
	var specs []*groupbuy.ProductSpec
	for _, sp := range p.Specs {
		specs = append(specs, &groupbuy.ProductSpec{
			ID: sp.ID, ProductID: sp.ProductID, Name: sp.Name, IsDefault: sp.IsDefault,
			MaxQuantity: sp.MaxQuantity, PerPersonLimit: sp.PerPersonLimit,
			ImageKey: sp.ImageKey, ExternalImageURL: sp.ExternalImageURL, SourceURL: sp.SourceURL,
			PriceOriginal: sp.PriceOriginal, PriceFinal: sp.PriceFinal, VIPPriceFinal: sp.VIPPriceFinal,
			ProxyFeeFinal: sp.ProxyFeeFinal, VIPProxyFeeFinal: sp.VIPProxyFeeFinal,
			SortOrder: sp.SortOrder, OrderedQuantity: sp.OrderedQuantity,
			BundleQuantity: sp.BundleQuantity,
		})
	}
	var rounding *groupbuy.RoundingConfig
	if p.RoundingMethod != nil && p.RoundingDigit != nil {
		rounding = &groupbuy.RoundingConfig{Method: roundingMethodFromText(*p.RoundingMethod), Digit: *p.RoundingDigit}
	}
	return &groupbuy.Product{
		ID:               p.ID,
		GroupBuyID:       p.GroupBuyID,
		Name:             p.Name,
		Description:      p.Description,
		ImageKey:         p.ImageKey,
		ExternalImageURL: p.ExternalImageURL,
		SourceURL:        p.SourceURL,
		PriceOriginal:    p.PriceOriginal,
		ExchangeRate:     p.ExchangeRate,
		PriceFinal:       p.PriceFinal,
		VIPPriceFinal:    p.VIPPriceFinal,
		Rounding:         rounding,
		SortOrder:        p.SortOrder,
		Specs:            specs,
		ProposedBy:       fromNullable(p.ProposedBy),
		Proposer:         p.Proposer.ToDomainValid(),
		BundleOpening:    groupbuy.BundleOpening(fromNullable(p.BundleOpening)),
		BundleMax:        maxOf(p.BundleMax),
	}
}

func FromDomainProduct(p *groupbuy.Product) *Product {
	var specs []*ProductSpec
	for i, sp := range p.Specs {
		row := FromDomainProductSpec(sp)
		row.SortOrder = i
		specs = append(specs, row)
	}
	var method *string
	var digit *int
	if p.Rounding != nil && p.Rounding.Method != groupbuy.RoundingMethodUnspecified {
		m, d := roundingMethodText(p.Rounding.Method), p.Rounding.Digit
		method, digit = &m, &d
	}
	return &Product{
		ID:               p.ID,
		GroupBuyID:       p.GroupBuyID,
		Name:             p.Name,
		Description:      p.Description,
		ImageKey:         p.ImageKey,
		ExternalImageURL: p.ExternalImageURL,
		SourceURL:        p.SourceURL,
		PriceOriginal:    p.PriceOriginal,
		ExchangeRate:     p.ExchangeRate,
		RoundingMethod:   method,
		RoundingDigit:    digit,
		PriceFinal:       p.PriceFinal,
		VIPPriceFinal:    p.VIPPriceFinal,
		SortOrder:        p.SortOrder,
		Specs:            specs,
		ProposedBy:       nullable(p.ProposedBy),
		BundleOpening:    nullable(string(p.BundleOpening)),
		BundleMax:        bundleMax(p),
	}
}

// FromDomainProductSpec is the row of a spec; is_default follows the name.
func FromDomainProductSpec(sp *groupbuy.ProductSpec) *ProductSpec {
	return &ProductSpec{
		ID: sp.ID, ProductID: sp.ProductID, Name: sp.Name, IsDefault: sp.Name == "",
		MaxQuantity: sp.MaxQuantity, PerPersonLimit: sp.PerPersonLimit,
		ImageKey: sp.ImageKey, ExternalImageURL: sp.ExternalImageURL, SourceURL: sp.SourceURL,
		PriceOriginal: sp.PriceOriginal, PriceFinal: sp.PriceFinal, VIPPriceFinal: sp.VIPPriceFinal,
		ProxyFeeFinal: sp.ProxyFeeFinal, VIPProxyFeeFinal: sp.VIPProxyFeeFinal,
		SortOrder:      sp.SortOrder,
		BundleQuantity: sp.BundleQuantity,
	}
}

// maxOf is the bundle_max column; NULL (no bundle) is 0.
func maxOf(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}

// bundleMax is the column of a product: NULL outside a bundle.
func bundleMax(p *groupbuy.Product) *int {
	if !p.IsBundle() {
		return nil
	}
	return &p.BundleMax
}

// GroupBuyStatusText maps a status to the status column. Unspecified is
// stored as draft.
func GroupBuyStatusText(s groupbuy.GroupBuyStatus) string { return groupBuyStatusText(s) }

func groupBuyStatusText(s groupbuy.GroupBuyStatus) string { return s.Text() }

func groupBuyStatusFromText(s string) groupbuy.GroupBuyStatus { return lifecycle.FromText(s) }

// roundingMethodText maps a rounding method to the column. Unspecified is
// stored as floor, the method price conversion falls back to.
func roundingMethodText(m groupbuy.RoundingMethod) string {
	switch m {
	case groupbuy.RoundingMethodCeil:
		return "ceil"
	case groupbuy.RoundingMethodRound:
		return "round"
	default:
		return "floor"
	}
}

func roundingMethodFromText(s string) groupbuy.RoundingMethod {
	switch s {
	case "ceil":
		return groupbuy.RoundingMethodCeil
	case "round":
		return groupbuy.RoundingMethodRound
	default:
		return groupbuy.RoundingMethodFloor
	}
}

func pricingModeText(m groupbuy.PricingMode) string {
	if m == groupbuy.PricingModeWholeOrder {
		return "whole_order"
	}
	return "per_item"
}

func pricingModeFromText(s string) groupbuy.PricingMode {
	if s == "whole_order" {
		return groupbuy.PricingModeWholeOrder
	}
	return groupbuy.PricingModePerItem
}

func pickupTimingText(t groupbuy.PickupTiming) string {
	if t == groupbuy.PickupTimingAtArrival {
		return "at_arrival"
	}
	return "at_order"
}

func pickupTimingFromText(s string) groupbuy.PickupTiming {
	if s == "at_arrival" {
		return groupbuy.PickupTimingAtArrival
	}
	return groupbuy.PickupTimingAtOrder
}

func paymentTimingText(t groupbuy.PaymentTiming) string {
	if t == groupbuy.PaymentTimingAtDelivery {
		return "at_delivery"
	}
	return "at_order"
}

func paymentTimingFromText(s string) groupbuy.PaymentTiming {
	if s == "at_delivery" {
		return groupbuy.PaymentTimingAtDelivery
	}
	return groupbuy.PaymentTimingAtOrder
}

// PickupTypeText maps a pickup type to the pickup_options.type column.
func PickupTypeText(t groupbuy.PickupType) string {
	switch t {
	case groupbuy.PickupTypeHome:
		return "home"
	case groupbuy.PickupTypeStore:
		return "store"
	default:
		return "self"
	}
}

func pickupTypeFromText(s string) groupbuy.PickupType {
	switch s {
	case "home":
		return groupbuy.PickupTypeHome
	case "store":
		return groupbuy.PickupTypeStore
	default:
		return groupbuy.PickupTypeSelf
	}
}

func pickupInfoModeText(m groupbuy.PickupInfoMode) string {
	if m == groupbuy.PickupInfoModeExternalLink {
		return "external_link"
	}
	return "collect"
}

func pickupInfoModeFromText(s string) groupbuy.PickupInfoMode {
	if s == "external_link" {
		return groupbuy.PickupInfoModeExternalLink
	}
	return groupbuy.PickupInfoModeCollect
}

// Order Mappers
func (o *Order) ToDomain() *groupbuy.Order {
	var items []*groupbuy.OrderItem
	for _, i := range o.Items {
		items = append(items, &groupbuy.OrderItem{
			ID: i.ID, OrderID: i.OrderID, ProductID: i.ProductID, SpecID: i.SpecID, Quantity: i.Quantity,
			UnitPrice: i.UnitPrice, UnitFee: i.UnitFee, Status: groupbuy.OrderItemStatus(i.Status), OrderedAt: i.OrderedAt,
			BundleID: fromNullable(i.BundleID), BundleFallback: i.BundleFallback,
		})
	}
	pickup := groupbuy.PickupTypeUnspecified
	if o.PickupType != nil {
		pickup = pickupTypeFromText(*o.PickupType)
	}
	return &groupbuy.Order{
		ID:                   o.ID,
		GroupBuyID:           o.GroupBuyID,
		UserID:               o.UserID,
		User:                 o.User.ToDomainValid(),
		ContactPlatform:      o.ContactPlatform,
		ContactHandle:        o.ContactHandle,
		Note:                 fromNullable(o.Note),
		PickupType:           pickup,
		ShippingFee:          o.ShippingFee,
		RecipientName:        fromNullable(o.RecipientName),
		RecipientPhone:       fromNullable(o.RecipientPhone),
		Address:              fromNullable(o.Address),
		StoreBrand:           fromNullable(o.StoreBrand),
		StoreName:            fromNullable(o.StoreName),
		PickupExternalURL:    fromNullable(o.PickupExternalURL),
		PickupExternalDoneAt: o.PickupExternalDoneAt,
		NoticeAgreedAt:       o.NoticeAgreedAt,
		PickupCode:           o.PickupCode,
		Items:                items,
		CreatedAt:            o.CreatedAt,
		UpdatedAt:            o.UpdatedAt,
	}
}

// FromDomainOrderItem maps an order item to an order_items row.
func FromDomainOrderItem(i *groupbuy.OrderItem) *OrderItem {
	return &OrderItem{
		ID: i.ID, OrderID: i.OrderID, ProductID: i.ProductID, SpecID: i.SpecID, Quantity: i.Quantity,
		UnitPrice: i.UnitPrice, UnitFee: i.UnitFee, Status: string(i.Status), OrderedAt: i.OrderedAt,
		BundleID: nullable(i.BundleID), BundleFallback: i.BundleFallback,
	}
}

func FromDomainOrder(o *groupbuy.Order) *Order {
	var items []*OrderItem
	for _, i := range o.Items {
		items = append(items, FromDomainOrderItem(i))
	}
	var pickup *string
	if o.PickupType != groupbuy.PickupTypeUnspecified {
		text := PickupTypeText(o.PickupType)
		pickup = &text
	}
	return &Order{
		ID:                   o.ID,
		GroupBuyID:           o.GroupBuyID,
		UserID:               o.UserID,
		ContactPlatform:      o.ContactPlatform,
		ContactHandle:        o.ContactHandle,
		Note:                 nullable(o.Note),
		PickupType:           pickup,
		ShippingFee:          o.ShippingFee,
		RecipientName:        nullable(o.RecipientName),
		RecipientPhone:       nullable(o.RecipientPhone),
		Address:              nullable(o.Address),
		StoreBrand:           nullable(o.StoreBrand),
		StoreName:            nullable(o.StoreName),
		PickupExternalURL:    nullable(o.PickupExternalURL),
		PickupExternalDoneAt: o.PickupExternalDoneAt,
		NoticeAgreedAt:       o.NoticeAgreedAt,
		PickupCode:           o.PickupCode,
		Items:                items,
		CreatedAt:            o.CreatedAt,
		UpdatedAt:            o.UpdatedAt,
	}
}

// Helper for User
func (u *User) ToDomainValid() *user.User {
	if u == nil {
		return nil
	}
	return u.ToDomain()
}

// ToDomain maps a payments row to a payment record.
func (p *Payment) ToDomain() *payment.Record {
	return &payment.Record{
		ID:             p.ID,
		OrderID:        fromNullable(p.OrderID),
		RegistrationID: fromNullable(p.RegistrationID),
		Method:         payment.Method(p.Method),
		AccountLast5:   fromNullable(p.AccountLast5),
		Amount:         p.Amount,
		PaidAt:         p.PaidAt,
		Status:         payment.RecordStatus(p.Status),
		RejectReason:   fromNullable(p.RejectReason),
		ConfirmedAt:    p.ConfirmedAt,
		ConfirmedBy:    fromNullable(p.ConfirmedBy),
		RecordedBy:     p.RecordedBy,
		CreatedAt:      p.CreatedAt,
	}
}

// FromDomainPayment maps a payment record to a payments row; empty strings
// are stored as NULL.
func FromDomainPayment(r *payment.Record) *Payment {
	return &Payment{
		ID:             r.ID,
		OrderID:        nullable(r.OrderID),
		RegistrationID: nullable(r.RegistrationID),
		Method:         string(r.Method),
		AccountLast5:   nullable(r.AccountLast5),
		Amount:         r.Amount,
		PaidAt:         r.PaidAt,
		Status:         string(r.Status),
		RejectReason:   nullable(r.RejectReason),
		ConfirmedAt:    r.ConfirmedAt,
		ConfirmedBy:    nullable(r.ConfirmedBy),
		RecordedBy:     r.RecordedBy,
		CreatedAt:      r.CreatedAt,
	}
}

// GroupBuyCost is a group_buy_costs row (A-9).
type GroupBuyCost struct {
	ID               string `gorm:"primaryKey"`
	GroupBuyID       string
	Kind             string
	Name             string
	Amount           decimal.Decimal
	Currency         string
	Shared           bool
	SplitMethod      string
	ShareConfirmedAt *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// ToDomain maps a group_buy_costs row, without its shares.
func (c *GroupBuyCost) ToDomain() *groupbuy.Cost {
	return &groupbuy.Cost{ID: c.ID, GroupBuyID: c.GroupBuyID, Kind: groupbuy.CostKind(c.Kind), Name: c.Name,
		Amount: c.Amount, Currency: c.Currency, Shared: c.Shared, SplitMethod: groupbuy.SplitMethod(c.SplitMethod),
		ShareConfirmedAt: c.ShareConfirmedAt, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
}

// FromDomainCost maps a cost to its row.
func FromDomainCost(c *groupbuy.Cost) *GroupBuyCost {
	return &GroupBuyCost{ID: c.ID, GroupBuyID: c.GroupBuyID, Kind: string(c.Kind), Name: c.Name,
		Amount: c.Amount, Currency: c.Currency, Shared: c.Shared, SplitMethod: string(c.SplitMethod),
		ShareConfirmedAt: c.ShareConfirmedAt, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
}

// CostShare is a cost_shares row.
type CostShare struct {
	CostID  string `gorm:"primaryKey"`
	OrderID string `gorm:"primaryKey"`
	Amount  int64
}

// proxyFeeKindText is the proxy_fee_kind column. A group buy no code set a
// fee on charges none.
func proxyFeeKindText(k groupbuy.ProxyFeeKind) string {
	switch k {
	case groupbuy.ProxyFeeKindFixed:
		return "fixed"
	case groupbuy.ProxyFeeKindPercent:
		return "percent"
	default:
		return "none"
	}
}

func proxyFeeAmount(f groupbuy.ProxyFee) *int64 {
	if f.Kind != groupbuy.ProxyFeeKindFixed {
		return nil
	}
	return &f.Amount
}

func proxyFeePercent(f groupbuy.ProxyFee) *decimal.Decimal {
	if f.Kind != groupbuy.ProxyFeeKindPercent {
		return nil
	}
	return &f.Percent
}

func proxyFeeToDomain(gb *GroupBuy) groupbuy.ProxyFee {
	switch {
	case gb.ProxyFeeKind == "fixed" && gb.ProxyFeeAmount != nil:
		return groupbuy.ProxyFee{Kind: groupbuy.ProxyFeeKindFixed, Amount: *gb.ProxyFeeAmount}
	case gb.ProxyFeeKind == "percent" && gb.ProxyFeePercent != nil:
		return groupbuy.ProxyFee{Kind: groupbuy.ProxyFeeKindPercent, Percent: *gb.ProxyFeePercent}
	default:
		return groupbuy.ProxyFee{}
	}
}
