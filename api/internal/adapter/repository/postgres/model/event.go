package model

import (
	"time"

	"github.com/lib/pq"
)

type Event struct {
	ID                   string `gorm:"primaryKey"`
	Title                string
	Description          string
	CoverImage           string `gorm:"column:cover_image_url"`
	Status               int
	StartTime            time.Time
	EndTime              time.Time
	RegistrationDeadline time.Time
	Location             string
	CreatorID            string
	Creator              *User           `gorm:"foreignKey:CreatorID"`
	Managers             []*User         `gorm:"many2many:event_managers;"`
	PaymentMethods       pq.StringArray  `gorm:"type:text[]"`
	Items                []*EventItem    `gorm:"foreignKey:EventID"`
	Discounts            []*DiscountRule `gorm:"foreignKey:EventID"`
	AllowException       bool            `gorm:"column:allow_modification"`
}

type DiscountRule struct {
	ID               string `gorm:"primaryKey"`
	EventID          string
	MinQuantity      int32
	MinDistinctItems int32
	DiscountAmount   int64
}

type EventItem struct {
	ID              string `gorm:"primaryKey"`
	EventID         string
	Name            string
	Price           int64
	MinParticipants int32
	MaxParticipants int32
	StartTime       *time.Time
	EndTime         *time.Time
	AllowMultiple   bool `gorm:"column:allow_multiple"`
}

type Registration struct {
	ID              string `gorm:"primaryKey"`
	EventID         string
	UserID          string
	Status          int
	PaymentStatus   int
	ContactInfo     string
	Notes           string
	TotalAmount     int64
	DiscountApplied int64
	SelectedItems   []*RegistrationItem `gorm:"foreignKey:RegistrationID"`
	User            *User               `gorm:"foreignKey:UserID"`
}

type RegistrationItem struct {
	ID             string `gorm:"primaryKey"` // Need ID for DB even if not in Domain explicitly? Domain uses value object style?
	RegistrationID string
	EventItemID    string
	Quantity       int
}
