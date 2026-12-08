// Package domainerr holds the sentinel errors shared by the service layer and
// the repositories, so repositories do not have to import the service package.
package domainerr

import "errors"

// Authorization
var (
	ErrPermissionDenied = errors.New("permission denied")
	ErrUnauthorized     = errors.New("unauthorized")
)

// Resource not found
var (
	ErrNotFound        = errors.New("resource not found")
	ErrProductNotFound = errors.New("product not found")
	ErrSpecNotFound    = errors.New("spec not found")
)

// Validation
var (
	ErrInvalidQuantity       = errors.New("invalid quantity")
	ErrInvalidShippingMethod = errors.New("invalid shipping method")
	ErrInvalidEventItemID    = errors.New("invalid event item id")
	ErrInvalidStatus         = errors.New("invalid target status")
	ErrQuantityLimitExceeded = errors.New("quantity limit exceeded")
	ErrInvalidArgument       = errors.New("invalid argument")
)

// Business logic / precondition failures
var (
	ErrNotActive          = errors.New("not active")
	ErrDeadlinePassed     = errors.New("deadline passed")
	ErrAlreadyRegistered  = errors.New("already registered")
	ErrPaymentConfirmed   = errors.New("payment already confirmed")
	ErrItemsProcessed     = errors.New("items already processed")
	ErrModificationDenied = errors.New("modification not allowed")
	ErrLastIdentity       = errors.New("cannot unlink the last login method")
	ErrSelfChange         = errors.New("cannot change your own role or suspension")
	// ErrFailedPrecondition is a state check without a sentinel of its own;
	// wrap it with the message the user sees.
	ErrFailedPrecondition = errors.New("failed precondition")

	// ErrResourceExhausted is a limit reached, such as the daily upload
	// count (A-16b); wrap it with the message the user sees.
	ErrResourceExhausted = errors.New("resource exhausted")

	// ErrAborted is a write that found the data changed underneath it (a
	// conditional UPDATE or DELETE that hit no row, a deadlock, a
	// serialization failure); safe to retry once (A-17).
	ErrAborted = errors.New("aborted")

	// ErrUnavailable is a service the request needs not answering, such as
	// image storage; wrap it with the message the user sees and log the cause.
	ErrUnavailable = errors.New("unavailable")
)
