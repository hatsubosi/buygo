package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// NotificationRepository reads and writes the outbox, the address changes and
// the record of letters sent (A-20). Writes that record a notification along
// with something else call writeNotifications in their own transaction.
type NotificationRepository struct {
	db *gorm.DB
}

func NewNotificationRepository(db *gorm.DB) *NotificationRepository {
	return &NotificationRepository{db: db}
}

var (
	_ notify.Outbox            = (*NotificationRepository)(nil)
	_ notify.AddressRepository = (*NotificationRepository)(nil)
)

// claimable is an unfinished row nobody is working on: claimed_at is never
// cleared (the row would return to the unique index), so an old claim counts
// as given up.
const claimable = `done_at IS NULL AND (claimed_at IS NULL OR claimed_at < @stale)`

// heldReport is a payment_reported row n that is in no letter now (NT-24): one
// of its kind to the same person about the same group buy or event was marked
// sent less than PaymentReportedEvery ago, or is being sent. Decided when
// claiming, so it counts from a letter the server took: one handed over
// without an answer holds nothing once its lease ends. Two rounds claiming
// at the very same moment can each send one.
const heldReport = `n.kind = @spaced AND EXISTS (SELECT 1 FROM notifications p
		WHERE p.kind = n.kind AND p.subject_id = n.subject_id AND p.user_id = n.user_id
		AND (p.outcome = 'sent' AND p.done_at > @gap OR p.done_at IS NULL AND p.claimed_at >= @stale))`

// newReportWaits is a payment_reported row n never claimed that may not start
// a letter (NT-24): a row of the activity class, of any kind, for the same
// person and group buy or event was claimed and is not finished. n goes along
// when that one is tried again, so no new report makes a retry come sooner.
// It asks only whether a row was ever claimed: claimed_at and not_before do
// not tell why a row waits.
const newReportWaits = `n.kind = @spaced AND n.claimed_at IS NULL AND EXISTS (SELECT 1 FROM notifications p
		WHERE p.user_id = n.user_id AND p.context_id = n.context_id AND p.kind = ANY(@activity)
		AND p.claimed_at IS NOT NULL AND p.done_at IS NULL)`

// claimLetter takes rows of one class only. It is one statement, so it commits
// on its own and holds nothing while the letter is sent.
const claimLetter = `WITH head AS MATERIALIZED (
		SELECT id, user_id, context_id, kind FROM notifications n
		WHERE ` + claimable + ` AND not_before <= @now AND kind = ANY(@kinds)
		AND NOT (` + heldReport + `) AND NOT (` + newReportWaits + `)
		ORDER BY CASE kind WHEN 'confirm_email' THEN 0 WHEN 'deadline_soon' THEN 2 ELSE 1 END, not_before, id
		LIMIT 1 FOR UPDATE SKIP LOCKED),
	letter AS MATERIALIZED (
		SELECT n.id FROM notifications n JOIN head h ON n.context_id = h.context_id AND n.user_id = h.user_id
		WHERE n.done_at IS NULL AND (n.claimed_at IS NULL OR n.claimed_at < @stale)
		AND NOT (` + heldReport + `)
		AND (h.kind = ANY(@confirm) AND n.kind = ANY(@confirm) OR h.kind = ANY(@activity) AND n.kind = ANY(@activity)
			OR h.kind = ANY(@deadline) AND n.kind = ANY(@deadline))
		FOR UPDATE OF n SKIP LOCKED)
	UPDATE notifications SET claimed_at = @now, attempts = attempts + 1
	WHERE id IN (SELECT id FROM letter)
	RETURNING id, kind, user_id, context_id, subject_id, created_at, claimed_at, attempts, deferrals`

func kindArray(kinds []notify.Kind) any {
	out := make([]string, len(kinds))
	for i, k := range kinds {
		out[i] = string(k)
	}
	return pq.Array(out)
}

