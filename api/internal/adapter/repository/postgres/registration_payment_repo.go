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
		var regs []struct{ EventID, UserID string }
		if err := tx.Raw(`SELECT event_id, user_id FROM registrations WHERE id = ?`, registrationID).Scan(&regs).Error; err != nil {
			return err
		}
		if len(regs) == 0 {
			return domainerr.ErrNotFound
		}
		eventID, userID := regs[0].EventID, regs[0].UserID
		// The lock order of every registration write: the event row shared
		// (its payment methods and managers stay as read), the registration,
		// then the payment record.
		var locked []string
		if err := tx.Raw(`SELECT id FROM events WHERE id = ? FOR SHARE`, eventID).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return domainerr.ErrNotFound
		}
		if err := tx.Raw(`SELECT id FROM registrations WHERE id = ? FOR UPDATE`, registrationID).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return domainerr.ErrNotFound // cancelled while waiting
		}
		if paymentID != "" {
			if err := tx.Raw(`SELECT id FROM payments WHERE id = ? AND registration_id = ? FOR UPDATE`, paymentID, registrationID).Scan(&locked).Error; err != nil {
				return err
			}
			if len(locked) == 0 {
				return domainerr.ErrNotFound // deleted while waiting for the registration lock
			}
		}
		var err error
		if ev, err = getEvent(tx, eventID); err != nil {
			return err
		}
		reg, err := getRegistration(tx, ev, userID)
		if err != nil {
			return err
		}
		if reg == nil || reg.ID != registrationID {
			return domainerr.ErrNotFound
		}
		w, err := change(ev, reg)
		if err != nil {
			return err
		}
		if err := writePayment(tx, w, "registration_id", registrationID); err != nil {
			return err
		}
		stored, err = getRegistration(tx, ev, userID)
		return err
	})
	if err != nil {
		return nil, nil, txError(err)
	}
	return stored, ev, nil
}
