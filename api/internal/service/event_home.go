package service

import (
	"context"
	"math"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

var _ EventHomeSource = (*EventService)(nil)

// FeaturedEvent is the registration-open event to feature (A-15), or nil.
func (s *EventService) FeaturedEvent(ctx context.Context, now time.Time) (*Featured, error) {
	ev, err := s.repo.GetFeatured(ctx, now)
	if err != nil || ev == nil {
		return nil, err
	}
	f := &Featured{EventID: ev.ID, Title: ev.Title, CoverImageKey: ev.CoverImageKey,
		Deadline: ev.RegistrationDeadline, ItemCount: len(ev.Items)}
	if ev.Creator != nil {
		f.CreatorDisplayName = ev.Creator.DisplayName
	}
	return f, nil
}

// RegistrationTodos lists the caller's registrations with something to
// pay and not reported yet (A-15: the one kind for registrations), newest
// first. An archived event asks for nothing, like an archived group buy.
func (s *EventService) RegistrationTodos(ctx context.Context) ([]*Todo, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	regs, events, _, err := s.repo.ListUserRegistrations(ctx, c.id, math.MaxInt32, 0)
	if err != nil {
		return nil, err
	}
	var todos []*Todo
	for _, r := range regs {
		if due := events[r.EventID].PayDue(r); due > 0 {
			todos = append(todos, &Todo{Kind: groupbuy.TodoPayDifference, EventID: r.EventID,
				Title: events[r.EventID].Title, Amount: due})
		}
	}
	return todos, nil
}

// ConfirmTodos lists the events the caller runs that have payments waiting.
func (s *EventService) ConfirmTodos(ctx context.Context) ([]*Todo, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	waiting, err := s.repo.WaitingPayments(ctx, c.id)
	if err != nil {
		return nil, err
	}
	todos := make([]*Todo, 0, len(waiting))
	for _, w := range waiting {
		todos = append(todos, &Todo{Kind: groupbuy.TodoConfirmPayments, EventID: w.ID, Title: w.Title, Count: w.Count})
	}
	return todos, nil
}
