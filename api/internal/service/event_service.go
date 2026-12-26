package service

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/money"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/organizer"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/domain/visibility"
)

// EventService manages events: settings, items, discounts, lifecycle and
// managers. These follow the group buy's rules (EV-01) through the shared
// helpers of lifecycle.go.
type EventService struct {
	repo   event.Repository
	now    func() time.Time
	images image.Store // nil: uploads disabled
	// The zone a new event gets when none is given (EV-06).
	defaultZone string
	mailOn      bool // whether writes record mail notifications
	// discordOn is whether the channel feature is switched on (NT-31).
	discordOn bool
	// tester posts test messages (NT-32).
	tester ChannelTester
}

// WithEventDiscord switches the channel messages on for events (NT-31). tester is what
// a test send goes through (NT-32); without one a test send is refused as with
// channels off.
func WithEventDiscord(tester ...ChannelTester) EventOption {
	return func(s *EventService) {
		s.discordOn = true
		for _, t := range tester {
			s.tester = t
		}
	}
}

// EventOption configures an EventService.
type EventOption func(*EventService)

// WithEventImageStore lets the service check cover image keys (A-16b).
func WithEventImageStore(store image.Store) EventOption {
	return func(s *EventService) { s.images = store }
}

// WithDefaultTimeZone sets the zone a new event gets when none is given
// (EV-06, BUYGO_DEFAULT_TIME_ZONE). Without it, Asia/Taipei.
func WithDefaultTimeZone(name string) EventOption {
	return func(s *EventService) { s.defaultZone = name }
}

// WithEventMail records mail notifications with the event's writes (A-20).
func WithEventMail() EventOption {
	return func(s *EventService) { s.mailOn = true }
}

// NewEventService creates an EventService; now is the clock.
func NewEventService(repo event.Repository, now func() time.Time, opts ...EventOption) *EventService {
	s := &EventService{repo: repo, now: now, defaultZone: event.FallbackTimeZone}
	for _, o := range opts {
		o(s)
	}
	return s
}

// EventSettingsInput is the settings part of CreateEvent and UpdateEvent.
type EventSettingsInput struct {
	Title         string
	Description   string
	CoverImageKey string
	StartTime     time.Time
	EndTime       time.Time
	Location      string
	// IANA name; empty on create means the default zone, on update it is rejected (EV-06).
	TimeZone             string
	RegistrationDeadline *time.Time
	AllowModification    bool
	NoticeText           string
	Payment              *PaymentSettingsInput // nil: not sent
	// Organizer contacts (EV-05); none sent means none.
	OrganizerContacts   []organizer.Contact
	OrganizerVisibility organizer.Visibility
	// Who can see it (EV-07); unspecified means everyone.
	Visibility visibility.Visibility
}

// EventItemInput is one item; an empty ID adds a new one.
type EventItemInput struct {
	ID              string
	Name            string
	Price           int64
	StartTime       *time.Time
	EndTime         *time.Time
	MinParticipants *int
	MaxParticipants *int
	AllowMultiple   bool
}

type EventDiscountInput struct {
	MinDistinctItems int
	DiscountAmount   int64
}

// EventInput is a whole event as CreateEvent and UpdateEvent send it.
type EventInput struct {
	Settings  EventSettingsInput
	Items     []EventItemInput // in display order
	Discounts []EventDiscountInput
}

// EventView is an event as one caller may see it (A-1b).
type EventView struct {
	// MailEnabled, only when CanManage: the site sends mail (NT-19).
	MailEnabled bool
	// DiscordEnabled, only when CanManage and not in a list: the site posts to Discord
	// channels (NT-25).
	DiscordEnabled  bool
	Event           *event.Event
	EffectiveStatus lifecycle.Status
	CanManage       bool
	IsCreator       bool
	// Only when CanManage.
	Invites             []*user.ManagerInvite
	RegistrationCount   int
	PendingPaymentCount int
}

// ManagedEventView is a row of "the events I run".
type ManagedEventView struct {
	EventView
	ItemsBelowMinimum []string
}

const maxLocationRunes = 200

