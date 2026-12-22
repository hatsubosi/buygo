package groupbuy

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
)

// Limits of tracking numbers (TN-02, TN-03). The text limits are in
// characters, the same as the table's CHECKs.
const (
	MaxTrackingNumberRunes     = 40
	MaxTrackingNoteRunes       = 30
	MaxOverseasTrackingNumbers = 20 // per group buy
	MaxDomesticTrackingNumbers = 5  // per order
)

// TrackingNumber is the tracking number of one parcel (TN-01) with exactly
// one owner: a parcel sent from overseas belongs to the group buy
// (GroupBuyID set, OrderID empty), one sent domestically to that order
// (OrderID set, GroupBuyID empty, so writing it never touches a group buy
// row, A-19).
type TrackingNumber struct {
	ID         string
	GroupBuyID string
	OrderID    string
	Number     string
	Note       string
	CreatedBy  string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// TrackingTarget says whom a new number belongs to: exactly one of the
// group buy (overseas) and the order (domestic).
type TrackingTarget struct {
	GroupBuyID string
	OrderID    string
}

// Check reports whether exactly one of the two is set.
func (t TrackingTarget) Check() error {
	if (t.GroupBuyID == "") == (t.OrderID == "") {
		return invalid("追蹤號碼要指定團購或訂單其中一個")
	}
	return nil
}

// CheckTracking validates a tracking number and its note (TN-02) and
// returns both as stored: trimmed, the number 1 to MaxTrackingNumberRunes
// characters, the note at most MaxTrackingNoteRunes (blank allowed).
// Errors are InvalidArgument.
func CheckTracking(number, note string) (string, string, error) {
	number, note = strings.TrimSpace(number), strings.TrimSpace(note)
	if number == "" {
		return "", "", invalid("請填追蹤號碼")
	}
	if n := utf8.RuneCountInString(number); n > MaxTrackingNumberRunes {
		return "", "", invalid("追蹤號碼要 1 到 %d 個字", MaxTrackingNumberRunes)
	}
	if err := CheckRunes("備註", note, MaxTrackingNoteRunes); err != nil {
		return "", "", err
	}
	return number, note, nil
}

// CheckTrackingRoom refuses one more number when the owner already holds
// the most it may (TN-03): current is how many it holds now, read under the
// owner's row lock. Errors are FailedPrecondition, like the pending
// payment cap.
func CheckTrackingRoom(domestic bool, current int) error {
	if domestic && current >= MaxDomesticTrackingNumbers {
		return limitReached("這張訂單的追蹤號碼最多 %d 個", MaxDomesticTrackingNumbers)
	}
	if !domestic && current >= MaxOverseasTrackingNumbers {
		return limitReached("這個團購的追蹤號碼最多 %d 個", MaxOverseasTrackingNumbers)
	}
	return nil
}

func limitReached(format string, args ...any) error {
	return fmt.Errorf("%w: %s", domainerr.ErrFailedPrecondition, fmt.Sprintf(format, args...))
}

// TrackingWrite is what a tracking-number change writes: a new number, an
// edit, or a deletion, on the owner whose row the write holds locked.
type TrackingWrite struct {
	Insert   *TrackingNumber
	Update   *TrackingNumber
	DeleteID string
}
