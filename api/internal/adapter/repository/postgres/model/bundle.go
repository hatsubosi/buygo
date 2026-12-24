package model

import (
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// Bundle is a row of bundles.
type Bundle struct {
	ID         string `gorm:"primaryKey"`
	ProductID  string
	Number     int
	OwnerID    string
	SelfOpened bool
	CreatedAt  time.Time
	SettledAt  *time.Time
	OrderedAt  *time.Time
	FailedAt   *time.Time
}

// ToDomain maps the row; what is held in it is read separately.
func (b *Bundle) ToDomain() *groupbuy.Bundle {
	return &groupbuy.Bundle{ID: b.ID, ProductID: b.ProductID, Number: b.Number, OwnerID: b.OwnerID,
		SelfOpened: b.SelfOpened, CreatedAt: b.CreatedAt, SettledAt: b.SettledAt, OrderedAt: b.OrderedAt,
		FailedAt: b.FailedAt, Claimed: map[string]int{}}
}

// FromDomainBundle maps a new bundle to its row.
func FromDomainBundle(b *groupbuy.Bundle) *Bundle {
	return &Bundle{ID: b.ID, ProductID: b.ProductID, Number: b.Number, OwnerID: b.OwnerID,
		SelfOpened: b.SelfOpened, CreatedAt: b.CreatedAt, SettledAt: b.SettledAt, OrderedAt: b.OrderedAt,
		FailedAt: b.FailedAt}
}