// Claim takes one letter; see notify.Outbox.
func (r *NotificationRepository) Claim(ctx context.Context, kinds []notify.Kind, now, leaseBefore time.Time) ([]notify.Row, error) {
	var found []struct {
		ID, Kind, ContextID, SubjectID string
		UserID                         string
		CreatedAt, ClaimedAt           time.Time
		Attempts, Deferrals            int
	}
	if err := r.db.WithContext(ctx).Raw(claimLetter,
		map[string]any{"now": now, "stale": leaseBefore, "kinds": kindArray(kinds),
			"spaced":   string(notify.KindPaymentReported),
			"gap":      now.Add(-notify.PaymentReportedEvery),
			"confirm":  kindArray(notify.KindsOf(notify.ClassConfirm)),
			"activity": kindArray(notify.KindsOf(notify.ClassActivity)),
			"deadline": kindArray(notify.KindsOf(notify.ClassDeadline))}).Scan(&found).Error; err != nil {
		return nil, txError(err)
	}
	rows := make([]notify.Row, len(found))
	for i, f := range found {
		rows[i] = notify.Row{ID: f.ID, Kind: notify.Kind(f.Kind), UserID: f.UserID, ContextID: f.ContextID, SubjectID: f.SubjectID,
			CreatedAt: f.CreatedAt, ClaimedAt: f.ClaimedAt, Attempts: f.Attempts, Deferrals: f.Deferrals}
	}
	return rows, nil
}

// Expire gives up on old rows; see notify.Outbox.
func (r *NotificationRepository) Expire(ctx context.Context, createdBefore, leaseBefore, now time.Time) (int64, error) {
	res := r.db.WithContext(ctx).Exec(`UPDATE notifications SET done_at = @now, outcome = 'gave_up' WHERE id IN (
		SELECT id FROM notifications WHERE `+claimable+` AND created_at < @before
		ORDER BY id FOR UPDATE SKIP LOCKED)`,
		map[string]any{"now": now, "stale": leaseBefore, "before": createdBefore})
	return res.RowsAffected, txError(res.Error)
}

// mine updates rows that still carry this claim, locking them by ID.
func (r *NotificationRepository) mine(ctx context.Context, set string, ids []string, claimedAt time.Time, args ...any) error {
	if len(ids) == 0 {
		return nil
	}
	args = append(args, pq.Array(ids), claimedAt)
	return txError(r.db.WithContext(ctx).Exec(`UPDATE notifications SET `+set+` WHERE id IN (
		SELECT id FROM notifications WHERE id = ANY(?::uuid[]) AND claimed_at = ? AND done_at IS NULL
		ORDER BY id FOR UPDATE)`, args...).Error)
}

// Finish ends rows with an outcome.
func (r *NotificationRepository) Finish(ctx context.Context, ids []string, claimedAt time.Time, outcome notify.Outcome, now time.Time) error {
	return r.mine(ctx, `done_at = ?, outcome = ?`, ids, claimedAt, now, string(outcome))
}

// Release takes back the attempt of rows that were not at fault.
func (r *NotificationRepository) Release(ctx context.Context, ids []string, claimedAt time.Time) error {
	return r.mine(ctx, `attempts = attempts - 1`, ids, claimedAt)
}

// Defer is Release plus a later time.
func (r *NotificationRepository) Defer(ctx context.Context, ids []string, claimedAt, notBefore time.Time) error {
	return r.mine(ctx, `attempts = attempts - 1, deferrals = deferrals + 1, not_before = ?`, ids, claimedAt, notBefore)
}

// Postpone is Defer for a try that counts.
func (r *NotificationRepository) Postpone(ctx context.Context, ids []string, claimedAt, notBefore time.Time) error {
	return r.mine(ctx, `deferrals = deferrals + 1, not_before = ?`, ids, claimedAt, notBefore)
}

// Sent counts the letters since a time.
func (r *NotificationRepository) Sent(ctx context.Context, since time.Time) (notify.Sent, error) {
	var s notify.Sent
	err := r.db.WithContext(ctx).Raw(`SELECT count(*) AS total,
		count(*) FILTER (WHERE class = 'confirm') AS confirm,
		count(*) FILTER (WHERE class = 'deadline') AS deadline
		FROM mail_sends WHERE sent_at > ?`, since).Scan(&s).Error
	return s, err
}

