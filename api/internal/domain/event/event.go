// Package event is an event people register for: its settings, items and
// multi-item discounts. Its lifecycle, visibility, managers and invites
// follow the group buy's (EV-01).
package event

import (
	"context"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/organizer"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/domain/visibility"
)

type Event struct {
	ID         string
	CreatorID  string
	Creator    *user.User
	ManagerIDs []string // the managers besides the creator
	Managers   []*user.User

	Title         string
	Description   string
	CoverImageKey string
	StartTime     time.Time
	EndTime       time.Time
	Location      string
	// IANA name of the zone the event takes place in (EV-06).
	TimeZone             string
	RegistrationDeadline *time.Time
	// Whether registrants may change their own registration while open.
	AllowModification bool
	NoticeText        string
	Status            lifecycle.Status

	CashEnabled          bool
	TransferEnabled      bool
	TransferInstructions string

	// How to reach the organizer (EV-05).
	OrganizerContacts organizer.Contacts
	// Who can see it (EV-07); the zero value is read as Everyone.
	Visibility visibility.Visibility

	Items     []*Item     // by sort order
	Discounts []*Discount // by min_distinct_items
	// When it was archived; nil unless it is (EV-04).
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

// Item is one thing of an event people take seats of.
type Item struct {
	ID              string
	EventID         string
	Name            string
	Price           int64
	StartTime       *time.Time
	EndTime         *time.Time
	MinParticipants *int // informational; nil: none
	MaxParticipants *int // hard capacity; nil: unlimited
	AllowMultiple   bool // false: at most one seat a person
	SortOrder       int
	// Seats taken across all registrations, as loaded.
	RegisteredQuantity int
}

// Remaining is the seats left; nil when unlimited. Never below 0.
func (i *Item) Remaining() *int {
	if i.MaxParticipants == nil {
		return nil
	}
	n := max(*i.MaxParticipants-i.RegisteredQuantity, 0)
	return &n
}

// BelowMinimum: a minimum is set and not reached yet.
func (i *Item) BelowMinimum() bool {
	return i.MinParticipants != nil && i.RegisteredQuantity < *i.MinParticipants
}

// Discount: registering for at least MinDistinctItems different items takes
// DiscountAmount off (RG-06).
type Discount struct {
	ID               string
	MinDistinctItems int
	DiscountAmount   int64
}

// EffectiveStatus applies the registration deadline (A-1, GB-03).
func (e *Event) EffectiveStatus(now time.Time) lifecycle.Status {
	return lifecycle.Effective(e.Status, e.RegistrationDeadline, now)
}

// IsManager: the creator or one of the managers.
func (e *Event) IsManager(userID string) bool {
	return user.CheckIsManager(e.CreatorID, e.ManagerIDs, userID)
}

// Owner is the creator's user ID.
func (e *Event) Owner() string { return e.CreatorID }

// Lifecycle is the stored status.
func (e *Event) Lifecycle() lifecycle.Status { return e.Status }

// ItemsBelowMinimum names the items below their minimum, in order.
func (e *Event) ItemsBelowMinimum() []string {
	var names []string
	for _, it := range e.Items {
		if it.BelowMinimum() {
			names = append(names, it.Name)
		}
	}
	return names
}

// Access is what a caller may see of an event's settings (A-1b, GB-19).
type Access int

const (
	// AccessList: every list a guest or member reads (ListEvents): the public
	// settings only, and never the organizer contacts.
	AccessList Access = iota
	// AccessPublic: guests and members without a registration.
	AccessPublic
	// AccessRegistered: a member who has a registration for this event.
	AccessRegistered
	// AccessManage: the creator, its managers and sysadmins.
	AccessManage
	// AccessManageList: AccessManage in a list (the managers' own lists, the
	// sysadmin's list of all): everything but the organizer contacts.
	AccessManageList
)

// Redact blanks what the access level may not see (A-1b): the managers for
// everyone but managers, the transfer instructions for everyone without a
// registration. The organizer contacts (EV-05) go to everyone with a
// registration, and to everyone when the creator chose so; no list carries
// them.
func (e *Event) Redact(a Access) {
	switch a {
	case AccessManage:
		return
	case AccessList, AccessManageList:
		e.OrganizerContacts = organizer.Contacts{}
	default:
		e.OrganizerContacts = e.OrganizerContacts.Redacted(a >= AccessRegistered)
	}
	if a >= AccessManage {
		return
	}
	e.ManagerIDs = nil
	e.Managers = nil
	if a >= AccessRegistered {
		return
	}
	e.TransferInstructions = ""
}

// ManagedEvent is a row of "the events I run" (A-15).
type ManagedEvent struct {
	Event             *Event
	RegistrationCount int
	// PendingPaymentCount counts pending payment records of its
	// registrations.
	PendingPaymentCount int
}

// NewManagerInvite is an event invite to store; TokenHash is the hash of the
// secret, never the secret.
type NewManagerInvite struct {
	ID        string
	EventID   string
	TokenHash []byte
	CreatedBy string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// LifecycleTx answers what a status change or a delete needs, inside its
// transaction, after the event row is locked.
type LifecycleTx interface {
	// CountRegistrations counts the registrations of the event.
	CountRegistrations() (int, error)
	// Announce records a channel message with the write (NT-26). With
	// oncePerDeadline it does so only if the closing at the current deadline
	// has not been said, and marks it said.
	Announce(row notify.Pending, oncePerDeadline bool)
}

// Repository Port
type Repository interface {
	// WaitingPayments lists what userID created or manages that has pending
	// payments, newest first, archived ones too (PY-14).
	WaitingPayments(ctx context.Context, userID string) ([]payment.Waiting, error)
	// RemindUnpaid is groupbuy.Repository's for an event's registrations.
	RemindUnpaid(ctx context.Context, id string, now time.Time, due func(ev *Event, regs []*Registration) ([]notify.Pending, error)) (int, error)
	// Create stores a new event with its items and discounts.
	Create(ctx context.Context, e *Event) error
	// GetByID loads an event with its creator, managers, items (with
	// their registered quantities) and discounts. ErrNotFound if missing.
	GetByID(ctx context.Context, id string) (*Event, error)
	// ListPublic lists the events that are effectively open or closed at
	// now, in the order of A-15 (by registration deadline), and the total.
	ListPublic(ctx context.Context, now time.Time, limit, offset int) ([]*Event, int, error)
	// ListManaged lists the events userID created or manages, newest first.
	ListManaged(ctx context.Context, userID string, includeArchived bool, limit, offset int) ([]*ManagedEvent, int, error)
	// ListAll lists every event whose title contains query (all when
	// empty), newest first.
	ListAll(ctx context.Context, query string, limit, offset int) ([]*Event, int, error)
	// Update locks the event row (FOR UPDATE), then its items FOR UPDATE
	// by ID, loads it with the registered quantities read after those
	// locks, and calls change in the same transaction. When change returns
	// an event, its settings are written, its items matched by ID (current
	// items missing from it deleted, items with an ID not current inserted,
	// the rest updated) and its discounts replaced; on an error nothing is.
	Update(ctx context.Context, id string, change func(current *Event) (*Event, error)) (*Event, error)
	// UpdateStatus locks the event row (FOR UPDATE), loads it, and calls
	// change; the status, deadline and updated_at it returns are written.
	UpdateStatus(ctx context.Context, id string, change func(tx LifecycleTx, current *Event) (*Event, error)) (*Event, error)
	// SetDiscordWebhook locks the event, lets check decide, and stores the
	// webhook address, "" for none.
	SetDiscordWebhook(ctx context.Context, id, url string, check func(current *Event) error) (*Event, error)
	// Delete locks the event row (FOR UPDATE), loads it, calls check and
	// deletes the event with its items, discounts, managers and invites.
	Delete(ctx context.Context, id string, check func(tx LifecycleTx, current *Event) error) error
	// Transfer locks the event row, calls check, then makes newCreatorID
	// the creator, the old creator a manager, and removes newCreatorID
	// from the managers. ErrNotFound if the new creator does not exist.
	Transfer(ctx context.Context, id, newCreatorID string, now time.Time, check func(current *Event) error, notices ...notify.Pending) (*Event, error)
	// HasRegistration reports whether userID has a registration for it.
	HasRegistration(ctx context.Context, eventID, userID string) (bool, error)
	// CountRegistrations counts its registrations.
	CountRegistrations(ctx context.Context, eventID string) (int, error)
	// CountRegistrationsOf counts the registrations of each of the events,
	// by event ID; one without registrations is left out.
	CountRegistrationsOf(ctx context.Context, eventIDs []string) (map[string]int, error)
	// ListInvites lists the event's invites as A-1b returns them.
	ListInvites(ctx context.Context, eventID string, now time.Time) ([]*user.ManagerInvite, error)
	// CreateInvite locks the event row, calls check and stores the invite.
	CreateInvite(ctx context.Context, in NewManagerInvite, check func(current *Event) error) (*user.ManagerInvite, error)
	// RevokeInvite sets revoked_at on an event invite (a group buy invite
	// is ErrNotFound): the event row FOR SHARE, then the invite FOR UPDATE.
	RevokeInvite(ctx context.Context, inviteID string, now time.Time, check func(current *Event) error) error
	// RemoveManager locks the event row, calls check and removes the
	// manager, revoking at now their unused invites for the event (GB-24);
	// ErrNotFound when userID is not one.
	RemoveManager(ctx context.Context, eventID, userID string, now time.Time, check func(current *Event) error) error
	// AddManagersFromFavorites is A-1d for an event.
	AddManagersFromFavorites(ctx context.Context, eventID, ownerID string, userIDs []string, check func(current *Event) error, notices ...notify.Pending) (*Event, error)
	// ManagesAnything reports whether the user is the creator or a current
	// manager of any group buy or event.
	ManagesAnything(ctx context.Context, userID string) (bool, error)

	// SaveRegistration runs a registration save (A-14) in one transaction:
	// the event row FOR SHARE and loaded, then prepare, which returns the
	// row to insert when there is none (nil: insert nothing); then the
	// event items in itemIDs and those the registration has now, FOR
	// UPDATE by ID (an ID in itemIDs that is not an item of the event is
	// ErrNotFound); the insert with ON CONFLICT DO NOTHING; the
	// registration FOR UPDATE, reloaded. When its items are no longer those
	// read before locking, the transaction is run once more, and a second
	// mismatch is Aborted. change then sets reg.Items (and the other
	// fields) to what is to be stored, or returns remove to delete the
	// registration; isNew is whether this save inserted it. With no
	// registration and nothing inserted, change gets a nil registration
	// and decides the error (nil is ErrNotFound). It returns the
	// registration as stored (nil when removed) and the event.
	SaveRegistration(ctx context.Context, eventID, userID string, itemIDs []string,
		prepare func(ev *Event) (*Registration, error),
		change func(tx RegistrationTx, ev *Event, items map[string]*LockedItem, reg *Registration, isNew bool) (remove bool, err error),
	) (*Registration, *Event, error)
	// SaveWalkInRegistration is SaveRegistration for a walk-in (RG-21), which
	// is found by registrationID and never by a user: the row prepare returns
	// (its ID is registrationID) is simply inserted; with none returned, the
	// walk-in's row of the event with that ID is locked. A member's
	// registration is never matched.
	SaveWalkInRegistration(ctx context.Context, eventID, registrationID string, itemIDs []string,
		prepare func(ev *Event) (*Registration, error),
		change func(tx RegistrationTx, ev *Event, items map[string]*LockedItem, reg *Registration, isNew bool) (remove bool, err error),
	) (*Registration, *Event, error)
	// GetUserRegistration returns userID's registration for the event, or
	// ListRegistrations loads the event and every registration of it,
	// oldest first then by ID, with users, items and payments, from one
	// snapshot. check runs on the event before anything else is read.
	ListRegistrations(ctx context.Context, eventID string, check func(ev *Event) error) (*Event, []*Registration, error)
	// SetAttendance holds the event row FOR SHARE and the registration FOR
	// UPDATE, then writes the changes change returns: each only while the
	// item's attended quantity is still From and To is within its
	// quantity (else CONFLICT). It returns the registration as stored.
	SetAttendance(ctx context.Context, registrationID string,
		change func(ev *Event, r *Registration) ([]AttendanceChange, error)) (*Registration, *Event, error)
	// GetRegistrationByCheckinCode loads the registration with that check-in
	// code and its event from one snapshot; ErrNotFound when no one has it.
	GetRegistrationByCheckinCode(ctx context.Context, code string) (*Registration, *Event, error)
	// CountPendingPayments counts the event's pending payment records.
	CountPendingPayments(ctx context.Context, eventID string) (int, error)
	// GetFeatured returns the registration-open event to feature (A-15):
	// open with no deadline or one after now; the nearest deadline first,
	// then the newest without one. nil when there is none.
	GetFeatured(ctx context.Context, now time.Time) (*Event, error)
	// WriteRegistrationPayment runs change on one registration's payment
	// records (A-6b). With paymentID set the registration is the one that
	// record belongs to; a record of an order, or none, is ErrNotFound
	// (AZ-01). It holds the event row FOR SHARE, the registration FOR
	// UPDATE and the record FOR UPDATE, applies change's write, and
	// returns the registration as stored and its event.
	WriteRegistrationPayment(ctx context.Context, registrationID, paymentID string,
		change func(ev *Event, r *Registration) (*payment.Write, error)) (*Registration, *Event, error)

	// nil, and the event (ErrNotFound when there is no event).
	GetUserRegistration(ctx context.Context, eventID, userID string) (*Registration, *Event, error)
	// ListUserRegistrations lists userID's registrations, newest first,
	// then by ID, with their events by ID and the total.
	ListUserRegistrations(ctx context.Context, userID string, limit, offset int) ([]*Registration, map[string]*Event, int, error)
	// RegistrationOwner returns the event and user of a registration (no user:
	// "", a walk-in's); ErrNotFound when there is none.
	RegistrationOwner(ctx context.Context, registrationID string) (eventID, userID string, err error)
}
