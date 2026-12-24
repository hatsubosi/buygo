package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/money"
)

// ProposalInput is what a member types about the thing they want (PX-03).
type ProposalInput struct {
	URL           string
	Name          string
	SpecName      string
	PriceOriginal string
	Quantity      int
	Note          string
}

// ProposeInput is a new proposal. Contact nil: use what the group buy
// already has about the member (PX-04).
type ProposeInput struct {
	GroupBuyID   string
	Proposal     ProposalInput
	Contact      *ContactInput
	NoticeAgreed bool
}

// MyProposals is the caller's proposals in a group buy, and what proposing
// again need not ask.
type MyProposals struct {
	Proposals    []*groupbuy.Proposal
	Total        int
	HasContact   bool
	NoticeAgreed bool
}

// ProposalList is a page of a group buy's proposals.
type ProposalList struct {
	Proposals []*groupbuy.Proposal
	Total     int
	Pending   int // waiting for review, whatever the filter
}

// checkProposal is PX-03. It gives the fields as they are stored.
func checkProposal(in ProposalInput) (*groupbuy.Proposal, error) {
	p := &groupbuy.Proposal{URL: in.URL, Name: strings.TrimSpace(in.Name), SpecName: strings.TrimSpace(in.SpecName),
		Quantity: in.Quantity, Note: in.Note}
	if err := checkURL("url", p.URL); err != nil {
		return nil, err
	}
	if p.Name == "" {
		return nil, invalid("請填名稱")
	}
	if err := groupbuy.CheckRunes("名稱", p.Name, groupbuy.MaxProposalNameRunes); err != nil {
		return nil, err
	}
	if err := groupbuy.CheckRunes("規格", p.SpecName, groupbuy.MaxProposalSpecRunes); err != nil {
		return nil, err
	}
	if err := groupbuy.CheckRunes("備註", p.Note, groupbuy.MaxProposalNoteRunes); err != nil {
		return nil, err
	}
	var err error
	if p.PriceOriginal, err = money.ParsePrice("price_original", in.PriceOriginal); err != nil {
		return nil, err
	}
	if p.Quantity < 1 {
		return nil, invalid("數量至少要 1")
	}
	if err := groupbuy.CheckLineQuantity(p.Quantity); err != nil {
		return nil, err
	}
	return p, nil
}

// ProposeProduct stores a member's proposal for review (PX-02 to PX-06,
// algorithms.md A-21). It changes no order.
func (s *GroupBuyService) ProposeProduct(ctx context.Context, in ProposeInput) (*groupbuy.Proposal, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	// The input's problems are reported after the group buy's (A-3).
	p, inputErr := checkProposal(in.Proposal)
	var carried *ContactInput
	if in.Contact != nil {
		contact, err := checkContact(ContactInput{Platform: in.Contact.Platform, Handle: in.Contact.Handle})
		if err != nil && inputErr == nil {
			inputErr = err
		}
		carried = &contact
	}

	now := s.now()
	var order *groupbuy.ProposerContact
	stored, gb, err := s.repo.Propose(ctx, in.GroupBuyID, c.id, now,
		func(gb *groupbuy.GroupBuy, o *groupbuy.ProposerContact) (*groupbuy.ProposerContact, error) {
			if !c.visible(gb) {
				return nil, ErrNotFound
			}
			if gb.EffectiveStatus(now) != groupbuy.GroupBuyStatusActive {
				return nil, domainerr.WithReason(ErrFailedPrecondition, domainerr.ReasonNotOpen, "團購目前沒有開放提出")
			}
			if !gb.ProposalsOpen {
				return nil, failed("團購沒有開放提出商品")
			}
			if inputErr != nil {
				return nil, inputErr
			}
			order = o
			// What a first proposal's row starts with; an existing row stays.
			var seed *groupbuy.ProposerContact
			if o != nil {
				copied := *o
				seed = &copied
			}
			if carried != nil {
				if seed == nil {
					seed = &groupbuy.ProposerContact{}
				}
				seed.Platform, seed.Handle = carried.Platform, carried.Handle
			}
			return seed, nil
		},
		func(gb *groupbuy.GroupBuy, st groupbuy.ProposeState) (*groupbuy.ProposerContact, *groupbuy.Proposal, error) {
			if st.Deleted {
				return nil, nil, ErrUnauthorized
			}
			if st.Row == nil {
				return nil, nil, invalid("請填聯絡方式（平台與帳號）")
			}
			row := *st.Row
			if carried != nil {
				row.Platform, row.Handle = carried.Platform, carried.Handle
			}
			if row.NoticeAgreedAt == nil && order != nil {
				row.NoticeAgreedAt = order.NoticeAgreedAt
			}
			if gb.NoticeText != "" && row.NoticeAgreedAt == nil {
				if !in.NoticeAgreed {
					return nil, nil, domainerr.WithReason(ErrInvalidArgument, domainerr.ReasonNoticeRequired, "請先閱讀並同意注意事項")
				}
				row.NoticeAgreedAt = &now
			}
			if st.Total >= groupbuy.MaxProposalsPerMember {
				return nil, nil, fmt.Errorf("%w: 每人在一個團購最多提出 %d 筆", ErrResourceExhausted, groupbuy.MaxProposalsPerMember)
			}
			if st.Pending >= gb.ProposalPendingLimit {
				return nil, nil, fmt.Errorf("%w: 待審核的提出最多 %d 筆", ErrResourceExhausted, gb.ProposalPendingLimit)
			}
			p.ID, p.GroupBuyID, p.UserID = uuid.NewString(), gb.ID, c.id
			p.SourceCurrency = gb.SourceCurrency
			p.Status, p.Version = groupbuy.ProposalPending, 1
			p.CreatedAt, p.UpdatedAt = now, now
			if row == *st.Row {
				return nil, p, nil
			}
			return &row, p, nil
		})
	if err != nil {
		return nil, err
	}
	return proposalFor(c, gb, stored), nil
}