func sentTo(db *gorm.DB, hash []byte, since time.Time) (int, error) {
	var n int
	err := db.Raw(`SELECT count(*) FROM mail_sends WHERE class = 'confirm' AND address_hash = ? AND sent_at > ?`, hash, since).Scan(&n).Error
	return n, err
}

// SentTo counts the confirmation letters an address got since a time.
func (r *NotificationRepository) SentTo(ctx context.Context, addressHash []byte, since time.Time) (int, error) {
	return sentTo(r.db.WithContext(ctx), addressHash, since)
}

// requester reads who to count a user's confirmation requests against: every
// login they have, smallest first, and their ID, which stays when the logins
// change.
func requester(db *gorm.DB, userID string) ([][]byte, error) {
	var found []string
	if err := db.Raw(`SELECT provider || ':' || subject FROM user_identities WHERE user_id = ?
		ORDER BY (provider || ':' || subject) COLLATE "C"`, userID).Scan(&found).Error; err != nil {
		return nil, err
	}
	found = append(found, "user:"+userID)
	hashes := make([][]byte, len(found))
	for i, who := range found {
		hashes[i] = notify.RequesterHash(who)
	}
	return hashes, nil
}

// Requester returns the user's requester hashes.
func (r *NotificationRepository) Requester(ctx context.Context, userID string) ([][]byte, error) {
	return requester(r.db.WithContext(ctx), userID)
}

// sentBy counts the letters recorded against any of hashes. No index: the
// table holds two days.
func sentBy(db *gorm.DB, hashes [][]byte, since time.Time) (int, error) {
	var n int
	err := db.Raw(`SELECT count(*) FROM mail_sends WHERE requester_hashes && ?::bytea[] AND sent_at > ?`,
		pq.ByteaArray(hashes), since).Scan(&n).Error
	return n, err
}

// SentBy counts the confirmation letters a requester led to since a time.
func (r *NotificationRepository) SentBy(ctx context.Context, requesterHashes [][]byte, since time.Time) (int, error) {
	return sentBy(r.db.WithContext(ctx), requesterHashes, since)
}

// RecordSend reserves one letter.
func (r *NotificationRepository) RecordSend(ctx context.Context, class notify.Class, addressHash []byte, requesterHashes [][]byte, at time.Time) (string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	return id.String(), r.db.WithContext(ctx).Exec(`INSERT INTO mail_sends (id, sent_at, class, address_hash, requester_hashes)
		VALUES (?, ?, ?, ?, ?)`, id.String(), at, string(class), addressHash, pq.ByteaArray(requesterHashes)).Error
}

// Unsend removes a reservation.
func (r *NotificationRepository) Unsend(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).Exec(`DELETE FROM mail_sends WHERE id = ?`, id).Error
}