func (s *EventService) view(ev *event.Event, c caller, access event.Access) *EventView {
	v := &EventView{
		EffectiveStatus: ev.EffectiveStatus(s.now()),
		CanManage:       c.canManage(ev),
		IsCreator:       c.isCreator(ev),
	}
	ev.Redact(access)
	v.MailEnabled = s.mailOn && v.CanManage
	v.DiscordEnabled = s.discordOn && v.CanManage && access == event.AccessManage
	if !v.DiscordEnabled {
		ev.DiscordSet, ev.DiscordFailed = false, false
	}
	if !v.CanManage {
		ev.UnpaidRemindedAt = nil
	}
	v.Event = ev
	return v
}

// parseEvent checks the input and builds the event's settings, items (new
// ones without an ID yet) and discounts. On create a missing payment
// section is cash only (the table default); on update it is both off.
func (s *EventService) parseEvent(in EventInput, create bool) (*event.Event, error) {
	st := in.Settings
	if strings.TrimSpace(st.Title) == "" || utf8.RuneCountInString(st.Title) > maxTitleRunes {
		return nil, invalid("title 必填，最多 %d 字", maxTitleRunes)
	}
	for _, f := range []struct {
		name, value string
		max         int
	}{
		{"description", st.Description, maxDescriptionRunes},
		{"location", st.Location, maxLocationRunes},
		{"notice_text", st.NoticeText, maxNoticeRunes},
	} {
		if utf8.RuneCountInString(f.value) > f.max {
			return nil, invalid("%s 最多 %d 字", f.name, f.max)
		}
	}
	if st.StartTime.IsZero() || st.EndTime.IsZero() {
		return nil, invalid("start_time 與 end_time 必填")
	}
	if st.EndTime.Before(st.StartTime) {
		return nil, invalid("end_time 不能早於 start_time")
	}
	zone := st.TimeZone
	if zone == "" && create {
		zone = s.defaultZone
	}
	if err := event.CheckTimeZone(zone); err != nil {
		return nil, invalid("time_zone 必須是 IANA 時區名稱，例如 Asia/Taipei")
	}
	ev := &event.Event{
		TimeZone: zone, Title: st.Title, Description: st.Description, CoverImageKey: st.CoverImageKey,
		StartTime: st.StartTime, EndTime: st.EndTime, Location: st.Location,
		RegistrationDeadline: st.RegistrationDeadline, AllowModification: st.AllowModification,
		NoticeText: st.NoticeText,
	}
	switch {
	case st.Payment != nil:
		ev.CashEnabled, ev.TransferEnabled = st.Payment.CashEnabled, st.Payment.TransferEnabled
		ev.TransferInstructions = st.Payment.TransferInstructions
	case create:
		ev.CashEnabled = true
	}
	if utf8.RuneCountInString(ev.TransferInstructions) > maxTransferRunes {
		return nil, invalid("payment.transfer_instructions 最多 %d 字", maxTransferRunes)
	}

	var err error
	if ev.OrganizerContacts, err = organizer.Parse(st.OrganizerContacts, st.OrganizerVisibility); err != nil {
		return nil, err
	}
	if ev.Visibility, err = visibility.Parse(st.Visibility); err != nil {
		return nil, err
	}

	seen := map[string]bool{}
	for i, it := range in.Items {
		if it.ID != "" {
			if seen[it.ID] {
				return nil, invalid("同一個項目出現了兩次")
			}
			seen[it.ID] = true
		}
		if strings.TrimSpace(it.Name) == "" || utf8.RuneCountInString(it.Name) > maxTitleRunes {
			return nil, invalid("項目名稱必填，最多 %d 字", maxTitleRunes)
		}
		if it.Price < 0 {
			return nil, invalid("項目「%s」的價格不能是負數", it.Name)
		}
		if err := money.CheckAmount(fmt.Sprintf("項目「%s」的價格", it.Name), it.Price); err != nil {
			return nil, err
		}
		if it.MinParticipants != nil && *it.MinParticipants <= 0 {
			return nil, invalid("項目「%s」的最少人數必須大於 0", it.Name)
		}
		if it.MaxParticipants != nil && *it.MaxParticipants < 0 {
			return nil, invalid("項目「%s」的名額不能是負數", it.Name)
		}
		if it.StartTime != nil && it.EndTime != nil && it.EndTime.Before(*it.StartTime) {
			return nil, invalid("項目「%s」的結束時間不能早於開始時間", it.Name)
		}
		ev.Items = append(ev.Items, &event.Item{
			ID: it.ID, Name: it.Name, Price: it.Price, StartTime: it.StartTime, EndTime: it.EndTime,
			MinParticipants: it.MinParticipants, MaxParticipants: it.MaxParticipants,
			AllowMultiple: it.AllowMultiple, SortOrder: i,
		})
	}
	seenMin := make(map[int]bool, len(in.Discounts))
	for _, d := range in.Discounts {
		if seenMin[d.MinDistinctItems] {
			return nil, invalid("同一個項目數只能有一條優惠")
		}
		seenMin[d.MinDistinctItems] = true
		if d.MinDistinctItems < 2 {
			return nil, invalid("優惠至少要報 2 個不同的項目")
		}
		if d.DiscountAmount <= 0 {
			return nil, invalid("優惠金額必須大於 0")
		}
		if err := money.CheckAmount("優惠金額", d.DiscountAmount); err != nil {
			return nil, err
		}
		ev.Discounts = append(ev.Discounts, &event.Discount{MinDistinctItems: d.MinDistinctItems, DiscountAmount: d.DiscountAmount})
	}
	return ev, nil
}

