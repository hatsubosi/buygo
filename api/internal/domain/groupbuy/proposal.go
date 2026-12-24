package groupbuy

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// ProposalStatus is where a proposal is. The values match
// buygo.v1.ProposalStatus.
type ProposalStatus int

const (
	ProposalPending  ProposalStatus = 1
	ProposalAccepted ProposalStatus = 2
	ProposalRejected ProposalStatus = 3
)

// Limits of a proposal (PX-03, PX-06).
const (
	MaxProposalNameRunes = 100
	MaxProposalSpecRunes = 50
	MaxProposalNoteRunes = 500
	// MaxRejectReasonRunes is the longest reason a rejection may give (PX-15).
	MaxRejectReasonRunes = 200
	// MaxProposalsPerMember counts what one member has in one group buy,
	// whatever its status; a withdrawn one is gone and does not count.
	MaxProposalsPerMember = 100
)

// Proposal is something a member asks the organizer to buy. Only its
// proposer and the people who run the group buy read it (PX-22).
type Proposal struct {
	ID         string
	GroupBuyID string
	UserID     string
	Proposer   *user.User // loaded with UserID
	URL        string     // empty once cleared (PX-37, PX-38)
	Name       string
	SpecName   string
	// PriceOriginal is in SourceCurrency, the group buy's when proposed.
	PriceOriginal  decimal.Decimal
	SourceCurrency string
	Quantity       int
	Note           string
	Status         ProposalStatus
	// Version goes up with every edit (PX-07).
	Version      int
	RejectReason string
	ProductID    string // the product an accepted one became, if it still exists
	DecidedBy    string // the reviewer; written with a decision
	DecidedAt    *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
	// Cancelled and Converted are read, not stored (PX-17, PX-33): an
	// accepted one whose proposer's order holds nothing of its product, and
	// one whose product is now listed.
	Cancelled bool
	Converted bool
}

// ProposerContact is how to reach a member of a group buy and when they
// agreed to its notice: what a proposers row holds, or their order.
type ProposerContact struct {
	Platform       string
	Handle         string
	NoticeAgreedAt *time.Time
}

// ProposeState is what a new proposal is decided on, read with the member's
// proposers row locked, so that one member's proposals queue (PX-05).
type ProposeState struct {
	Row     *ProposerContact // nil: no row, as none could be made
	Order   *ProposerContact // nil: no order
	Deleted bool             // the member has deleted themselves
	Pending int              // their proposals waiting for review
	Total   int              // all their proposals in the group buy
}