// Recipient returns what decides whether the user may be mailed.
func (r *NotificationRepository) Recipient(ctx context.Context, userID string) (*notify.Recipient, error) {
	var found []notify.Recipient
	err := r.db.WithContext(ctx).Raw(`SELECT deleted_at IS NOT NULL AS deleted, suspended_at IS NOT NULL AS suspended,
		coalesce(email, '') AS email, email_confirmed_at IS NOT NULL AS confirmed,
		notify_activity AS activity, notify_deadline AS deadline
		FROM users WHERE id = ?`, userID).Scan(&found).Error
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

// UnsubscribeToken stores fresh unless the user has a token, and returns it.
func (r *NotificationRepository) UnsubscribeToken(ctx context.Context, userID, fresh string) (string, error) {
	var tokens []string
	err := r.db.WithContext(ctx).Raw(`UPDATE users SET unsubscribe_token = coalesce(unsubscribe_token, ?)
		WHERE id = ? AND deleted_at IS NULL RETURNING unsubscribe_token`, fresh, userID).Scan(&tokens).Error
	if err != nil {
		return "", txError(err)
	}
	if len(tokens) == 0 {
		return "", domainerr.ErrNotFound
	}
	return tokens[0], nil
}

// Payments returns the payment records that exist, with what a letter says.
func (r *NotificationRepository) Payments(ctx context.Context, ids []string) (map[string]notify.PaymentFact, error) {
	var found []struct {
		ID, Status, Title            string
		Amount                       int64
		OwnerID, GroupBuyID, EventID *string
	}
	err := r.reader(ctx).Raw(`SELECT p.id, p.status, p.amount, coalesce(o.user_id, r.user_id) AS owner_id,
		o.group_buy_id, r.event_id, coalesce(g.title, e.title, '') AS title
		FROM payments p
		LEFT JOIN orders o ON o.id = p.order_id
		LEFT JOIN registrations r ON r.id = p.registration_id
		LEFT JOIN group_buys g ON g.id = o.group_buy_id
		LEFT JOIN events e ON e.id = r.event_id
		WHERE p.id = ANY(?::uuid[])`, pq.Array(ids)).Scan(&found).Error
	if err != nil {
		return nil, err
	}
	out := make(map[string]notify.PaymentFact, len(found))
	for _, f := range found {
		out[f.ID] = notify.PaymentFact{ID: f.ID, Status: f.Status, Amount: f.Amount, OwnerID: deref(f.OwnerID),
			GroupBuyID: deref(f.GroupBuyID), EventID: deref(f.EventID), Title: f.Title}
	}
	return out, nil
}

// Proposals returns the proposals that exist, with what a letter asks of
// them.
func (r *NotificationRepository) Proposals(ctx context.Context, ids []string) (map[string]notify.ProposalFact, error) {
	var found []struct {
		ID, Status, UserID, GroupBuyID, Title string
		Cancelled, Closed                     bool
	}
	err := r.reader(ctx).Raw(`SELECT `+proposalColumns+`, g.title, g.status IN ('draft', 'archived') AS closed
		FROM proposals JOIN group_buys g ON g.id = proposals.group_buy_id
		WHERE proposals.id = ANY(?::uuid[])`, pq.Array(ids)).Scan(&found).Error
	if err != nil {
		return nil, err
	}
	out := make(map[string]notify.ProposalFact, len(found))
	for _, f := range found {
		out[f.ID] = notify.ProposalFact{ID: f.ID, Status: f.Status, OwnerID: f.UserID, GroupBuyID: f.GroupBuyID,
			Title: f.Title, Cancelled: f.Cancelled, Closed: f.Closed}
	}
	return out, nil
}

// Bundles reads the facts of the bundles that exist.
func (r *NotificationRepository) Bundles(ctx context.Context, ids []string) (map[string]notify.BundleFact, error) {
	var found []notify.BundleFact
	err := r.reader(ctx).Raw(`SELECT b.id, b.owner_id, b.number, b.settled_at IS NOT NULL AS settled,
			b.failed_at IS NOT NULL AS failed, g.status IN ('draft', 'archived') AS closed
		FROM bundles b JOIN products p ON p.id = b.product_id JOIN group_buys g ON g.id = p.group_buy_id
		WHERE b.id = ANY(?::uuid[])`, pq.Array(ids)).Scan(&found).Error
	if err != nil {
		return nil, err
	}
	out := make(map[string]notify.BundleFact, len(found))
	for _, f := range found {
		out[f.ID] = f
	}
	return out, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// lockRecipient takes the user's row before anything of email_changes: the
// order every writer of it follows.
func lockRecipient(tx *gorm.DB, userID string) (email string, confirmed bool, err error) {
	var found []struct {
		Email     string
		Confirmed bool
	}
	if err := tx.Raw(`SELECT coalesce(email, '') AS email, email_confirmed_at IS NOT NULL AS confirmed
		FROM users WHERE id = ? AND deleted_at IS NULL FOR NO KEY UPDATE`, userID).Scan(&found).Error; err != nil {
		return "", false, err
	}
	if len(found) == 0 {
		return "", false, domainerr.ErrNotFound
	}
	return found[0].Email, found[0].Confirmed, nil
}

func pendingChange(db *gorm.DB, userID string) (*notify.EmailChange, error) {
	var found []notify.EmailChange
	if err := db.Raw(`SELECT user_id, email, token, created_at, expires_at FROM email_changes WHERE user_id = ?`, userID).
		Scan(&found).Error; err != nil || len(found) == 0 {
		return nil, err
	}
	return &found[0], nil
}

// PendingChange returns the change that has not expired, or nil.
func (r *NotificationRepository) PendingChange(ctx context.Context, userID string, now time.Time) (*notify.EmailChange, error) {
	c, err := pendingChange(r.db.WithContext(ctx), userID)
	if err != nil || c == nil || !c.ExpiresAt.After(now) {
		return nil, err
	}
	return c, nil
}

// RequestChange runs a request for a confirmation letter; see
// notify.AddressRepository.
func (r *NotificationRepository) RequestChange(ctx context.Context, userID string,
	decide func(cur notify.AddressState, sentTo func(address string, since time.Time) (int, error),
		sentBy func(since time.Time) (int, error)) (*notify.EmailChange, []notify.Pending, error),
) error {
	return txError(r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var cur notify.AddressState
		var err error
		if cur.Email, cur.Confirmed, err = lockRecipient(tx, userID); err != nil {
			return err
		}
		if cur.Change, err = pendingChange(tx, userID); err != nil {
			return err
		}
		who, err := requester(tx, userID)
		if err != nil {
			return err
		}
		next, rows, err := decide(cur, func(address string, since time.Time) (int, error) {
			return sentTo(tx, notify.AddressHash(address), since)
		}, func(since time.Time) (int, error) {
			return sentBy(tx, who, since)
		})
		if err != nil || next == nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO email_changes (user_id, email, token, created_at, expires_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (user_id) DO UPDATE SET email = excluded.email, token = excluded.token,
			created_at = excluded.created_at, expires_at = excluded.expires_at`,
			userID, next.Email, next.Token, next.CreatedAt, next.ExpiresAt).Error; err != nil {
			return err
		}
		return writeNotifications(tx, rows) // last: the outbox is the last layer
	}))
}

// Confirm runs a confirmation link; see notify.AddressRepository.
func (r *NotificationRepository) Confirm(ctx context.Context, userID, token string, now time.Time) error {
	return txError(r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, _, err := lockRecipient(tx, userID); err != nil {
			return err
		}
		var found []notify.EmailChange
		// Only the caller's own row: the link is no use to anyone else.
		if err := tx.Raw(`SELECT email, expires_at FROM email_changes WHERE token = ? AND user_id = ? FOR UPDATE`,
			token, userID).Scan(&found).Error; err != nil {
			return err
		}
		if len(found) == 0 || !found[0].ExpiresAt.After(now) {
			return domainerr.ErrNotFound
		}
		if err := oneRow(tx.Exec(`UPDATE users SET email = ?, email_confirmed_at = ? WHERE id = ? AND deleted_at IS NULL`,
			found[0].Email, now, userID)); err != nil {
			return err
		}
		return tx.Exec(`DELETE FROM email_changes WHERE user_id = ?`, userID).Error
	}))
}

// SetSwitches writes the switches given.
func (r *NotificationRepository) SetSwitches(ctx context.Context, userID string, activity, deadline *bool) error {
	res := r.db.WithContext(ctx).Exec(`UPDATE users SET notify_activity = coalesce(?, notify_activity),
		notify_deadline = coalesce(?, notify_deadline)
		WHERE id = ? AND deleted_at IS NULL`, activity, deadline, userID)
	if res.Error == nil && res.RowsAffected == 0 {
		return domainerr.ErrNotFound
	}
	return res.Error
}

// TurnOff switches one class off for the holder of the token.
func (r *NotificationRepository) TurnOff(ctx context.Context, token string, class notify.Class) error {
	column := "notify_activity"
	if class == notify.ClassDeadline {
		column = "notify_deadline"
	}
	res := r.db.WithContext(ctx).Exec(`UPDATE users SET `+column+` = false WHERE unsubscribe_token = ? AND deleted_at IS NULL`, token)
	if res.Error == nil && res.RowsAffected == 0 {
		return domainerr.ErrNotFound
	}
	return res.Error
}

// Purge deletes what the daily clearing no longer keeps. One kind that fails
// does not keep the others.
func (r *NotificationRepository) Purge(ctx context.Context, now time.Time) (int64, error) {
	db := r.db.WithContext(ctx)
	var total int64
	var failed []error
	for _, q := range []struct {
		sql    string
		before time.Time
	}{
		{`DELETE FROM notifications WHERE id IN (SELECT id FROM notifications WHERE done_at <= ? ORDER BY id FOR UPDATE SKIP LOCKED)`,
			now.Add(-30 * 24 * time.Hour)},
		{`DELETE FROM email_changes WHERE user_id IN (SELECT user_id FROM email_changes WHERE expires_at <= ? FOR UPDATE SKIP LOCKED)`, now},
		{`DELETE FROM mail_sends WHERE sent_at <= ?`, now.Add(-48 * time.Hour)},
	} {
		res := db.Exec(q.sql, q.before)
		if res.Error != nil {
			failed = append(failed, txError(res.Error))
			continue
		}
		total += res.RowsAffected
	}
	return total, errors.Join(failed...)
}

type snapshotKey struct{}

// Snapshot runs read with the reads of a letter (Payments and the subjects)
// in one read-only REPEATABLE READ transaction, carried by ctx.
func (r *NotificationRepository) Snapshot(ctx context.Context, read func(ctx context.Context) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return read(context.WithValue(ctx, snapshotKey{}, tx))
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
}

func (r *NotificationRepository) reader(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(snapshotKey{}).(*gorm.DB); ok {
		return tx.WithContext(ctx)
	}
	return r.db.WithContext(ctx)
}

// OrderSubject returns an order and its group buy as they are now; nil when
// there is none.
func (r *NotificationRepository) OrderSubject(ctx context.Context, orderID string) (*groupbuy.GroupBuy, *groupbuy.Order, error) {
	db := r.reader(ctx)
	o, err := getOrder(db, orderID)
	if errors.Is(err, domainerr.ErrNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	gb, err := getGroupBuy(db, o.GroupBuyID)
	if errors.Is(err, domainerr.ErrNotFound) {
		return nil, nil, nil
	}
	return gb, o, err
}

// RegistrationSubject is OrderSubject for a registration.
func (r *NotificationRepository) RegistrationSubject(ctx context.Context, registrationID string) (*event.Event, *event.Registration, error) {
	db := r.reader(ctx)
	var ids []string
	if err := db.Raw(`SELECT event_id FROM registrations WHERE id = ?`, registrationID).Scan(&ids).Error; err != nil || len(ids) == 0 {
		return nil, nil, err
	}
	ev, err := getEvent(db, ids[0])
	if err != nil {
		return nil, nil, err
	}
	reg, err := getRegistrationByID(db, ev, registrationID)
	if errors.Is(err, domainerr.ErrNotFound) {
		return nil, nil, nil
	}
	return ev, reg, err
}

// RunSubject is OrderSubject for a group buy or an event.
func (r *NotificationRepository) RunSubject(ctx context.Context, id string) (*groupbuy.GroupBuy, *event.Event, error) {
	db := r.reader(ctx)
	gb, err := getGroupBuy(db, id)
	if !errors.Is(err, domainerr.ErrNotFound) {
		return gb, nil, err
	}
	ev, err := getEvent(db, id)
	if errors.Is(err, domainerr.ErrNotFound) {
		return nil, nil, nil
	}
	return nil, ev, err
}

// PendingPayments counts the pending payments of the group buy or event id.
func (r *NotificationRepository) PendingPayments(ctx context.Context, id string) (int, error) {
	var n int
	err := r.reader(ctx).Raw(`SELECT count(*) FROM payments p WHERE p.status = 'pending' AND
		(p.order_id IN (SELECT id FROM orders WHERE group_buy_id = @id)
		OR p.registration_id IN (SELECT id FROM registrations WHERE event_id = @id))`, map[string]any{"id": id}).Scan(&n).Error
	return n, err
}