// assignIDs gives new items and every discount an ID.
func assignIDs(ev *event.Event) {
	for _, it := range ev.Items {
		if it.ID == "" {
			it.ID = uuid.New().String()
		}
		it.EventID = ev.ID
	}
	for _, d := range ev.Discounts {
		d.ID = uuid.New().String()
	}
}

func (s *EventService) checkImages(ctx context.Context, userID string, role user.Role, key string) (*imageCheck, error) {
	return checkImageKeys(ctx, s.images, s.repo, userID, role, []imageKeyUse{{key, image.PurposeCover}})
}

// CreateEvent creates a draft event (EV-01: organizers and sysadmins).
func (s *EventService) CreateEvent(ctx context.Context, in EventInput) (*EventView, error) {
	userID, role, err := requireRole(ctx, user.RoleOrganizer)
	if err != nil {
		return nil, err
	}
	ev, err := s.parseEvent(in, true)
	if err != nil {
		return nil, err
	}
	for _, it := range ev.Items {
		if it.ID != "" {
			return nil, ErrNotFound // not an item of this event (AZ-01)
		}
	}
	imgs, err := s.checkImages(ctx, userID, role, ev.CoverImageKey)
	if err != nil {
		return nil, err
	}
	if err := imgs.check("cover_image_key", image.PurposeCover, ev.CoverImageKey, ""); err != nil {
		return nil, err
	}

	now := s.now()
	ev.ID = uuid.New().String()
	ev.CreatorID = userID
	ev.Status = lifecycle.Draft
	ev.CreatedAt, ev.UpdatedAt = now, now
	assignIDs(ev)
	if err := s.repo.Create(ctx, ev); err != nil {
		return nil, err
	}
	created, err := s.repo.GetByID(ctx, ev.ID)
	if err != nil {
		return nil, err
	}
	return s.view(created, caller{id: userID, role: role, ok: true}, event.AccessManage), nil
}

// GetEvent returns an event as the caller may see it: drafts only to those
// who run it, archived ones also to registrants (GB-06; NotFound for
// others), the transfer instructions only to them and to registrants
// (GB-19). One only signed-in people can see (EV-07) answers a guest
// Unauthenticated, after those checks.
func (s *EventService) GetEvent(ctx context.Context, id string) (*EventView, error) {
	ev, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	c := callerOf(ctx)
	access := event.AccessPublic
	switch {
	case c.canManage(ev):
		access = event.AccessManage
	case c.ok:
		registered, err := s.repo.HasRegistration(ctx, ev.ID, c.id)
		if err != nil {
			return nil, err
		}
		if registered {
			access = event.AccessRegistered
		}
	}
	if !c.readable(ev, access == event.AccessRegistered) {
		return nil, ErrNotFound
	}
	// EV-07, after GB-05 and GB-06: see GetGroupBuy.
	if !ev.Visibility.ReadableBy(c.ok) {
		return nil, ErrUnauthorized
	}
	v := s.view(ev, c, access)
	if access == event.AccessManage {
		if v.Invites, err = s.repo.ListInvites(ctx, ev.ID, s.now()); err != nil {
			return nil, err
		}
		if v.RegistrationCount, err = s.repo.CountRegistrations(ctx, ev.ID); err != nil {
			return nil, err
		}
		if v.PendingPaymentCount, err = s.repo.CountPendingPayments(ctx, ev.ID); err != nil {
			return nil, err
		}
	}
	return v, nil
}

