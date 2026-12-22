package postgres

import (
	"context"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
)

// WriteRegistrationPayment runs a payment change; see event.Repository.
func (r *EventRepository) WriteRegistrationPayment(ctx context.Context, registrationID, paymentID string,
	change func(ev *event.Event, reg *event.Registration) (*payment.Write, error),
) (*event.Registration, *event.Event, error) {
	var stored *event.Registration
	var ev *event.Event
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if paymentID != "" {
			var owners []struct{ RegistrationID *string }
			if err := tx.Raw(`SELECT registration_id FROM payments WHERE id = ?`, paymentID).Scan(&owners).Error; err != nil {
				return err
			}
			if len(owners) == 0 || owners[0].RegistrationID == nil {
				return domainerr.ErrNotFound // none, or an order's (AZ-01)
			}
			registrationID = *owners[0].RegistrationID
		}
		var err error
		var reg *event.Registration
		if ev, reg, err = lockRegistration(tx, registrationID); err != nil {
			return err
		}
		if paymentID != "" {
			var locked []string
			if err := tx.Raw(`SELECT id FROM payments WHERE id = ? AND registration_id = ? FOR UPDATE`, paymentID, registrationID).Scan(&locked).Error; err != nil {
				return err
			}
			if len(locked) == 0 {
				return domainerr.ErrNotFound // deleted while waiting for the registration lock
			}
		}
		w, err := change(ev, reg)
		if err != nil {
			return err
		}
		if err := writePayment(tx, w, "registration_id", registrationID); err != nil {
			return err
		}
		if w != nil {
			if err := writeNotifications(tx, w.Notify); err != nil { // the last write: the outbox is the last layer
				return err
			}
		}
		stored, err = getRegistrationByID(tx, ev, reg.ID)
		return err
	})
	if err != nil {
		return nil, nil, txError(err)
	}
	return stored, ev, nil
}

// lockRegistration takes the locks of every write to one registration's
// payments or attendance, in the order of A-14: the event row FOR SHARE
// (its settings, status and managers stay as read), then the registration
// FOR UPDATE. It returns both as they are under the locks; a missing or
// just-removed registration is ErrNotFound.
func lockRegistration(tx *gorm.DB, registrationID string) (*event.Event, *event.Registration, error) {
	var regs []struct{ EventID string }
	if err := tx.Raw(`SELECT event_id FROM registrations WHERE id = ?`, registrationID).Scan(&regs).Error; err != nil {
		return nil, nil, err
	}
	if len(regs) == 0 {
		return nil, nil, domainerr.ErrNotFound
	}
	eventID := regs[0].EventID
	var locked []string
	if err := tx.Raw(`SELECT id FROM events WHERE id = ? FOR SHARE`, eventID).Scan(&locked).Error; err != nil {
		return nil, nil, err
	}
	if len(locked) == 0 {
		return nil, nil, domainerr.ErrNotFound
	}
	if err := tx.Raw(`SELECT id FROM registrations WHERE id = ? FOR UPDATE`, registrationID).Scan(&locked).Error; err != nil {
		return nil, nil, err
	}
	if len(locked) == 0 {
		return nil, nil, domainerr.ErrNotFound // removed while waiting
	}
	ev, err := getEvent(tx, eventID)
	if err != nil {
		return nil, nil, err
	}
	reg, err := getRegistrationByID(tx, ev, registrationID)
	if err != nil {
		return nil, nil, err
	}
	if reg == nil {
		return nil, nil, domainerr.ErrNotFound
	}
	return ev, reg, nil
}

// SetAttendance runs an attendance change; see event.Repository.
func (r *EventRepository) SetAttendance(ctx context.Context, registrationID string,
	change func(ev *event.Event, reg *event.Registration) ([]event.AttendanceChange, error),
) (*event.Registration, *event.Event, error) {
	var stored *event.Registration
	var ev *event.Event
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var reg *event.Registration
		var err error
		if ev, reg, err = lockRegistration(tx, registrationID); err != nil {
			return err
		}
		changes, err := change(ev, reg)
		if err != nil {
			return err
		}
		for _, c := range changes {
			res := tx.Exec(`UPDATE registration_items SET attended_quantity = ?, attended_at = ?, attended_by = ?
				WHERE registration_id = ? AND event_item_id = ? AND attended_quantity = ? AND ? BETWEEN 0 AND quantity`,
				c.To, c.At, c.By, registrationID, c.EventItemID, c.From, c.To)
			if err := oneRow(res); err != nil {
				return err
			}
		}
		stored, err = getRegistrationByID(tx, ev, reg.ID)
		return err
	})
	if err != nil {
		return nil, nil, txError(err)
	}
	return stored, ev, nil
}
