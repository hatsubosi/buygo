package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
)

// AcceptProposalInput is what a reviewer accepts (PX-11): everything in
// full, as they saw it, with the proposal's version (PX-09).
type AcceptProposalInput struct {
	ProposalID      string
	ExpectedVersion int
	Name            string
	PriceOriginal   string
	Quantity        int
	ImageKey        string
}

// reviewCheck is who may decide a proposal, when and which one (PX-08,
// PX-09, PX-22): the people who run the group buy, open or closed, a pending
// one at the version they saw. Its proposer is PermissionDenied, another
// member learns nothing.
func reviewCheck(c caller, gb *groupbuy.GroupBuy, p *groupbuy.Proposal, version int) error {
	switch {
	case !c.visible(gb):
		return ErrNotFound
	case c.canManage(gb):
	case p.UserID == c.id:
		return ErrPermissionDenied
	default:
		return ErrNotFound
	}
	if gb.Status == groupbuy.GroupBuyStatusDraft || gb.Status == groupbuy.GroupBuyStatusArchived {
		return failed("草稿與已封存的團購不能審核提出")
	}
	if p.Status != groupbuy.ProposalPending {
		return failed("這一筆已經處理過了")
	}
	if p.Version != version {
		return domainerr.WithReason(ErrAborted, domainerr.ReasonConflict, "提出的內容剛被改過，請重新整理")
	}
	return nil
}

// AcceptProposal turns a pending proposal into a proposed product and an
// unordered line in its proposer's order, made when they have none (PX-10
// to PX-14, algorithms.md A-22).
func (s *GroupBuyService) AcceptProposal(ctx context.Context, in AcceptProposalInput) (*groupbuy.Proposal, *OrderView, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	imgs, err := s.checkImages(ctx, userID, role, []imageKeyUse{{in.ImageKey, image.PurposeProduct}})
	if err != nil {
		return nil, nil, err
	}

	now := s.now()
	stored, order, gb, err := s.repo.AcceptProposal(ctx, in.ProposalID, c.id,
		func(gb *groupbuy.GroupBuy, p *groupbuy.Proposal) error {
			return reviewCheck(c, gb, p, in.ExpectedVersion)
		},
		func(gb *groupbuy.GroupBuy, p *groupbuy.Proposal, contact *groupbuy.ProposerContact) (*groupbuy.Order, error) {
			if contact == nil {
				return nil, nil // only an order they have can take the line
			}
			code, _, err := auth.NewSecret()
			if err != nil {
				return nil, err
			}
			return &groupbuy.Order{
				PickupCode: code,
				ID:         uuid.NewString(), GroupBuyID: gb.ID, UserID: p.UserID,
				ContactPlatform: contact.Platform, ContactHandle: contact.Handle,
				NoticeAgreedAt: contact.NoticeAgreedAt,
				CreatedAt:      now, UpdatedAt: now,
			}, nil
		},
		func(tx groupbuy.OrderTx, gb *groupbuy.GroupBuy, p *groupbuy.Proposal, o *groupbuy.Order, isNew, suspended bool) (*groupbuy.Product, *groupbuy.OrderWrite, error) {
			if isNew && suspended {
				return nil, nil, failed("提出的人已被停權，不能替他建立訂單")
			}
			product, err := acceptedProduct(gb, p, in, imgs)
			if err != nil {
				return nil, nil, err
			}
			told, err := s.amountRose(c.id, gb, o)
			if err != nil {
				return nil, nil, err
			}
			// The order's totals, the notice and the answer read the
			// group buy's products, which do not have this one yet.
			gb.Products = append(gb.Products, product)
			spec := product.Specs[0]
			// The line is priced as ordering it would be.
			w, _, _, err := applyWants(tx, gb, map[string]*groupbuy.LockedSpec{spec.ID: {
				ID: spec.ID, ProductID: product.ID, PriceFinal: spec.PriceFinal, VIPPriceFinal: spec.VIPPriceFinal,
				ProxyFeeFinal: spec.ProxyFeeFinal, VIPProxyFeeFinal: spec.VIPProxyFeeFinal, Proposed: true,
			}}, o, []DesiredQuantity{{SpecID: spec.ID, Quantity: in.Quantity}}, now, false)
			if err != nil {
				return nil, nil, err
			}
			o.UpdatedAt = now
			w.Notices = told
			p.Status, p.ProductID, p.DecidedBy, p.DecidedAt, p.UpdatedAt = groupbuy.ProposalAccepted, product.ID, c.id, &now, now
			return product, w, nil
		})
	if err != nil {
		return nil, nil, err
	}
	v, err := s.orderView(gb, order)
	if err != nil {
		return nil, nil, err
	}
	return stored, v, nil
}

// acceptedProduct is the product accepting p makes (PX-12): the reviewer's
// name, price and picture, the proposal's link and spec, no rate, rounding
// or limit of its own.
func acceptedProduct(gb *groupbuy.GroupBuy, p *groupbuy.Proposal, in AcceptProposalInput, imgs *imageCheck) (*groupbuy.Product, error) {
	product, errs := checkProduct(ProductInput{
		Name: strings.TrimSpace(in.Name), PriceOriginal: in.PriceOriginal, ImageKey: in.ImageKey, SourceURL: p.URL,
		Specs: []SpecInput{{Name: p.SpecName}},
	}, gb.PricingMode, imgs, nil)
	if len(errs) > 0 {
		return nil, firstInvalid(errs)
	}
	if in.Quantity < 1 {
		return nil, fmt.Errorf("%w: 數量至少要 1", ErrInvalidArgument)
	}
	if err := groupbuy.CheckLineQuantity(in.Quantity); err != nil {
		return nil, err
	}
	// Set before pricing: what a proposed product costs may depend on it.
	product.ProposedBy = p.UserID
	newProduct(gb, product)
	if errs := priceLimitErrors(product); len(errs) > 0 {
		return nil, firstInvalid(errs)
	}
	return product, nil
}

// RejectProposal refuses a pending proposal, keeping it and the reason for
// its proposer (PX-15).
func (s *GroupBuyService) RejectProposal(ctx context.Context, proposalID string, expectedVersion int, reason string) (*groupbuy.Proposal, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	now := s.now()
	stored, _, err := s.repo.RejectProposal(ctx, proposalID, c.id, func(gb *groupbuy.GroupBuy, p *groupbuy.Proposal) error {
		if err := reviewCheck(c, gb, p, expectedVersion); err != nil {
			return err
		}
		if err := groupbuy.CheckRunes("原因", reason, groupbuy.MaxRejectReasonRunes); err != nil {
			return err
		}
		p.Status, p.RejectReason, p.DecidedBy, p.DecidedAt, p.UpdatedAt = groupbuy.ProposalRejected, reason, c.id, &now, now
		return nil
	})
	if err != nil {
		return nil, err
	}
	return stored, nil
}

// ConvertProposedProduct lists a proposed product for everyone (PX-32,
// PX-33). Its lines stay as they are, and it cannot be turned back.
func (s *GroupBuyService) ConvertProposedProduct(ctx context.Context, productID string) (*groupbuy.Product, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	return s.repo.ConvertProposedProduct(ctx, productID, func(gb *groupbuy.GroupBuy, p *groupbuy.Product) error {
		if err := checkOneProductWrite(c, gb, p); err != nil {
			return err
		}
		if p.ProposedBy == "" {
			return failed("這項商品已經是上架商品")
		}
		return nil
	})
}