// ListEvents lists the effectively open and closed events, without private
// settings.
func (s *EventService) ListEvents(ctx context.Context, limit, offset int) ([]*EventView, int, error) {
	limit, offset = pageBounds(limit, offset)
	evs, total, err := s.repo.ListPublic(ctx, s.now(), limit, offset)
	if err != nil {
		return nil, 0, err
	}
	c := callerOf(ctx)
	views := make([]*EventView, 0, len(evs))
	for _, ev := range evs {
		views = append(views, s.view(ev, c, event.AccessList))
	}
	return views, total, nil
}

// ListManagerEvents lists the events the caller created or manages, newest
// first; archived ones only when asked.
func (s *EventService) ListManagerEvents(ctx context.Context, includeArchived bool, limit, offset int) ([]*ManagedEventView, int, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, 0, err
	}
	limit, offset = pageBounds(limit, offset)
	rows, total, err := s.repo.ListManaged(ctx, userID, includeArchived, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	c := caller{id: userID, role: role, ok: true}
	views := make([]*ManagedEventView, 0, len(rows))
	for _, row := range rows {
		v := s.view(row.Event, c, event.AccessManageList)
		v.RegistrationCount = row.RegistrationCount
		v.PendingPaymentCount = row.PendingPaymentCount
		views = append(views, &ManagedEventView{EventView: *v, ItemsBelowMinimum: row.Event.ItemsBelowMinimum()})
	}
	return views, total, nil
}

// ListAllEvents lists every event for a sysadmin, newest first, filtered by
// title when query is not empty, with their registration counts (SA-02).
func (s *EventService) ListAllEvents(ctx context.Context, query string, limit, offset int) ([]*EventView, int, error) {
	userID, role, err := requireRole(ctx, user.RoleSysAdmin)
	if err != nil {
		return nil, 0, err
	}
	limit, offset = pageBounds(limit, offset)
	evs, total, err := s.repo.ListAll(ctx, strings.TrimSpace(query), limit, offset)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]string, 0, len(evs))
	for _, ev := range evs {
		ids = append(ids, ev.ID)
	}
	registrations, err := s.repo.CountRegistrationsOf(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	c := caller{id: userID, role: role, ok: true}
	views := make([]*EventView, 0, len(evs))
	for _, ev := range evs {
		v := s.view(ev, c, event.AccessManageList)
		v.RegistrationCount = registrations[ev.ID]
		views = append(views, v)
	}
	return views, total, nil
}

