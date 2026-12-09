package model

import (
	"time"
)

// Event is a row of events, in the shape of docs/wayfinder/impl/schema.sql.
type Event struct {
	ID                     string `gorm:"primaryKey"`
	CreatorID              string
	Creator                *User `gorm:"foreignKey:CreatorID"`
	Title                  string
	Description            *string
	CoverImageKey          *string
	Status                 string
	StartTime              time.Time
	EndTime                time.Time
	Location               string
	RegistrationDeadline   *time.Time
	AllowModification      bool
	NoticeText             *string
	PaymentCashEnabled     bool
	PaymentTransferEnabled bool
	TransferInstructions   *string
	CreatedAt              time.Time
	UpdatedAt              time.Time
	Managers               []*User          `gorm:"many2many:event_managers;"`
	Items                  []*EventItem     `gorm:"foreignKey:EventID"`
	Discounts              []*EventDiscount `gorm:"foreignKey:EventID"`
}

// EventDiscount is a row of event_discounts: pick at least MinDistinctItems
// different items and the registration gets DiscountAmount off.
type EventDiscount struct {
	ID               string `gorm:"primaryKey"`
	EventID          string
	MinDistinctItems int32
	DiscountAmount   int64
}

type EventItem struct {
	ID              string `gorm:"primaryKey"`
	EventID         string
	Name            string
	Price           int64
	StartTime       *time.Time
	EndTime         *time.Time
	MinParticipants *int32
	MaxParticipants *int32
	AllowMultiple   bool
	SortOrder       int32
}

type Registration struct {
	ID              string `gorm:"primaryKey"`
	EventID         string
	UserID          string
	ContactPlatform string
	ContactHandle   string
	Note            *string
	DiscountAmount  int64
	NoticeAgreedAt  *time.Time
	CheckinCode     string
	CreatedAt       time.Time
	UpdatedAt       time.Time
	Items           []*RegistrationItem `gorm:"foreignKey:RegistrationID"`
	User            *User               `gorm:"foreignKey:UserID"`
}

// RegistrationItem is a row of registration_items; its key is the pair
// (registration, event item).
type RegistrationItem struct {
	RegistrationID   string `gorm:"primaryKey"`
	EventItemID      string `gorm:"primaryKey"`
	Quantity         int32
	UnitPrice        int64
	AttendedQuantity int32
	AttendedAt       *time.Time
	AttendedBy       *string
}
