// Package visibility holds who can see a group buy or an event (GB-25,
// EV-07): everyone, or only people who are signed in. Group buys and events
// share all of it.
package visibility

import (
	"fmt"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
)

// Visibility says who can see a group buy or an event.
type Visibility string

const (
	// Unspecified is what a request that did not choose carries; it is
	// saved as Everyone.
	Unspecified Visibility = ""
	// Everyone: listed on the home page and readable without signing in.
	Everyone Visibility = "everyone"
	// SignedIn: never listed; readable by every signed-in person who has the
	// link.
	SignedIn Visibility = "signed_in"
)

// Parse checks a visibility a request sent: Unspecified becomes Everyone,
// an unknown value is an invalid argument.
func Parse(v Visibility) (Visibility, error) {
	switch v {
	case Unspecified:
		return Everyone, nil
	case Everyone, SignedIn:
		return v, nil
	}
	return "", fmt.Errorf("%w: visibility 不合法", domainerr.ErrInvalidArgument)
}

// Listed reports whether the home page may list it, for any caller.
func (v Visibility) Listed() bool { return v != SignedIn }

// ReadableBy reports whether a caller may read it, by sign-in alone: a guest
// reads only what everyone can see. The status rules (GB-05, GB-06) come on
// top of it.
func (v Visibility) ReadableBy(signedIn bool) bool { return signedIn || v != SignedIn }