// UpdateEvent replaces the settings, items and discounts (EV-02). With the
// event row and its items locked it checks, in order: archived, GB-18,
// the cover image, the item IDs (AZ-01), EV-03, and that an event that
// has been opened keeps a payment method (EV-02, GB-21's payment half).
func (s *EventService) UpdateEvent(ctx context.Context, id string, in EventInput) (*EventView, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	next, err := s.parseEvent(in, false)
	if err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	imgs, err := s.checkImages(ctx, userID, role, next.CoverImageKey)
	if err != nil {
		return nil, err
	}

	updated, err := s.repo.Update(ctx, id, func(ev *event.Event) (*event.Event, error) {
		if err := manageCheck(c, ev); err != nil {
			return nil, err
		}
		now := s.now()
		if ev.Status == lifecycle.Archived {
			return nil, failed("活動已封存，請先還原成已截止")
		}
		// GB-18: a new deadline must not quietly reopen it.
		if ev.Status == lifecycle.Open && ev.EffectiveStatus(now) == lifecycle.Closed &&
			(next.RegistrationDeadline == nil || next.RegistrationDeadline.After(now)) {
			return nil, failed("這個報名截止時間會讓活動重新開放；要重新開放請用改狀態")
		}
		if err := imgs.check("cover_image_key", image.PurposeCover, next.CoverImageKey, ev.CoverImageKey); err != nil {
			return nil, err
		}
		current := make(map[string]*event.Item, len(ev.Items))
		for _, it := range ev.Items {
			current[it.ID] = it
		}
		kept := map[string]bool{}
		for _, it := range next.Items {
			if it.ID == "" {
				continue
			}
			old := current[it.ID]
			if old == nil {
				return nil, ErrNotFound // not an item of this event (AZ-01, EV-03)
			}
			kept[it.ID] = true
			// EV-03: the items are locked, so RegisteredQuantity is current.
			if it.MaxParticipants != nil && *it.MaxParticipants < old.RegisteredQuantity {
				return nil, failed(fmt.Sprintf("「%s」已經有 %d 個名額報名，名額不能少於 %d", old.Name, old.RegisteredQuantity, old.RegisteredQuantity))
			}
		}
		var taken []string
		for _, it := range ev.Items {
			if !kept[it.ID] && it.RegisteredQuantity > 0 {
				taken = append(taken, it.Name)
			}
		}
		if len(taken) > 0 {
			return nil, failed("這些項目已經有人報名，不能刪除：" + listNames(taken, 10))
		}
		// EV-02: once opened, at least one payment method stays.
		if ev.Status != lifecycle.Draft && !next.CashEnabled && !next.TransferEnabled {
			return nil, failed("活動已經開放過，付款方式至少要留一種")
		}

		next.ID, next.CreatorID, next.Status = ev.ID, ev.CreatorID, ev.Status
		next.CreatedAt, next.UpdatedAt = ev.CreatedAt, now
		assignIDs(next)
		return next, nil
	})
	if err != nil {
		return nil, err
	}
	return s.view(updated, c, event.AccessManage), nil
}

// UpdateEventStatus opens, closes, reopens, archives or restores an event
// (EV-01, A-1). Opening a draft needs an item and a payment method; going
// back to draft needs no registration.
func (s *EventService) UpdateEventStatus(ctx context.Context, id string, to lifecycle.Status, newDeadline *time.Time, clearDeadline bool) (*EventView, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if err := checkStatusRequest(to, newDeadline, clearDeadline, now); err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	updated, err := s.repo.UpdateStatus(ctx, id, func(tx event.LifecycleTx, ev *event.Event) (*event.Event, error) {
		if err := manageCheck(c, ev); err != nil {
			return nil, err
		}
		from, deadline, err := statusChange{noun: "活動", c: c, m: ev, deadline: ev.RegistrationDeadline, now: now,
			to: to, newDeadline: newDeadline, clearDeadline: clearDeadline}.plan()
		if err != nil {
			return nil, err
		}
		switch to {
		case lifecycle.Open:
			ev.RegistrationDeadline = deadline
			if from == lifecycle.Draft {
				if !ev.CashEnabled && !ev.TransferEnabled {
					return nil, failed("至少要開一種付款方式（現金或轉帳）才能開放")
				}
				if len(ev.Items) == 0 {
					return nil, failed("至少要有一個項目才能開放")
				}
			}
		case lifecycle.Draft:
			n, err := tx.CountRegistrations()
			if err != nil {
				return nil, err
			}
			if n > 0 {
				return nil, failed("活動已經有人報名，不能改回草稿")
			}
		}
		if s.discordOn {
			announceStatus(tx.Announce, id, from, to, ev.Status == lifecycle.Open, ev.RegistrationDeadline, now)
		}
		ev.Status = to
		ev.ArchivedAt = lifecycle.ArchivedAt(to, now)
		ev.UpdatedAt = now
		return ev, nil
	})
	if err != nil {
		return nil, err
	}
	return s.view(updated, c, event.AccessManage), nil
}

