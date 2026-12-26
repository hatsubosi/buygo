package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
)

// notices is one row for each recipient, due after notify.Delay. Nobody is
// told what they did themselves (NT-16), and "" is nobody: a walk-in.
func notices(kind notify.Kind, actorID, contextID, subjectID string, now time.Time, userIDs ...string) []notify.Pending {
	var out []notify.Pending
	for _, id := range userIDs {
		if id == "" || id == actorID {
			continue
		}
		out = append(out, notify.Pending{
			Kind: kind, UserID: id, ContextID: contextID, SubjectID: subjectID,
			CreatedAt: now, NotBefore: now.Add(notify.Delay),
		})
	}
	return out
}

// paymentNotices is what a manager's confirmation or rejection records for
// the person who reported the payment (NT-04): nothing for a payment a
// manager recorded for them.
func paymentNotices(kind notify.Kind, actorID, ownerID, contextID string, rec *payment.Record, now time.Time) []notify.Pending {
	if rec.RecordedBy != ownerID {
		return nil
	}
	return notices(kind, actorID, contextID, rec.ID, now, ownerID)
}

// AddressService is a person's own address and notification switches
// (NT-02, NT-10 to NT-12).
type AddressService struct {
	repo   notify.AddressRepository
	now    func() time.Time
	mailOn bool
}

// NewAddressService creates an AddressService; mailOn is whether the site
// sends mail at all.
func NewAddressService(repo notify.AddressRepository, now func() time.Time, mailOn bool) *AddressService {
	return &AddressService{repo: repo, now: now, mailOn: mailOn}
}

// Addresses is what the profile page shows besides the account itself.
type Addresses struct {
	// Pending is the address waiting for its link, "" for none.
	Pending     string
	MailEnabled bool
}

// Of returns the caller's pending address and whether the site sends mail.
func (s *AddressService) Of(ctx context.Context, userID string) (Addresses, error) {
	out := Addresses{MailEnabled: s.mailOn}
	change, err := s.repo.PendingChange(ctx, userID, s.now())
	if err != nil || change == nil {
		return out, err
	}
	out.Pending = change.Email
	return out, nil
}

// signedInPerson refuses access tokens: a leaked one must not move where the
// mail goes, or switch it off (TK-05).
func signedInPerson(ctx context.Context) (string, error) {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return "", ErrUnauthorized
	}
	if id.ViaToken {
		return "", ErrPermissionDenied
	}
	return id.UserID, nil
}

// RequestConfirmation sends a confirmation letter to address, which becomes
// the caller's address once the link in it is used. "" means the one already
// waiting, or else the current unconfirmed one.
func (s *AddressService) RequestConfirmation(ctx context.Context, address string) error {
	userID, err := signedInPerson(ctx)
	if err != nil {
		return err
	}
	if !s.mailOn {
		return precondition("這個網站沒有開啟寄信")
	}
	address = strings.TrimSpace(address)
	if address != "" {
		if err := notify.CheckAddress(address); err != nil {
			return err
		}
	}
	now := s.now()
	return s.repo.RequestChange(ctx, userID, func(cur notify.AddressState, sentTo func(string, time.Time) (int, error),
		sentBy func(time.Time) (int, error)) (*notify.EmailChange, []notify.Pending, error) {
		to := address
		if to == "" {
			switch {
			case cur.Change != nil && cur.Change.ExpiresAt.After(now):
				to = cur.Change.Email
			case cur.Email != "" && !cur.Confirmed:
				to = cur.Email
			default:
				return nil, nil, invalid("請填寫信箱")
			}
			if err := notify.CheckAddress(to); err != nil {
				return nil, nil, err
			}
		}
		if cur.Confirmed && to == cur.Email {
			return nil, nil, invalid("這個信箱已經確認過了")
		}
		if cur.Change != nil && now.Sub(cur.Change.CreatedAt) < notify.RequestInterval {
			return nil, nil, tooOften("剛要求過確認信，請 2 分鐘後再試")
		}
		n, err := sentTo(to, now.Add(-notify.MaxPerAddressWindow))
		if err != nil {
			return nil, nil, err
		}
		if n >= notify.MaxPerAddress {
			return nil, nil, tooOften("這個信箱今天已經寄過太多次確認信，請明天再試")
		}
		if n, err = sentBy(now.Add(-notify.MaxPerAddressWindow)); err != nil {
			return nil, nil, err
		}
		if n >= notify.MaxPerRequester {
			return nil, nil, tooOften("你今天要求的確認信太多了，請明天再試")
		}
		next := &notify.EmailChange{UserID: userID, Email: to, CreatedAt: now, ExpiresAt: now.Add(notify.ChangeTTL)}
		// The same address keeps its link, so the letter already sent still
		// works; another address gets a new one, so an old link confirms
		// nothing.
		if cur.Change != nil && cur.Change.Email == to && cur.Change.ExpiresAt.After(now) {
			next.Token = cur.Change.Token
		} else if next.Token, _, err = auth.NewSecret(); err != nil {
			return nil, nil, err
		}
		return next, []notify.Pending{{
			Kind: notify.KindConfirmEmail, UserID: userID, ContextID: userID, SubjectID: userID,
			CreatedAt: now, NotBefore: now,
		}}, nil
	})
}

