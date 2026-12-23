package model

import (
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/visibility"
)

// Event is a row of events, in the shape of docs/schema.sql.
type Event struct {
	ID                   string `gorm:"primaryKey"`
	CreatorID            string
	Creator              *User `gorm:"foreignKey:CreatorID"`
	Title                string
	Description          *string
	CoverImageKey        *string
	Status               string
	StartTime            time.Time
	EndTime              time.Time
	Location             string
	RegistrationDeadline *time.Time
	ArchivedAt           *time.Time
	UnpaidRemindedAt     *time.Time `gorm:"->"` // written only by RemindUnpaid
	// Read only when one row is loaded with its flags (webhookFlags): the
	// webhook address itself has no field (NT-25).
	DiscordSet                 bool `gorm:"->;-:migration"`
	DiscordFailed              bool `gorm:"->;-:migration"`
	AllowModification          bool
	NoticeText                 *string
	PaymentCashEnabled         bool
	PaymentTransferEnabled     bool
	TransferInstructions       *string
	OrganizerContacts          []OrganizerContact `gorm:"serializer:json"`
	OrganizerContactVisibility string
	Visibility                 string
	TimeZone                   string
	CreatedAt                  time.Time
	UpdatedAt                  time.Time
	Managers                   []*User          `gorm:"many2many:event_managers;"`
	Items                      []*EventItem     `gorm:"foreignKey:EventID"`
	Discounts                  []*EventDiscount `gorm:"foreignKey:EventID"`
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
	UserID          *string // NULL for a walk-in
	WalkInName      *string // NULL for a member; "" is a cleared name
	ContactPlatform *string
	ContactHandle   *string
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
	AttendedByUser   *User `gorm:"foreignKey:AttendedBy"`
}

