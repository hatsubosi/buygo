package service

import (
	"context"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// Featured is the one item the home page features (A-15). Exactly one of
// GroupBuyID and EventID is set.
type Featured struct {
	GroupBuyID         string
	EventID            string
	Title              string
	CoverImageKey      string
	CreatorDisplayName string
	Deadline           *time.Time
	// ItemCount is the number of products (group buy) or items (event).
	ItemCount int
	// TakesProposals: members may propose products in the group buy.
	TakesProposals bool
}

// EventHomeSource is what the home page takes from events (A-15): the
// registration-open event to feature when no group buy is open, in the same
// order as group buys (nil when there is none), and the caller's
// registrations with something left to pay.
type EventHomeSource interface {
	FeaturedEvent(ctx context.Context, now time.Time) (*Featured, error)
	RegistrationTodos(ctx context.Context) ([]*Todo, error)
	// ConfirmTodos lists the events with payments waiting for the caller.
	ConfirmTodos(ctx context.Context) ([]*Todo, error)
}

// Todo is one thing the caller must do (A-15 GetMyTodos). Exactly one of
// GroupBuyID and EventID is set; Amount is what is still to pay and report
// for groupbuy.TodoPayDifference, Count the payments waiting for
// groupbuy.TodoConfirmPayments or the proposals waiting for
// groupbuy.TodoReviewProposals.
type Todo struct {
	Kind       groupbuy.TodoKind
	GroupBuyID string
	EventID    string
	Title      string
	Amount     int64
	Count      int
}

// HomeService serves the home page (A-15): the featured item and the
// caller's to-do list, from group buys and events.
type HomeService struct {
	groupBuys *GroupBuyService
	events    EventHomeSource
}

// NewHomeService builds the service; with events nil only group buys count.
func NewHomeService(groupBuys *GroupBuyService, events EventHomeSource) *HomeService {
	return &HomeService{groupBuys: groupBuys, events: events}
}

// GetHomeFeatured returns the effectively open group buy with the nearest
// deadline, else the newest without a deadline; failing that the event
// source's pick; nil when nothing is open.
func (s *HomeService) GetHomeFeatured(ctx context.Context) (*Featured, error) {
	now := s.groupBuys.now()
	gb, err := s.groupBuys.repo.GetFeatured(ctx, now)
	if err != nil {
		return nil, err
	}
	if gb != nil {
		f := &Featured{GroupBuyID: gb.ID, Title: gb.Title, CoverImageKey: gb.CoverImageKey,
			Deadline: gb.Deadline, ItemCount: len(gb.ListedProducts()), TakesProposals: gb.ProposalsOpen}
		if gb.Creator != nil {
			f.CreatorDisplayName = gb.Creator.DisplayName
		}
		return f, nil
	}
	if s.events == nil {
		return nil, nil
	}
	return s.events.FeaturedEvent(ctx, now)
}

// GetMyTodos lists what the caller must do on their own orders, newest
// order first, then by order ID, and within an order in the order choose
// pickup, pay, fill in the store system (archived group buys give none);
// then the registrations with something to pay, newest first; then, for
// what the caller runs, the payments waiting to be confirmed (group buys),
// the proposals waiting for review (PX-36) and the events' payments.
func (s *HomeService) GetMyTodos(ctx context.Context) ([]*Todo, error) {
	views, err := s.groupBuys.myOrderViews(ctx)
	if err != nil {
		return nil, err
	}
	todos := []*Todo{}
	for _, v := range views {
		for _, kind := range v.GroupBuy.Todos(v.Order, v.Amounts) {
			t := &Todo{Kind: kind, GroupBuyID: v.GroupBuy.ID, Title: v.GroupBuy.Title}
			if kind == groupbuy.TodoPayDifference {
				t.Amount = v.Amounts.Summary.Unreported()
			}
			todos = append(todos, t)
		}
	}
	var events []*Todo
	if s.events != nil {
		regs, err := s.events.RegistrationTodos(ctx)
		if err != nil {
			return nil, err
		}
		todos = append(todos, regs...)
		if events, err = s.events.ConfirmTodos(ctx); err != nil {
			return nil, err
		}
	}
	// myOrderViews has refused a signed-out caller.
	waiting, err := s.groupBuys.repo.WaitingPayments(ctx, callerOf(ctx).id)
	if err != nil {
		return nil, err
	}
	for _, w := range waiting {
		todos = append(todos, &Todo{Kind: groupbuy.TodoConfirmPayments, GroupBuyID: w.ID, Title: w.Title, Count: w.Count})
	}
	proposed, err := s.groupBuys.repo.WaitingProposals(ctx, callerOf(ctx).id)
	if err != nil {
		return nil, err
	}
	for _, w := range proposed {
		todos = append(todos, &Todo{Kind: groupbuy.TodoReviewProposals, GroupBuyID: w.ID, Title: w.Title, Count: w.Count})
	}
	return append(todos, events...), nil
}