// Confirm uses the link of a confirmation letter. It works for the signed-in
// owner of the request only.
func (s *AddressService) Confirm(ctx context.Context, token string) error {
	userID, err := signedInPerson(ctx)
	if err != nil {
		return err
	}
	if token == "" {
		return ErrNotFound
	}
	return s.repo.Confirm(ctx, userID, token, s.now())
}

// SetSwitches writes the caller's notification switches; nil leaves one as it
// is.
func (s *AddressService) SetSwitches(ctx context.Context, activity, deadline *bool) error {
	userID, err := signedInPerson(ctx)
	if err != nil {
		return err
	}
	return s.repo.SetSwitches(ctx, userID, activity, deadline)
}

// TurnOff switches a class off for the holder of an unsubscribe token; it
// needs no login.
func (s *AddressService) TurnOff(ctx context.Context, token string, class notify.Class) error {
	if class != notify.ClassActivity && class != notify.ClassDeadline {
		return invalid("unknown notification class")
	}
	if token == "" {
		return ErrNotFound
	}
	return s.repo.TurnOff(ctx, token, class)
}

func precondition(msg string) error { return fmt.Errorf("%w: %s", ErrFailedPrecondition, msg) }

func tooOften(msg string) error { return fmt.Errorf("%w: %s", ErrResourceExhausted, msg) }

// amountRose is what a manager's write of one order records: its member hears
// of it when what they owe went up (NT-17). Call it before the change.
func (s *GroupBuyService) amountRose(actorID string, gb *groupbuy.GroupBuy, o *groupbuy.Order) (groupbuy.OrderNotices, error) {
	if !s.mailOn {
		return nil, nil
	}
	before, err := gb.Payable(o)
	if err != nil {
		return nil, err
	}
	return func(gb *groupbuy.GroupBuy, after *groupbuy.Order) ([]notify.Pending, error) {
		now, err := gb.Payable(after)
		if err != nil || now <= before {
			return nil, err
		}
		return notices(notify.KindAmountDue, actorID, after.ID, after.ID, s.now(), after.UserID), nil
	}, nil
}

// sharesRaised is amountRose for every order a cost share is confirmed on.
func (s *GroupBuyService) sharesRaised(actorID string, gb *groupbuy.GroupBuy, basis []groupbuy.OrderBasis, shares []*groupbuy.CostShare) []notify.Pending {
	if !s.mailOn {
		return nil
	}
	added := make(map[string]int64, len(shares))
	for _, sh := range shares {
		added[sh.OrderID] = sh.Amount
	}
	after := slices.Clone(basis)
	for i := range after {
		after[i].Totals.CostShares += added[after[i].OrderID]
	}
	return s.basisRose(actorID, gb, basis, after)
}

// basisRose records the orders of after that owe more than in before.
func (s *GroupBuyService) basisRose(actorID string, gb *groupbuy.GroupBuy, before, after []groupbuy.OrderBasis) []notify.Pending {
	if !s.mailOn {
		return nil
	}
	pricing := gb.Pricing()
	was := make(map[string]int64, len(before))
	for _, b := range before {
		was[b.OrderID] = pricing.Amounts(b.Totals).Summary.Payable
	}
	var out []notify.Pending
	for _, b := range after {
		if old, ok := was[b.OrderID]; ok && pricing.Amounts(b.Totals).Summary.Payable > old {
			out = append(out, notices(notify.KindAmountDue, actorID, b.OrderID, b.OrderID, s.now(), b.User.ID)...)
		}
	}
	return out
}

// registrationRose is amountRose for a registration a manager changes. Call
// it before the change.
func (s *EventService) registrationRose(tx event.RegistrationTx, actorID string, r *event.Registration) {
	if !s.mailOn {
		return
	}
	before := r.Summary().Payable
	tx.Notices(func(after *event.Registration) []notify.Pending {
		if after.Summary().Payable <= before {
			return nil
		}
		return notices(notify.KindAmountDue, actorID, after.ID, after.ID, s.now(), after.UserID)
	})
}