// DeleteEvent deletes an event without registrations (GB-10); creator only.
func (s *EventService) DeleteEvent(ctx context.Context, id string) error {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return err
	}
	c := caller{id: userID, role: role, ok: true}
	return s.repo.Delete(ctx, id, func(tx event.LifecycleTx, ev *event.Event) error {
		if err := creatorOnlyCheck(c, ev); err != nil {
			return err
		}
		n, err := tx.CountRegistrations()
		if err != nil {
			return err
		}
		if n > 0 {
			return failed("活動已經有人報名，不能刪除；請改用封存")
		}
		return nil
	})
}

// TransferEvent makes another user the creator; the old creator becomes a
// manager (GB-11). Creator only; an access token may not (TK-05).
func (s *EventService) TransferEvent(ctx context.Context, id, newCreatorID string) (*EventView, error) {
	userID, role, err := checkSession(ctx)
	if err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	updated, err := s.repo.Transfer(ctx, id, newCreatorID, s.now(), func(ev *event.Event) error {
		if err := creatorOnlyCheck(c, ev); err != nil {
			return err
		}
		if ev.CreatorID == newCreatorID {
			return invalid("對方已經是創建者")
		}
		return nil
	}, runNotices(s.mailOn, notify.KindMadeCreator, userID, id, s.now(), newCreatorID)...)
	if err != nil {
		return nil, err
	}
	return s.view(updated, c, event.AccessManage), nil
}

// CreateEventManagerInvite makes an invite link (GB-07); creator only. The
// secret is returned once; only its hash is stored.
func (s *EventService) CreateEventManagerInvite(ctx context.Context, eventID string, expiresAt *time.Time) (*user.ManagerInvite, string, error) {
	userID, role, err := checkSession(ctx)
	if err != nil {
		return nil, "", err
	}
	now := s.now()
	expires, err := inviteExpiry(now, expiresAt)
	if err != nil {
		return nil, "", err
	}
	token, hash, err := auth.NewSecret()
	if err != nil {
		return nil, "", err
	}
	c := caller{id: userID, role: role, ok: true}
	inv, err := s.repo.CreateInvite(ctx, event.NewManagerInvite{
		ID: uuid.New().String(), EventID: eventID, TokenHash: hash, CreatedBy: userID, ExpiresAt: expires, CreatedAt: now,
	}, func(ev *event.Event) error {
		return creatorOnlyCheck(c, ev)
	})
	if err != nil {
		return nil, "", err
	}
	return inv, token, nil
}

// RevokeEventManagerInvite makes an unused event invite unusable; a group
// buy invite is NotFound (AZ-01).
func (s *EventService) RevokeEventManagerInvite(ctx context.Context, inviteID string) error {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return err
	}
	c := caller{id: userID, role: role, ok: true}
	return s.repo.RevokeInvite(ctx, inviteID, s.now(), func(ev *event.Event) error {
		return revokeInviteCheck(c, ev)
	})
}

// RemoveEventManager removes a manager; a manager may remove themself (FM-04).
func (s *EventService) RemoveEventManager(ctx context.Context, eventID, targetID string) error {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return err
	}
	c := caller{id: userID, role: role, ok: true}
	return s.repo.RemoveManager(ctx, eventID, targetID, s.now(), func(ev *event.Event) error {
		return removeManagerCheck(c, ev, targetID)
	})
}

// AddEventManagersFromFavorites makes people from the caller's own
// favourite list managers right away (FM-02) and returns every manager. An
// access token may not (TK-05).
func (s *EventService) AddEventManagersFromFavorites(ctx context.Context, eventID string, userIDs []string) ([]*user.User, error) {
	userID, role, err := checkSession(ctx)
	if err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	ev, err := s.repo.AddManagersFromFavorites(ctx, eventID, userID, uniqueIDs(userIDs), func(ev *event.Event) error {
		if err := creatorOnlyCheck(c, ev); err != nil {
			return err
		}
		return checkFavoriteBatch(userIDs)
	}, runNotices(s.mailOn, notify.KindManagerAdded, userID, eventID, s.now(), uniqueIDs(userIDs)...)...)
	if err != nil {
		return nil, err
	}
	return ev.Managers, nil
}
