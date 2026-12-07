package model

import (
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// GroupBuy is a row of group_buys (work item 2-1 shape). Columns the old
// group buy RPCs have no use for (pricing mode, notice, timings, payment
// methods...) are left to their database defaults until work item 2-3.
type GroupBuy struct {
	ID             string `gorm:"primaryKey"`
	CreatorID      string
	Creator        *User   `gorm:"foreignKey:CreatorID"`
	Managers       []*User `gorm:"many2many:group_buy_managers;"`
	Title          string
	Description    string
	CoverImageKey  string
	Status         string
	Deadline       *time.Time
	SourceCurrency string
	ExchangeRate   float64
	RoundingMethod string
	RoundingDigit  int
	Products       []*Product `gorm:"foreignKey:GroupBuyID"`
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Product is a row of products. A NULL exchange rate or rounding means the
// group buy's. ExternalImageURL holds the old image URL until work item 2-9.
type Product struct {
	ID               string `gorm:"primaryKey"`
	GroupBuyID       string
	Name             string
	Description      string
	ExternalImageURL string
	PriceOriginal    WholeNumeric
	ExchangeRate     *float64
	RoundingMethod   *string
	RoundingDigit    *int
	PriceFinal       int64
	SortOrder        int
	Specs            []*ProductSpec `gorm:"foreignKey:ProductID"`
	CreatedAt        time.Time
}

// ProductSpec is a row of product_specs. The spec named "" is the product's
// default spec. MaxQuantity is the per-spec cap (it moved here from
// products); the old product RPCs neither read nor write it.
type ProductSpec struct {
	ID          string `gorm:"primaryKey"`
	ProductID   string
	Name        string
	IsDefault   bool
	MaxQuantity *int
	SortOrder   int
}

type Order struct {
	ID                  string `gorm:"primaryKey"`
	GroupBuyID          string
	UserID              string
	TotalAmount         int64
	PaymentStatus       int
	ContactInfo         string
	ShippingAddress     string
	PaymentMethod       string
	PaymentAccountLast5 string
	PaidAt              *time.Time
	PaymentAmount       int64
	Items               []*OrderItem `gorm:"foreignKey:OrderID"`
	ShippingMethodID    *string      // NULL when no shipping method is chosen
	ShippingFee         int64
	Note                string
	CreatedAt           time.Time
}

type OrderItem struct {
	ID          string `gorm:"primaryKey"`
	OrderID     string
	ProductID   string
	SpecID      *string // NULL for a product without specs
	Quantity    int
	Status      int
	ProductName string
	SpecName    string
	Price       int64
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

	return &groupbuy.GroupBuy{
		ID:             gb.ID,
		Title:          gb.Title,
		Description:    gb.Description,
		CoverImage:     gb.CoverImageKey,
		Status:         groupBuyStatusFromText(gb.Status),
		ExchangeRate:   gb.ExchangeRate,
		Rounding:       &groupbuy.RoundingConfig{Method: roundingMethodFromText(gb.RoundingMethod), Digit: gb.RoundingDigit},
		CreatorID:      gb.CreatorID,
		Creator:        gb.Creator.ToDomainValid(),
		ManagerIDs:     managerIDs,
		Managers:       managers,
		Products:       products,
		CreatedAt:      gb.CreatedAt,
		Deadline:       gb.Deadline,
		SourceCurrency: gb.SourceCurrency,
		// ShippingConfigs has no column any more (pickup_options replaces
		// it in work item 2-3): it reads as empty.
	}
}

func FromDomainGroupBuy(gb *groupbuy.GroupBuy) *GroupBuy {
	// ManagerIDs is the only source of the stored managers. Managers is
	// read-side data filled by GetByID; merging it back in would undo a
	// removal made through ManagerIDs.
	var managers []*User
	for _, id := range gb.ManagerIDs {
		managers = append(managers, &User{ID: id})
	}

	var products []*Product
	for i, prod := range gb.Products {
		m := FromDomainProduct(prod)
		m.SortOrder = i
		products = append(products, m)
	}

	method, digit := groupbuy.RoundingMethodUnspecified, 0
	if gb.Rounding != nil {
		method, digit = gb.Rounding.Method, gb.Rounding.Digit
	}

	// ShippingConfigs is not stored (see ToDomain).
	return &GroupBuy{
		ID:             gb.ID,
		Title:          gb.Title,
		Description:    gb.Description,
		CoverImageKey:  gb.CoverImage,
		Status:         groupBuyStatusText(gb.Status),
		ExchangeRate:   gb.ExchangeRate,
		RoundingMethod: roundingMethodText(method),
		RoundingDigit:  digit,
		SourceCurrency: gb.SourceCurrency,
		CreatorID:      gb.CreatorID,
		Managers:       managers,
		Products:       products,
		CreatedAt:      gb.CreatedAt,
		Deadline:       gb.Deadline,
	}
}

func (p *Product) ToDomain() *groupbuy.Product {
	var specs []*groupbuy.ProductSpec
	for _, sp := range p.Specs {
		specs = append(specs, &groupbuy.ProductSpec{ID: sp.ID, ProductID: sp.ProductID, Name: sp.Name})
	}
	var rate float64
	if p.ExchangeRate != nil {
		rate = *p.ExchangeRate
	}
	var rounding *groupbuy.RoundingConfig
	if p.RoundingMethod != nil && p.RoundingDigit != nil {
		rounding = &groupbuy.RoundingConfig{Method: roundingMethodFromText(*p.RoundingMethod), Digit: *p.RoundingDigit}
	}
	return &groupbuy.Product{
		ID:            p.ID,
		GroupBuyID:    p.GroupBuyID,
		Name:          p.Name,
		Description:   p.Description,
		ImageURL:      p.ExternalImageURL,
		PriceOriginal: int64(p.PriceOriginal),
		ExchangeRate:  rate,
		PriceFinal:    p.PriceFinal,
		Rounding:      rounding,
		Specs:         specs,
		// MaxQuantity moved to the specs; the old product RPCs read it as 0.
	}
}

func FromDomainProduct(p *groupbuy.Product) *Product {
	var specs []*ProductSpec
	for i, sp := range p.Specs {
		specs = append(specs, &ProductSpec{ID: sp.ID, ProductID: sp.ProductID, Name: sp.Name, IsDefault: sp.Name == "", SortOrder: i})
	}
	var rate *float64
	if p.ExchangeRate > 0 {
		r := p.ExchangeRate
		rate = &r
	}
	var method *string
	var digit *int
	if p.Rounding != nil && p.Rounding.Method != groupbuy.RoundingMethodUnspecified {
		m, d := roundingMethodText(p.Rounding.Method), p.Rounding.Digit
		method, digit = &m, &d
	}
	// MaxQuantity is not stored on the product any more (see ToDomain).
	return &Product{
		ID:               p.ID,
		GroupBuyID:       p.GroupBuyID,
		Name:             p.Name,
		Description:      p.Description,
		ExternalImageURL: p.ImageURL,
		PriceOriginal:    WholeNumeric(p.PriceOriginal),
		ExchangeRate:     rate,
		RoundingMethod:   method,
		RoundingDigit:    digit,
		PriceFinal:       p.PriceFinal,
		Specs:            specs,
	}
}

// groupBuyStatusText maps the old numeric status to the status column.
// Unspecified is stored as draft.
func groupBuyStatusText(s groupbuy.GroupBuyStatus) string {
	switch s {
	case groupbuy.GroupBuyStatusActive:
		return "open"
	case groupbuy.GroupBuyStatusEnded:
		return "closed"
	case groupbuy.GroupBuyStatusArchived:
		return "archived"
	default:
		return "draft"
	}
}

func groupBuyStatusFromText(s string) groupbuy.GroupBuyStatus {
	switch s {
	case "open":
		return groupbuy.GroupBuyStatusActive
	case "closed":
		return groupbuy.GroupBuyStatusEnded
	case "archived":
		return groupbuy.GroupBuyStatusArchived
	default:
		return groupbuy.GroupBuyStatusDraft
	}
}

// roundingMethodText maps the old numeric rounding method to the column.
// Unspecified is stored as floor, the method the old price calculation
// falls back to.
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

// Order Mappers
func (o *Order) ToDomain() *groupbuy.Order {
	var items []*groupbuy.OrderItem
	for _, i := range o.Items {
		items = append(items, &groupbuy.OrderItem{
			ID: i.ID, OrderID: i.OrderID, ProductID: i.ProductID, SpecID: fromNullable(i.SpecID), Quantity: i.Quantity, Status: groupbuy.OrderItemStatus(i.Status),
			ProductName: i.ProductName, SpecName: i.SpecName, Price: i.Price,
		})
	}
	return &groupbuy.Order{
		ID:              o.ID,
		GroupBuyID:      o.GroupBuyID,
		UserID:          o.UserID,
		TotalAmount:     o.TotalAmount,
		PaymentStatus:   groupbuy.PaymentStatus(o.PaymentStatus),
		ContactInfo:     o.ContactInfo,
		ShippingAddress: o.ShippingAddress,
		PaymentInfo: &groupbuy.PaymentInfo{
			Method:       o.PaymentMethod,
			AccountLast5: o.PaymentAccountLast5,
			PaidAt:       o.PaidAt,
			Amount:       o.PaymentAmount,
		},
		Items:            items,
		ShippingMethodID: fromNullable(o.ShippingMethodID),
		ShippingFee:      o.ShippingFee,
		Note:             o.Note,
		CreatedAt:        o.CreatedAt,
	}
}

func FromDomainOrder(o *groupbuy.Order) *Order {
	var items []*OrderItem
	for _, i := range o.Items {
		items = append(items, &OrderItem{
			ID: i.ID, OrderID: i.OrderID, ProductID: i.ProductID, SpecID: nullable(i.SpecID), Quantity: i.Quantity, Status: int(i.Status),
			ProductName: i.ProductName, SpecName: i.SpecName, Price: i.Price,
		})
	}

	var method, account string
	var paidAt *time.Time
	var amount int64
	if o.PaymentInfo != nil {
		method = o.PaymentInfo.Method
		account = o.PaymentInfo.AccountLast5
		paidAt = o.PaymentInfo.PaidAt
		amount = o.PaymentInfo.Amount
	}

	return &Order{
		ID:                  o.ID,
		GroupBuyID:          o.GroupBuyID,
		UserID:              o.UserID,
		TotalAmount:         o.TotalAmount,
		PaymentStatus:       int(o.PaymentStatus),
		ContactInfo:         o.ContactInfo,
		ShippingAddress:     o.ShippingAddress,
		PaymentMethod:       method,
		PaymentAccountLast5: account,
		PaidAt:              paidAt,
		PaymentAmount:       amount,
		Items:               items,
		ShippingMethodID:    nullable(o.ShippingMethodID),
		ShippingFee:         o.ShippingFee,
		Note:                o.Note,
		CreatedAt:           o.CreatedAt,
	}
}

// Helper for User
func (u *User) ToDomainValid() *user.User {
	if u == nil {
		return nil
	}
	return u.ToDomain()
}