// proposalFor is p as the caller reads it: who proposed it is for the people
// who run the group buy.
func proposalFor(c caller, gb *groupbuy.GroupBuy, p *groupbuy.Proposal) *groupbuy.Proposal {
	if !c.canManage(gb) {
		p.Proposer = nil
	}
	return p
}

// ownProposalCheck lets only the proposer change their proposal (PX-22):
// another member learns nothing (NotFound), a manager is PermissionDenied.
func ownProposalCheck(c caller, gb *groupbuy.GroupBuy, p *groupbuy.Proposal) error {
	switch {
	case p.UserID == c.id:
		return nil
	case c.canManage(gb):
		return ErrPermissionDenied
	}
	return ErrNotFound
}

// UpdateMyProposal rewrites the caller's pending proposal, while the group
// buy is open (PX-07).
func (s *GroupBuyService) UpdateMyProposal(ctx context.Context, proposalID string, in ProposalInput) (*groupbuy.Proposal, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	next, inputErr := checkProposal(in)
	now := s.now()
	stored, gb, err := s.repo.EditProposal(ctx, proposalID, func(gb *groupbuy.GroupBuy, p *groupbuy.Proposal) error {
		if err := ownProposalCheck(c, gb, p); err != nil {
			return err
		}
		if gb.EffectiveStatus(now) != groupbuy.GroupBuyStatusActive {
			return domainerr.WithReason(ErrFailedPrecondition, domainerr.ReasonNotOpen, "團購目前沒有開放，不能修改提出")
		}
		if p.Status != groupbuy.ProposalPending {
			return failed("這一筆已經處理過了，不能修改")
		}
		if inputErr != nil {
			return inputErr
		}
		p.URL, p.Name, p.SpecName = next.URL, next.Name, next.SpecName
		p.PriceOriginal, p.Quantity, p.Note = next.PriceOriginal, next.Quantity, next.Note
		p.Version++
		p.UpdatedAt = now
		return nil
	})
	if err != nil {
		return nil, err
	}
	return proposalFor(c, gb, stored), nil
}

// WithdrawMyProposal deletes the caller's pending proposal, open or closed
// (PX-07).
func (s *GroupBuyService) WithdrawMyProposal(ctx context.Context, proposalID string) error {
	c := callerOf(ctx)
	if !c.ok {
		return ErrUnauthorized
	}
	return s.repo.WithdrawProposal(ctx, proposalID, func(gb *groupbuy.GroupBuy, p *groupbuy.Proposal) error {
		if err := ownProposalCheck(c, gb, p); err != nil {
			return err
		}
		if gb.Status == groupbuy.GroupBuyStatusArchived {
			return failed("團購已封存，不能撤回提出")
		}
		if p.Status != groupbuy.ProposalPending {
			return failed("這一筆已經處理過了，不能撤回")
		}
		return nil
	})
}

// ListMyProposals lists the caller's proposals in the group buy. An archived
// one stays readable to those with an order in it (GB-06).
func (s *GroupBuyService) ListMyProposals(ctx context.Context, groupBuyID string, limit, offset int) (*MyProposals, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	gb, err := s.repo.GetByID(ctx, groupBuyID)
	if err != nil {
		return nil, err
	}
	row, order, err := s.repo.ProposerContacts(ctx, groupBuyID, c.id)
	if err != nil {
		return nil, err
	}
	if !c.readable(gb, order != nil) {
		return nil, ErrNotFound
	}
	limit, offset = pageBounds(limit, offset)
	list, total, err := s.repo.MemberProposals(ctx, groupBuyID, c.id, limit, offset)
	if err != nil {
		return nil, err
	}
	for _, p := range list {
		proposalFor(c, gb, p)
	}
	return &MyProposals{
		Proposals:    list,
		Total:        total,
		HasContact:   row != nil || order != nil,
		NoticeAgreed: row != nil && row.NoticeAgreedAt != nil || order != nil && order.NoticeAgreedAt != nil,
	}, nil
}

// ListProposals lists the group buy's proposals for the people who run it.
func (s *GroupBuyService) ListProposals(ctx context.Context, groupBuyID string, status groupbuy.ProposalStatus, limit, offset int) (*ProposalList, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	gb, err := s.repo.GetByID(ctx, groupBuyID)
	if err != nil {
		return nil, err
	}
	if err := manageCheck(c, gb); err != nil {
		return nil, err
	}
	if status < 0 || status > groupbuy.ProposalRejected {
		return nil, invalid("status 不是已知的狀態")
	}
	limit, offset = pageBounds(limit, offset)
	list, total, pending, err := s.repo.GroupBuyProposals(ctx, groupBuyID, status, limit, offset)
	if err != nil {
		return nil, err
	}
	return &ProposalList{Proposals: list, Total: total, Pending: pending}, nil
}
