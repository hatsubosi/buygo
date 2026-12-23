package notify

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"time"
	"unicode"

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
	// MaxPerRequester is how many confirmation letters one person gets sent
	// in MaxPerAddressWindow, to whatever addresses.
	MaxPerRequester = 5
	// MaxConfirmationsADay caps the site's confirmation letters when there is
	// no daily limit.
	MaxConfirmationsADay = 100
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
// other control character, ASCII only, a domain with a dot whose last label is
// letters and is no local one, at most MaxAddressLen characters. An internationalised address is
// refused for now, in either of its forms.
func CheckAddress(address string) error {
	bad := func() error { return fmt.Errorf("%w: 信箱的格式不對", domainerr.ErrInvalidArgument) }
	ascii := func() error {
		return fmt.Errorf("%w: 信箱目前只能用英文字母、數字與半形符號", domainerr.ErrInvalidArgument)
	}
	// Anything beyond ASCII can write one mailbox in ways that look alike
	// and are counted apart.
	if strings.ContainsFunc(address, func(r rune) bool { return r > unicode.MaxASCII }) {
		return ascii()
	}
	if len(address) > MaxAddressLen {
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
	// Mail for localhost or an IP address would be the mail server writing to
	// itself or to whatever the address names.
	domain := address[strings.LastIndexByte(address, '@')+1:]
	labels := strings.Split(strings.ToLower(domain), ".")
	if slices.ContainsFunc(labels, func(l string) bool { return strings.HasPrefix(l, "xn--") }) {
		return ascii()
	}
	last := labels[len(labels)-1]
	if len(labels) < 2 || !allLetters(last) || slices.Contains(localDomains, last) {
		return bad()
	}
	return nil
}

// localDomains are the top labels of names that stay on a machine or a network,
// or are reserved to lead nowhere.
var localDomains = []string{"localhost", "local", "localdomain", "internal", "invalid"}

// allLetters is whether s is lower case ASCII letters only: no number, in any
// base, names a mail domain. An empty label does not get here (ParseAddress).
func allLetters(s string) bool {
	return strings.Trim(s, "abcdefghijklmnopqrstuvwxyz") == ""
}

// AddressHash is how mail_sends names an address: the SHA-256 of its lower
// case without a +tag, so the limit holds however the mailbox is written.
func AddressHash(address string) []byte {
	a := strings.ToLower(address)
	if at := strings.LastIndexByte(a, '@'); at >= 0 {
		if plus := strings.IndexByte(a[:at], '+'); plus > 0 {
			a = a[:plus] + a[at:]
		}
	}
	sum := sha256.Sum256([]byte(a))
	return sum[:]
}

// RequesterHash is how mail_sends names someone who asked for a confirmation
// letter: the SHA-256 of a login identity, "provider:subject", which is the
// same after deleting themselves and signing in again, or of "user:ID".
func RequesterHash(identity string) []byte {
	sum := sha256.Sum256([]byte(identity))
	return sum[:]
}

// AddressRepository is what a person's own requests read and write. Every
// method touches only people who have not deleted themselves; the rest are
// domainerr.ErrNotFound.
type AddressRepository interface {
	// RequestChange locks the user's row, hands decide the current address
	// (sentTo counts the confirmation letters an address got since a time,
	// sentBy those this person's requests led to),
	// stores the change it returns and records its rows in the outbox.
	RequestChange(ctx context.Context, userID string,
		decide func(cur AddressState, sentTo func(address string, since time.Time) (int, error),
			sentBy func(since time.Time) (int, error)) (*EmailChange, []Pending, error)) error
	// Confirm makes the address of the change with this token the user's
	// confirmed one and removes the change. A token that is unknown, expired
	// at now or another user's is domainerr.ErrNotFound.
	Confirm(ctx context.Context, userID, token string, now time.Time) error
	// PendingChange returns the user's change that has not expired at now,
	// or nil.
	PendingChange(ctx context.Context, userID string, now time.Time) (*EmailChange, error)
	// SetSwitches writes the switches given; nil leaves one as it is.
	SetSwitches(ctx context.Context, userID string, activity, deadline *bool) error
	// TurnOff switches one class off for whoever holds this unsubscribe
	// token.
	TurnOff(ctx context.Context, token string, class Class) error
	// Purge deletes finished rows older than 30 days, expired changes and
	// sends older than 48 hours.
	Purge(ctx context.Context, now time.Time) (int64, error)
}
