package domainerr

import "errors"

// Reasons are the stable machine-readable reasons of common.proto's
// ErrorDetail (algorithms.md A-17). Each goes with one sentinel, which
// fixes its Connect code. The handler layer attaches the detail of an
// error to the Connect error.
const (
	ReasonQuantityExceeded    = "QUANTITY_EXCEEDED"     // ErrResourceExhausted
	ReasonPerPersonLimit      = "PER_PERSON_LIMIT"      // ErrResourceExhausted
	ReasonBelowLocked         = "BELOW_LOCKED"          // ErrFailedPrecondition
	ReasonNotOpen             = "NOT_OPEN"              // ErrFailedPrecondition
	ReasonHasConfirmedPayment = "HAS_CONFIRMED_PAYMENT" // ErrFailedPrecondition
	ReasonHasConfirmedShare   = "HAS_CONFIRMED_SHARE"   // ErrFailedPrecondition
	ReasonNotModifiable       = "NOT_MODIFIABLE"        // ErrFailedPrecondition
	ReasonBelowAttended       = "BELOW_ATTENDED"        // ErrFailedPrecondition
	ReasonNoticeRequired      = "NOTICE_REQUIRED"       // ErrInvalidArgument
	ReasonPickupRequired      = "PICKUP_REQUIRED"       // ErrInvalidArgument
	ReasonInviteUnusable      = "INVITE_UNUSABLE"       // ErrFailedPrecondition
	ReasonDeletionBlocked     = "DELETION_BLOCKED"      // ErrFailedPrecondition
	ReasonConflict            = "CONFLICT"              // ErrAborted
	ReasonBundleSettled       = "BUNDLE_SETTLED"        // ErrFailedPrecondition
	ReasonBundleLimit         = "BUNDLE_LIMIT"          // ErrResourceExhausted
	ReasonBundleOwner         = "BUNDLE_OWNER"          // ErrFailedPrecondition
)

// Detail is what an error tells clients besides its message: common.proto's
// ErrorDetail.
type Detail struct {
	Reason string
	// SpecID is set when the error is about one spec.
	SpecID string
	// EventItemID is set when the error is about one event item.
	EventItemID string
	// Remaining is how many are still available, for QUANTITY_EXCEEDED.
	Remaining int
	// BundleID is set when the error is about one opened bundle.
	BundleID string
	// Bundles are, with CONFLICT on a manager's write of a bundle, those no
	// longer what the request says was seen, as they are now.
	Bundles []BundleSeen
}

// BundleSeen is a bundle as a manager saw it: who pays, for what and how
// much (BD-33).
type BundleSeen struct {
	BundleID, OwnerUserID string
	Settled               bool
	// Fallen is what falls, or fell, to the owner, one entry a piece.
	Fallen     []FallenPiece
	FallAmount int64
	// OwnerName is filled in answers only.
	OwnerName string
}

// FallenPiece is how many of one piece fall to a bundle's owner.
type FallenPiece struct {
	SpecID   string
	Quantity int
}

// reasonError is a sentinel error with a message and a detail.
type reasonError struct {
	err    error
	msg    string
	detail Detail
}

func (e *reasonError) Error() string { return e.err.Error() + ": " + e.msg }
func (e *reasonError) Unwrap() error { return e.err }

// WithReason wraps sentinel (for example ErrFailedPrecondition) with the
// message the user sees and a reason clients can react to. errors.Is still
// matches sentinel.
func WithReason(sentinel error, reason, msg string) error {
	return WithDetail(sentinel, Detail{Reason: reason}, msg)
}

// WithDetail is WithReason with the whole detail.
func WithDetail(sentinel error, d Detail, msg string) error {
	return &reasonError{err: sentinel, msg: msg, detail: d}
}

// ReasonOf returns the reason carried by err or by an error it wraps.
func ReasonOf(err error) (string, bool) {
	d, ok := DetailOf(err)
	return d.Reason, ok
}

// DetailOf returns the detail carried by err or by an error it wraps.
func DetailOf(err error) (Detail, bool) {
	var re *reasonError
	if errors.As(err, &re) {
		return re.detail, true
	}
	return Detail{}, false
}
