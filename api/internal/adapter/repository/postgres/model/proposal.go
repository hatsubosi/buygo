package model

import (
	"time"

	"github.com/shopspring/decimal"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// Proposal is a row of proposals.
type Proposal struct {
	ID             string `gorm:"primaryKey"`
	GroupBuyID     string
	UserID         string
	Proposer       *User   `gorm:"foreignKey:UserID"`
	URL            *string // NULL: cleared
	Name           string
	SpecName       string
	PriceOriginal  decimal.Decimal
	SourceCurrency string
	Quantity       int
	Note           *string
	Status         string
	Version        int
	RejectReason   *string
	ProductID      *string
	DecidedBy      *string
	DecidedAt      *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
	Cancelled      bool `gorm:"->"` // computed by the queries that read
	Converted      bool `gorm:"->"`
}

var proposalStatuses = map[groupbuy.ProposalStatus]string{
	groupbuy.ProposalPending:  "pending",
	groupbuy.ProposalAccepted: "accepted",
	groupbuy.ProposalRejected: "rejected",
}

// ProposalStatusText is the stored form of a status.
func ProposalStatusText(s groupbuy.ProposalStatus) string { return proposalStatuses[s] }

func (p *Proposal) ToDomain() *groupbuy.Proposal {
	var status groupbuy.ProposalStatus
	for s, text := range proposalStatuses {
		if text == p.Status {
			status = s
		}
	}
	return &groupbuy.Proposal{
		ID: p.ID, GroupBuyID: p.GroupBuyID, UserID: p.UserID, Proposer: p.Proposer.ToDomainValid(),
		URL: fromNullable(p.URL), Name: p.Name, SpecName: p.SpecName,
		PriceOriginal: p.PriceOriginal, SourceCurrency: p.SourceCurrency, Quantity: p.Quantity,
		Note: fromNullable(p.Note), Status: status, Version: p.Version,
		RejectReason: fromNullable(p.RejectReason), ProductID: fromNullable(p.ProductID),
		DecidedAt: p.DecidedAt, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
		Cancelled: p.Cancelled, Converted: p.Converted,
	}
}

func FromDomainProposal(p *groupbuy.Proposal) *Proposal {
	return &Proposal{
		ID: p.ID, GroupBuyID: p.GroupBuyID, UserID: p.UserID,
		URL: nullable(p.URL), Name: p.Name, SpecName: p.SpecName,
		PriceOriginal: p.PriceOriginal, SourceCurrency: p.SourceCurrency, Quantity: p.Quantity,
		Note: nullable(p.Note), Status: ProposalStatusText(p.Status), Version: p.Version,
		RejectReason: nullable(p.RejectReason), ProductID: nullable(p.ProductID), DecidedBy: nullable(p.DecidedBy),
		DecidedAt: p.DecidedAt, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

func ProposalsToDomain(rows []*Proposal) []*groupbuy.Proposal {
	out := make([]*groupbuy.Proposal, len(rows))
	for i, m := range rows {
		out[i] = m.ToDomain()
	}
	return out
}
