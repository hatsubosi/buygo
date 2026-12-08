package service

import "github.com/hatsubosi/buygo/api/internal/domain/domainerr"

// The sentinel errors live in domainerr; these aliases keep the old names
// (and errors.Is comparisons) working.
var (
	ErrPermissionDenied      = domainerr.ErrPermissionDenied
	ErrUnauthorized          = domainerr.ErrUnauthorized
	ErrNotFound              = domainerr.ErrNotFound
	ErrProductNotFound       = domainerr.ErrProductNotFound
	ErrSpecNotFound          = domainerr.ErrSpecNotFound
	ErrInvalidQuantity       = domainerr.ErrInvalidQuantity
	ErrInvalidShippingMethod = domainerr.ErrInvalidShippingMethod
	ErrInvalidEventItemID    = domainerr.ErrInvalidEventItemID
	ErrInvalidStatus         = domainerr.ErrInvalidStatus
	ErrQuantityLimitExceeded = domainerr.ErrQuantityLimitExceeded
	ErrInvalidArgument       = domainerr.ErrInvalidArgument
	ErrResourceExhausted     = domainerr.ErrResourceExhausted
	ErrUnavailable           = domainerr.ErrUnavailable
	ErrAborted               = domainerr.ErrAborted
	ErrNotActive             = domainerr.ErrNotActive
	ErrDeadlinePassed        = domainerr.ErrDeadlinePassed
	ErrAlreadyRegistered     = domainerr.ErrAlreadyRegistered
	ErrPaymentConfirmed      = domainerr.ErrPaymentConfirmed
	ErrItemsProcessed        = domainerr.ErrItemsProcessed
	ErrModificationDenied    = domainerr.ErrModificationDenied
	ErrLastIdentity          = domainerr.ErrLastIdentity
	ErrSelfChange            = domainerr.ErrSelfChange
	ErrFailedPrecondition    = domainerr.ErrFailedPrecondition
)
