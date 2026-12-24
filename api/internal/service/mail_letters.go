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
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// MailSubjects reads what a letter is about, as it is at the moment of
// sending; nil results are things that no longer exist.
type MailSubjects interface {
	OrderSubject(ctx context.Context, orderID string) (*groupbuy.GroupBuy, *groupbuy.Order, error)
	RegistrationSubject(ctx context.Context, registrationID string) (*event.Event, *event.Registration, error)
	// RunSubject reads the group buy or the event with this ID.
	RunSubject(ctx context.Context, id string) (*groupbuy.GroupBuy, *event.Event, error)
	// PendingPayments counts its payments waiting for confirmation.
	PendingPayments(ctx context.Context, id string) (int, error)
	// Reminder reads what a deadline reminder to userID is about; nil once
	// it may no longer be told.
	Reminder(ctx context.Context, id, userID string, now time.Time) (*notify.Reminder, error)
}

// MailStore is what the sending loop reads and writes.
type MailStore interface {
	notify.Outbox
	MailSubjects
	// Snapshot runs read so that every read of subjects and payments made
	// with its ctx sees one moment.
	Snapshot(ctx context.Context, read func(ctx context.Context) error) error
}

// oncePerLetter reads each subject of a letter a single time.
type oncePerLetter struct {
	MailSubjects
	read map[string]any
}

type orderRead struct {
	gb *groupbuy.GroupBuy
	o  *groupbuy.Order
}

type registrationRead struct {
	ev  *event.Event
	reg *event.Registration
}

func (c *oncePerLetter) OrderSubject(ctx context.Context, id string) (*groupbuy.GroupBuy, *groupbuy.Order, error) {
	if r, ok := c.read["order "+id].(orderRead); ok {
		return r.gb, r.o, nil
	}
	gb, o, err := c.MailSubjects.OrderSubject(ctx, id)
	if err == nil {
		c.read["order "+id] = orderRead{gb, o}
	}
	return gb, o, err
}

func (c *oncePerLetter) RegistrationSubject(ctx context.Context, id string) (*event.Event, *event.Registration, error) {
	if r, ok := c.read["registration "+id].(registrationRead); ok {
		return r.ev, r.reg, nil
	}
	ev, reg, err := c.MailSubjects.RegistrationSubject(ctx, id)
	if err == nil {
		c.read["registration "+id] = registrationRead{ev, reg}
	}
	return ev, reg, err
}

// entry is what one row puts in a letter.
type entry struct {
	// what happened, as the subject says it when it is the only thing.
	what  string
	lines []string
	title string
	link  string
	// review marks the outcome of a reported payment.
	review bool
}

// composers writes the entry of each kind, nil when the row no longer holds
// (A-20 has the table of conditions).
var composers map[notify.Kind]func(*MailService, context.Context, notify.Row) (*entry, error)

func init() {
	composers = map[notify.Kind]func(*MailService, context.Context, notify.Row) (*entry, error){
		notify.KindPaymentConfirmed:  reviewed(payment.RecordConfirmed, "付款已確認", "你回報的 %s 付款已確認。"),
		notify.KindPaymentRejected:   reviewed(payment.RecordRejected, "付款被退回", "你回報的 %s 付款被退回，詳情請到網站查看。"),
		notify.KindAmountDue:         (*MailService).amountDue,
		notify.KindAmountDueReminder: (*MailService).unpaidReminder,
		notify.KindArrived:           (*MailService).arrived,
		notify.KindStoreLink:         (*MailService).storeLink,
		notify.KindManagerAdded:      (*MailService).managerAdded,
		notify.KindMadeCreator:       (*MailService).madeCreator,
		notify.KindPaymentReported:   (*MailService).paymentReported,
		notify.KindDeadlineSoon:      (*MailService).deadlineSoon,
		notify.KindProposalAccepted:  (*MailService).proposalAccepted,
		notify.KindProposalRejected:  (*MailService).proposalRejected,
		notify.KindBundleSettled:     (*MailService).bundleLetter,
		notify.KindBundleOwner:       (*MailService).bundleLetter,
	}
}

// reviewed is the entry of a payment's outcome, told while the record still
// has that status.
func reviewed(status payment.RecordStatus, what, line string) func(*MailService, context.Context, notify.Row) (*entry, error) {
	return func(s *MailService, ctx context.Context, r notify.Row) (*entry, error) {
		facts, err := s.outbox.Payments(ctx, []string{r.SubjectID})
		if err != nil {
			return nil, err
		}
		f, ok := facts[r.SubjectID]
		if !ok || f.OwnerID != r.UserID || f.Status != string(status) {
			return nil, nil // gone, or changed again since
		}
		link := s.link("g", f.GroupBuyID, "order")
		if f.EventID != "" {
			link = s.link("e", f.EventID)
		}
		return &entry{what: what, lines: []string{fmt.Sprintf(line, twd(f.Amount))}, title: f.Title, link: link, review: true}, nil
	}
}