// ToDomain converts the row with its preloaded items and user; payments
// are added by the repository.
func (m *Registration) ToDomain() *event.Registration {
	r := &event.Registration{
		ID: m.ID, EventID: m.EventID, UserID: deref(m.UserID), WalkInName: deref(m.WalkInName),
		ContactPlatform: deref(m.ContactPlatform), ContactHandle: deref(m.ContactHandle), Note: deref(m.Note),
		DiscountAmount: m.DiscountAmount, NoticeAgreedAt: m.NoticeAgreedAt, CheckinCode: m.CheckinCode,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
	if m.User != nil {
		r.User = m.User.ToDomain()
	}
	for _, it := range m.Items {
		line := &event.RegistrationItem{EventItemID: it.EventItemID, Quantity: int(it.Quantity), UnitPrice: it.UnitPrice,
			AttendedQuantity: int(it.AttendedQuantity), AttendedAt: it.AttendedAt}
		if it.AttendedByUser != nil {
			line.AttendedBy = it.AttendedByUser.ToDomain()
		}
		r.Items = append(r.Items, line)
	}
	return r
}

// FromDomainRegistration is the registrations row of r, without items.
func FromDomainRegistration(r *event.Registration) *Registration {
	m := &Registration{
		ID: r.ID, EventID: r.EventID, Note: nonEmpty(r.Note),
		DiscountAmount: r.DiscountAmount, NoticeAgreedAt: r.NoticeAgreedAt, CheckinCode: r.CheckinCode,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if r.WalkIn() {
		// The name is stored even when empty (a cleared one): it is NULL
		// exactly for members. A walk-in has no contact.
		name := r.WalkInName
		m.WalkInName = &name
		return m
	}
	userID, platform, handle := r.UserID, r.ContactPlatform, r.ContactHandle
	m.UserID, m.ContactPlatform, m.ContactHandle = &userID, &platform, &handle
	return m
}

// ToDomain converts the row with what was preloaded; registered quantities
// are filled in by the repository.
func (m *Event) ToDomain() *event.Event {
	ev := &event.Event{
		ID: m.ID, CreatorID: m.CreatorID, Title: m.Title, Description: deref(m.Description),
		CoverImageKey: deref(m.CoverImageKey), Status: lifecycle.FromText(m.Status),
		StartTime: m.StartTime, EndTime: m.EndTime, Location: m.Location, TimeZone: m.TimeZone,
		RegistrationDeadline: m.RegistrationDeadline, AllowModification: m.AllowModification,
		NoticeText: deref(m.NoticeText), CashEnabled: m.PaymentCashEnabled,
		TransferEnabled: m.PaymentTransferEnabled, TransferInstructions: deref(m.TransferInstructions),
		OrganizerContacts: organizerContactsToDomain(m.OrganizerContacts, m.OrganizerContactVisibility),
		Visibility:        visibility.Visibility(m.Visibility),
		UnpaidRemindedAt:  m.UnpaidRemindedAt,
		DiscordSet:        m.DiscordSet,
		DiscordFailed:     m.DiscordFailed,
		ArchivedAt:        m.ArchivedAt, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
	if m.Creator != nil {
		ev.Creator = m.Creator.ToDomain()
	}
	for _, u := range m.Managers {
		ev.ManagerIDs = append(ev.ManagerIDs, u.ID)
		ev.Managers = append(ev.Managers, u.ToDomain())
	}
	for _, it := range m.Items {
		ev.Items = append(ev.Items, it.ToDomain())
	}
	for _, d := range m.Discounts {
		ev.Discounts = append(ev.Discounts, &event.Discount{ID: d.ID, MinDistinctItems: int(d.MinDistinctItems), DiscountAmount: d.DiscountAmount})
	}
	return ev
}

// FromDomainEvent is the events row of ev, without its children.
func FromDomainEvent(ev *event.Event) *Event {
	return &Event{
		ID: ev.ID, CreatorID: ev.CreatorID, Title: ev.Title, Description: nonEmpty(ev.Description),
		CoverImageKey: nonEmpty(ev.CoverImageKey), Status: ev.Status.Text(),
		StartTime: ev.StartTime, EndTime: ev.EndTime, Location: ev.Location, TimeZone: ev.TimeZone,
		RegistrationDeadline: ev.RegistrationDeadline, AllowModification: ev.AllowModification,
		NoticeText: nonEmpty(ev.NoticeText), PaymentCashEnabled: ev.CashEnabled,
		PaymentTransferEnabled: ev.TransferEnabled, TransferInstructions: nonEmpty(ev.TransferInstructions),
		OrganizerContacts: organizerContactsFromDomain(ev.OrganizerContacts), OrganizerContactVisibility: organizerVisibilityFromDomain(ev.OrganizerContacts),
		Visibility: visibilityFromDomain(ev.Visibility),
		ArchivedAt: ev.ArchivedAt, CreatedAt: ev.CreatedAt, UpdatedAt: ev.UpdatedAt,
	}
}

func (m *EventItem) ToDomain() *event.Item {
	return &event.Item{
		ID: m.ID, EventID: m.EventID, Name: m.Name, Price: m.Price, StartTime: m.StartTime, EndTime: m.EndTime,
		MinParticipants: intPtr(m.MinParticipants), MaxParticipants: intPtr(m.MaxParticipants),
		AllowMultiple: m.AllowMultiple, SortOrder: int(m.SortOrder),
	}
}

func FromDomainEventItem(it *event.Item) *EventItem {
	return &EventItem{
		ID: it.ID, EventID: it.EventID, Name: it.Name, Price: it.Price, StartTime: it.StartTime, EndTime: it.EndTime,
		MinParticipants: int32Ptr(it.MinParticipants), MaxParticipants: int32Ptr(it.MaxParticipants),
		// #nosec G115 -- a position in the list of items.
		AllowMultiple: it.AllowMultiple, SortOrder: int32(it.SortOrder),
	}
}

func intPtr(v *int32) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	return &n
}

func int32Ptr(v *int) *int32 {
	if v == nil {
		return nil
	}
	// #nosec G115 -- arrived as an int32.
	n := int32(*v)
	return &n
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// nonEmpty stores "" as NULL.
func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