// remindEvery is how often 通知還沒付清的人 may be pressed (NT-19).
const remindEvery = 24 * time.Hour

// checkRemind is what both reminders require of a group buy or an event the
// caller runs.
func checkRemind(mailOn bool, status lifecycle.Status, reminded *time.Time, now time.Time) error {
	switch {
	case !mailOn:
		return failed("這個網站沒有開啟寄信")
	case status == lifecycle.Draft:
		return failed("還是草稿，沒有人可以通知")
	case status == lifecycle.Archived:
		return failed("已封存，不能再通知")
	case reminded != nil && now.Sub(*reminded) < remindEvery:
		return failed("24 小時內已經通知過")
	}
	return nil
}

// reminder is one row for the holder of an unpaid order or registration,
// due at once.
func reminder(actorID, id, userID string, now time.Time) []notify.Pending {
	rows := notices(notify.KindAmountDueReminder, actorID, id, id, now, userID)
	for i := range rows {
		rows[i].NotBefore = now
	}
	return rows
}

// RemindUnpaidGroupBuy tells every member of the group buy who still has
// something to pay and report, for the people who run it (NT-19). It
// returns how many were recorded.
func (s *GroupBuyService) RemindUnpaidGroupBuy(ctx context.Context, id string) (int, error) {
	c, err := managerCaller(ctx)
	if err != nil {
		return 0, err
	}
	now := s.now()
	return s.repo.RemindUnpaid(ctx, id, now, func(gb *groupbuy.GroupBuy, orders []*groupbuy.Order) ([]notify.Pending, error) {
		if err := manageCheck(c, gb); err != nil {
			return nil, err
		}
		if err := checkRemind(s.mailOn, gb.Status, gb.UnpaidRemindedAt, now); err != nil {
			return nil, err
		}
		var out []notify.Pending
		for _, o := range orders {
			totals, err := gb.OrderTotals(o)
			if err != nil {
				return nil, err
			}
			if gb.Pricing().Amounts(totals).Summary.Unreported() > 0 {
				out = append(out, reminder(c.id, o.ID, o.UserID, now)...)
			}
		}
		return out, nil
	})
}

// RemindUnpaidEvent is RemindUnpaidGroupBuy for an event's registrations.
func (s *EventService) RemindUnpaidEvent(ctx context.Context, id string) (int, error) {
	c, err := managerCaller(ctx)
	if err != nil {
		return 0, err
	}
	now := s.now()
	return s.repo.RemindUnpaid(ctx, id, now, func(ev *event.Event, regs []*event.Registration) ([]notify.Pending, error) {
		if err := manageCheck(c, ev); err != nil {
			return nil, err
		}
		if err := checkRemind(s.mailOn, ev.Status, ev.UnpaidRemindedAt, now); err != nil {
			return nil, err
		}
		var out []notify.Pending
		for _, r := range regs {
			if r.Summary().Unreported() > 0 {
				out = append(out, reminder(c.id, r.ID, r.UserID, now)...)
			}
		}
		return out, nil
	})
}

// linked tells the owner when the store link of o goes from none to one;
// call it before o changes.
func (s *GroupBuyService) linked(actorID string, gb *groupbuy.GroupBuy, o *groupbuy.Order) groupbuy.OrderNotices {
	if !s.mailOn || gb.StoreLink(o) != "" {
		return nil
	}
	return func(gb *groupbuy.GroupBuy, after *groupbuy.Order) ([]notify.Pending, error) {
		if gb.StoreLink(after) == "" {
			return nil, nil
		}
		return notices(notify.KindStoreLink, actorID, after.ID, after.ID, s.now(), after.UserID), nil
	}
}

// both is the letters of two decisions on one write; either may be nil.
func both(a, b groupbuy.OrderNotices) groupbuy.OrderNotices {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	return func(gb *groupbuy.GroupBuy, after *groupbuy.Order) ([]notify.Pending, error) {
		first, err := a(gb, after)
		if err != nil {
			return nil, err
		}
		second, err := b(gb, after)
		return append(first, second...), err
	}
}

// runNotices are the letters about a group buy or an event itself, where
// the run is both the context and the subject; none when the site sends no
// mail.
func runNotices(mailOn bool, kind notify.Kind, actorID, id string, now time.Time, userIDs ...string) []notify.Pending {
	if !mailOn {
		return nil
	}
	return notices(kind, actorID, id, id, now, userIDs...)
}
