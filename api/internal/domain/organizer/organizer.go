// Package organizer holds how to reach the people who run a group buy or an
// event (GB-23, EV-05): up to five contacts and who may see them. Group buys
// and events share all of it.
package organizer

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
)

// The limits of one set of contacts; the label and handle limits are in
// characters (OR-18), the same as the table's CHECK on the count.
const (
	MaxContacts    = 5
	MaxLabelRunes  = 50
	MaxHandleRunes = 100
)

// Platforms are the values a contact platform may have: an order's, a
// registration's and an organizer contact's.
var Platforms = []string{"line", "discord", "plurk", "other"}

// Visibility says who besides the managers sees the contacts.
type Visibility string

const (
	// Unspecified is what a hidden set carries, and what a request that
	// did not choose carries.
	Unspecified Visibility = ""
	// Participants: whoever has an order or a registration.
	Participants Visibility = "participants"
	// Everyone: whoever can open the group buy or event, guests included.
	Everyone Visibility = "everyone"
)

// Contact is one way to reach the organizer.
type Contact struct {
	Label    string
	Platform string // one of Platforms
	Handle   string
}

// Contacts is the organizer contacts of one group buy or event. The zero
// value is what a viewer who may not see them gets.
type Contacts struct {
	Items      []Contact
	Visibility Visibility
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", domainerr.ErrInvalidArgument, fmt.Sprintf(format, args...))
}

// Parse checks the contacts a manager sent and returns them as stored: the
// text trimmed, an unspecified visibility saved as Participants, and no
// contacts at all saved with the default visibility.
func Parse(items []Contact, v Visibility) (Contacts, error) {
	switch v {
	case Unspecified:
		v = Participants
	case Participants, Everyone:
	default:
		return Contacts{}, invalid("organizer_contacts.visibility 不合法")
	}
	if len(items) > MaxContacts {
		return Contacts{}, invalid("主辦人聯絡方式最多 %d 個", MaxContacts)
	}
	out := Contacts{Visibility: v}
	for _, it := range items {
		label, handle := strings.TrimSpace(it.Label), strings.TrimSpace(it.Handle)
		switch {
		case label == "":
			return Contacts{}, invalid("主辦人聯絡方式的稱呼必填")
		case utf8.RuneCountInString(label) > MaxLabelRunes:
			return Contacts{}, invalid("主辦人聯絡方式的稱呼最多 %d 個字", MaxLabelRunes)
		case !slices.Contains(Platforms, it.Platform):
			return Contacts{}, invalid("主辦人聯絡方式的平台必填")
		case handle == "":
			return Contacts{}, invalid("主辦人聯絡方式的帳號必填")
		case utf8.RuneCountInString(handle) > MaxHandleRunes:
			return Contacts{}, invalid("主辦人聯絡方式的帳號最多 %d 個字", MaxHandleRunes)
		}
		out.Items = append(out.Items, Contact{Label: label, Platform: it.Platform, Handle: handle})
	}
	if len(out.Items) == 0 {
		out.Visibility = Participants
	}
	return out, nil
}

// Redacted returns what a viewer may see (A-1b). participant: the viewer has
// an order or a registration here. Managers never come here; they see all.
// What the viewer may not see is the zero value, visibility included.
func (c Contacts) Redacted(participant bool) Contacts {
	if participant || c.Visibility == Everyone {
		return c
	}
	return Contacts{}
}
