package domainerr

import "errors"

// Reasons are the stable machine-readable reasons of common.proto's
// ErrorDetail. The handler layer attaches the reason of an error to the
// Connect error.
const (
	ReasonInviteUnusable = "INVITE_UNUSABLE"
)

// reasonError is a sentinel error with a message and a reason.
type reasonError struct {
	err    error
	msg    string
	reason string
}

func (e *reasonError) Error() string { return e.err.Error() + ": " + e.msg }
func (e *reasonError) Unwrap() error { return e.err }

// WithReason wraps sentinel (for example ErrFailedPrecondition) with the
// message the user sees and a reason clients can react to. errors.Is still
// matches sentinel.
func WithReason(sentinel error, reason, msg string) error {
	return &reasonError{err: sentinel, msg: msg, reason: reason}
}

// ReasonOf returns the reason carried by err or by an error it wraps.
func ReasonOf(err error) (string, bool) {
	var re *reasonError
	if errors.As(err, &re) {
		return re.reason, true
	}
	return "", false
}