// owed is an order or a registration the recipient still has something to do
// about.
type owed struct {
	gb    *groupbuy.GroupBuy
	order *groupbuy.Order
	ev    *event.Event
	reg   *event.Registration
}

// owedBy reads the order or registration id if it is userID's; nil if not.
func (s *MailService) owedBy(ctx context.Context, id, userID string) (*owed, error) {
	gb, o, err := s.subjects.OrderSubject(ctx, id)
	if err != nil {
		return nil, err
	}
	if o != nil {
		if o.UserID != userID {
			return nil, nil
		}
		return &owed{gb: gb, order: o}, nil
	}
	ev, reg, err := s.subjects.RegistrationSubject(ctx, id)
	if err != nil || reg == nil || reg.UserID != userID {
		return nil, err
	}
	return &owed{ev: ev, reg: reg}, nil
}

func (s *MailService) orderEntry(o *owed, what string, lines ...string) *entry {
	return &entry{what: what, lines: lines, title: o.gb.Title, link: s.link("g", o.gb.ID, "order")}
}

const amountSubject = "有款項要補"

func amountLine(amount int64) string {
	return fmt.Sprintf("目前應補 %s。付完請到網站回報。", twd(amount))
}

// todos is what the home page asks of the order's owner (A-15), and what is
// still to pay and report.
func todos(o *owed) ([]groupbuy.TodoKind, int64, error) {
	totals, err := o.gb.OrderTotals(o.order)
	if err != nil {
		return nil, 0, err
	}
	amounts := o.gb.Pricing().Amounts(totals)
	return o.gb.Todos(o.order, amounts), amounts.Summary.Unreported(), nil
}

// registrationDue is either amount letter about a registration: not while the
// event is a draft, which its member cannot open, nor once PayDue is 0.
func (s *MailService) registrationDue(o *owed) *entry {
	due := o.ev.PayDue(o.reg)
	if due <= 0 || o.ev.Status == lifecycle.Draft {
		return nil
	}
	return &entry{what: amountSubject, lines: []string{amountLine(due)}, title: o.ev.Title, link: s.link("e", o.ev.ID)}
}

// amountDue is told while the home page would ask for the payment.
func (s *MailService) amountDue(ctx context.Context, r notify.Row) (*entry, error) {
	o, err := s.owedBy(ctx, r.SubjectID, r.UserID)
	if err != nil || o == nil {
		return nil, err
	}
	if o.reg != nil {
		return s.registrationDue(o), nil
	}
	asked, due, err := todos(o)
	if err != nil || o.gb.Status == groupbuy.GroupBuyStatusDraft || !slices.Contains(asked, groupbuy.TodoPayDifference) {
		return nil, err
	}
	return s.orderEntry(o, amountSubject, amountLine(due)), nil
}

