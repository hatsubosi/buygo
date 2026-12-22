package notify

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
)

// Limits of confirmation mail (NT-10).
const (
	// MaxAddressLen is the longest address accepted, in characters.
	MaxAddressLen = 254
	// ChangeTTL is how long a confirmation link works.
	ChangeTTL = 48 * time.Hour
	// RequestInterval is the shortest time between two requests of one
	// person.
	RequestInterval = 2 * time.Minute
	// MaxPerAddress is how many confirmation letters one address gets in
	// MaxPerAddressWindow, whoever asked.
	MaxPerAddress       = 3
	MaxPerAddressWindow = 24 * time.Hour
)

// EmailChange is an address waiting to be confirmed (email_changes), one per
// person. CreatedAt is when it was last asked for.
type EmailChange struct {
	UserID    string
	Email     string
	Token     string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// AddressState is a person's address as read under their row lock.
type AddressState struct {
	Email     string
	Confirmed bool
	// Change is the pending row, nil when there is none; it may have expired.
	Change *EmailChange
}

// CheckAddress accepts one plain address: no name, no space, no line break or
// other control character, at most MaxAddressLen characters.
func CheckAddress(address string) error {
	bad := func() error { return fmt.Errorf("%w: 信箱的格式不對", domainerr.ErrInvalidArgument) }
	if !utf8.ValidString(address) || utf8.RuneCountInString(address) > MaxAddressLen {
		return bad()
	}
	if strings.ContainsFunc(address, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return bad()
	}
	// ParseAddress also takes a display name, <angle brackets> and comments;
	// only the bare address itself passes the comparison.
	a, err := mail.ParseAddress(address)
	if err != nil || a.Name != "" || a.Address != address {
		return bad()
	}
	return nil
}

// AddressHash is how mail_sends names an address: the SHA-256 of its lower
// case, so the limit holds however it is written.
func AddressHash(address string) []byte {
	sum := sha256.Sum256([]byte(strings.ToLower(address)))
	return sum[:]
}

// AddressRepository is what a person's own requests read and write. Every
// method touches only people who have not deleted themselves; the rest are
// domainerr.ErrNotFound.
type AddressRepository interface {
	// RequestChange locks the user's row, hands decide the current address
	// (sentTo counts the confirmation letters an address got since a time),
	// stores the change it returns and records its rows in the outbox.
	RequestChange(ctx context.Context, userID string,
		decide func(cur AddressState, sentTo func(address string, since time.Time) (int, error)) (*EmailChange, []Pending, error)) error
	// Confirm makes the address of the change with this token the user's
	// confirmed one and removes the change. A token that is unknown, expired
	// at now or another user's is domainerr.ErrNotFound.
	Confirm(ctx context.Context, userID, token string, now time.Time) error
	// PendingChange returns the user's change that has not expired at now,
	// or nil.
	PendingChange(ctx context.Context, userID string, now time.Time) (*EmailChange, error)
	// SetSwitches writes the two switches.
	SetSwitches(ctx context.Context, userID string, activity, deadline bool) error
	// TurnOff switches one class off for whoever holds this unsubscribe
	// token.
	TurnOff(ctx context.Context, token string, class Class) error
	// Purge deletes finished rows older than 30 days, expired changes and
	// sends older than 48 hours.
	Purge(ctx context.Context, now time.Time) (int64, error)
}