// composeActivity writes one letter from the rows of one context that still
// hold.
func (s *MailService) composeActivity(ctx context.Context, email string, rows []notify.Row) (*letter, error) {
	slices.SortFunc(rows, func(a, b notify.Row) int { return strings.Compare(a.ID, b.ID) })
	var held []notify.Row
	var whats, lines, links []string
	var title string
	reviews := true
	// One line for each thing: a second row of a kind and subject, left by a
	// write after the first was claimed, ends with the first.
	type thing struct {
		kind    notify.Kind
		subject string
	}
	once := *s
	once.subjects = &oncePerLetter{MailSubjects: s.subjects, read: map[string]any{}}
	// One moment for the whole letter, so its amounts agree.
	err := s.snapshots.Snapshot(ctx, func(ctx context.Context) error {
		told := map[thing]bool{}
		// The rows about bundles say one thing together (BD-47): each is read now, and their entry stands where the first of
		// them that holds does.
		bundles, holding, err := once.bundleEntry(ctx, rows)
		if err != nil {
			return err
		}
		add := func(e *entry) {
			title, reviews = e.title, reviews && e.review
			whats = appendNew(whats, e.what)
			links = appendNew(links, e.link)
			for _, line := range e.lines {
				// The same line twice says one thing; two payments of one amount
				// are two.
				if e.review {
					lines = append(lines, line)
				} else {
					lines = appendNew(lines, line)
				}
			}
		}
		for _, r := range rows {
			if isBundleKind(r.Kind) {
				if holding[r.ID] {
					held = append(held, r)
					if bundles != nil {
						add(bundles)
						bundles = nil
					}
				}
				continue
			}
			k := thing{r.Kind, r.SubjectID}
			if sent, seen := told[k]; seen {
				if sent {
					held = append(held, r)
				}
				continue
			}
			words, ok := composers[r.Kind]
			if !ok {
				return fmt.Errorf("mail: no words for kind %q", r.Kind)
			}
			e, err := words(&once, ctx, r)
			if err != nil {
				return err
			}
			told[k] = e != nil
			if e == nil {
				continue
			}
			held = append(held, r)
			add(e)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(held) == 0 {
		return nil, nil
	}
	subject := whats[0]
	switch {
	case len(whats) == 1:
	case reviews:
		subject = "付款有更新"
	default:
		subject = fmt.Sprintf("有 %d 件事", len(whats))
	}
	title = oneLine(title)
	token, _, err := auth.NewSecret()
	if err != nil {
		return nil, err
	}
	token, err = s.outbox.UnsubscribeToken(ctx, held[0].UserID, token)
	if err != nil {
		return nil, err
	}
	// What the footer turns off.
	class, what := notify.ClassActivity, "訂單、報名與經營的通知信"
	if held[0].Kind == notify.KindDeadlineSoon {
		class, what = notify.ClassDeadline, "快截止提醒信"
	}
	off := s.link("notifications", "off", token, string(class))
	body := "「" + title + "」\n\n" + strings.Join(lines, "\n") + "\n\n" + strings.Join(links, "\n") + "\n\n" +
		"--\n不想再收到" + what + "，請打開：\n" + off + "\n"
	header := ""
	if s.origin.Scheme == "https" {
		header = off
	}
	return &letter{class: class, rows: held,
		msg: s.message(held, email, "「"+title+"」"+subject, body, header)}, nil
}

func appendNew(list []string, v string) []string {
	if slices.Contains(list, v) {
		return list
	}
	return append(list, v)
}

// unpaidReminder is told while there is something left to report and it is
// neither a draft nor archived: the manager asked, whenever payment is due.
func (s *MailService) unpaidReminder(ctx context.Context, r notify.Row) (*entry, error) {
	o, err := s.owedBy(ctx, r.SubjectID, r.UserID)
	if err != nil || o == nil {
		return nil, err
	}
	if o.reg != nil {
		return s.registrationDue(o), nil
	}
	_, due, err := todos(o)
	if err != nil || due <= 0 || o.gb.Status == groupbuy.GroupBuyStatusDraft ||
		o.gb.Status == groupbuy.GroupBuyStatusArchived {
		return nil, err
	}
	return s.orderEntry(o, amountSubject, amountLine(due)), nil
}

// arrived is told while the order has pieces in the country that nobody has
// handed over yet. It says nothing of picking them up, which for a delivery
// is not so; it asks for a pickup choice when the home page does, and what is
// still to pay goes with it.
func (s *MailService) arrived(ctx context.Context, r notify.Row) (*entry, error) {
	o, err := s.owedBy(ctx, r.SubjectID, r.UserID)
	if err != nil || o == nil || o.order == nil || o.gb.Status == groupbuy.GroupBuyStatusArchived {
		return nil, err
	}
	here := func(i *groupbuy.OrderItem) bool { return i.Status == groupbuy.OrderItemStatusArrivedDomestic }
	if !slices.ContainsFunc(o.order.Items, here) {
		return nil, nil
	}
	asked, due, err := todos(o)
	if err != nil {
		return nil, err
	}
	lines := []string{"有商品已到國內。"}
	if slices.Contains(asked, groupbuy.TodoChoosePickup) {
		lines = append(lines, "請到網站選取貨方式。")
	}
	if due > 0 {
		lines = append(lines, amountLine(due))
	}
	return s.orderEntry(o, "商品到國內了", lines...), nil
}

// storeLink is told while the home page would ask to fill in the store system.
func (s *MailService) storeLink(ctx context.Context, r notify.Row) (*entry, error) {
	o, err := s.owedBy(ctx, r.SubjectID, r.UserID)
	if err != nil || o == nil || o.order == nil {
		return nil, err
	}
	asked, _, err := todos(o)
	if err != nil || !slices.Contains(asked, groupbuy.TodoFillStoreSystem) {
		return nil, err
	}
	return s.orderEntry(o, "請填超商資料", "超商取貨連結已經有了。請到超商系統填寫取貨資料，填完到網站回報。"), nil
}

// run is a group buy or an event as the letters to the people running it see
// it.
type run struct {
	title, noun, creatorID string
	managerIDs             []string
	archived               bool
	// path leads to its management pages.
	path []string
}

// runOf reads the group buy or event id; nil if there is none.
func (s *MailService) runOf(ctx context.Context, id string) (*run, error) {
	gb, ev, err := s.subjects.RunSubject(ctx, id)
	switch {
	case err != nil:
		return nil, err
	case gb != nil:
		return &run{title: gb.Title, noun: "團購", creatorID: gb.CreatorID, managerIDs: gb.ManagerIDs,
			archived: gb.Status == groupbuy.GroupBuyStatusArchived, path: []string{"manage", "g", gb.ID}}, nil
	case ev != nil:
		return &run{title: ev.Title, noun: "活動", creatorID: ev.CreatorID, managerIDs: ev.ManagerIDs,
			archived: ev.Status == lifecycle.Archived, path: []string{"manage", "e", ev.ID}}, nil
	}
	return nil, nil
}

// managerAdded is told while the recipient still helps run it.
func (s *MailService) managerAdded(ctx context.Context, r notify.Row) (*entry, error) {
	run, err := s.runOf(ctx, r.SubjectID)
	if err != nil || run == nil || run.archived || !user.CheckIsManager(run.creatorID, run.managerIDs, r.UserID) {
		return nil, err
	}
	return &entry{what: "你被加為管理員", lines: []string{"你被加為這個" + run.noun + "的管理員。"},
		title: run.title, link: s.link(run.path...)}, nil
}

// madeCreator is told while the recipient is still the creator.
func (s *MailService) madeCreator(ctx context.Context, r notify.Row) (*entry, error) {
	run, err := s.runOf(ctx, r.SubjectID)
	if err != nil || run == nil || run.archived || run.creatorID != r.UserID {
		return nil, err
	}
	return &entry{what: "你成為創建者", lines: []string{"你成為這個" + run.noun + "的創建者。"},
		title: run.title, link: s.link(run.path...)}, nil
}

// paymentReported is told while the recipient runs it and payments wait,
// archived ones too (PY-14).
func (s *MailService) paymentReported(ctx context.Context, r notify.Row) (*entry, error) {
	run, err := s.runOf(ctx, r.SubjectID)
	if err != nil || run == nil || !user.CheckIsManager(run.creatorID, run.managerIDs, r.UserID) {
		return nil, err
	}
	n, err := s.subjects.PendingPayments(ctx, r.SubjectID)
	if err != nil || n == 0 {
		return nil, err
	}
	return &entry{what: "有付款待確認", lines: []string{fmt.Sprintf("有 %d 筆付款待確認。", n)},
		title: run.title, link: s.link(append(run.path, "payments")...)}, nil
}

// deadlineSoon is told while the group buy or event is about to close and the
// recipient is still one to remind.
func (s *MailService) deadlineSoon(ctx context.Context, r notify.Row) (*entry, error) {
	about, err := s.subjects.Reminder(ctx, r.SubjectID, r.UserID, s.now())
	if err != nil || about == nil {
		return nil, err
	}
	line, page := "這個團購快截止了。", "g"
	if about.IsEvent {
		line, page = "這個活動的報名快截止了。", "e"
	}
	return &entry{what: "快截止了", lines: []string{line}, title: about.Title, link: s.link(page, r.SubjectID)}, nil
}

// proposal reads the row's proposal if it is still the recipient's, in the
// status the letter speaks of and in a group buy that can be spoken of.
func (s *MailService) proposal(ctx context.Context, r notify.Row, status string) (*notify.ProposalFact, error) {
	facts, err := s.outbox.Proposals(ctx, []string{r.SubjectID})
	if err != nil {
		return nil, err
	}
	f, ok := facts[r.SubjectID]
	if !ok || f.OwnerID != r.UserID || f.Status != status || f.Closed {
		return nil, nil
	}
	return &f, nil
}

// proposalAccepted is told while the order still holds the accepted product.
// It names nothing, and says what is owed only while the home page asks for
// it: accepting records no amount_due (NT-17, PX-35).
func (s *MailService) proposalAccepted(ctx context.Context, r notify.Row) (*entry, error) {
	f, err := s.proposal(ctx, r, "accepted")
	if err != nil || f == nil || f.Cancelled {
		return nil, err
	}
	o, err := s.owedBy(ctx, r.ContextID, r.UserID)
	if err != nil || o == nil || o.order == nil {
		return nil, err
	}
	asked, due, err := todos(o)
	if err != nil {
		return nil, err
	}
	lines := []string{"主辦人接受了你提出的商品，已經加進你的訂單。"}
	if slices.Contains(asked, groupbuy.TodoPayDifference) {
		lines = append(lines, amountLine(due))
	}
	return s.orderEntry(o, "提出的商品已接受", lines...), nil
}

// proposalRejected names neither the product nor the reason: the site shows
// both.
func (s *MailService) proposalRejected(ctx context.Context, r notify.Row) (*entry, error) {
	f, err := s.proposal(ctx, r, "rejected")
	if err != nil || f == nil {
		return nil, err
	}
	return &entry{what: "提出的商品沒有被接受", lines: []string{"你提出的商品有沒被接受的，詳情請到網站查看。"},
		title: f.Title, link: s.link("g", f.GroupBuyID, "proposals")}, nil
}
