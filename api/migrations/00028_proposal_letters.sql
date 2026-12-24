-- +goose Up
-- The two letters about a proposed product (PX-35): accepted and rejected.
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check CHECK (kind IN (
    'confirm_email', 'amount_due', 'amount_due_reminder', 'arrived', 'store_link', 'payment_confirmed',
    'payment_rejected', 'payment_reported', 'manager_added', 'made_creator', 'deadline_soon',
    'discord_opened', 'discord_deadline_soon', 'discord_closed', 'discord_arrived',
    'proposal_accepted', 'proposal_rejected'));

-- +goose Down
-- The older CHECK does not know the two kinds: their rows, sent or not, are
-- deleted. Nothing else refers to them.
DELETE FROM notifications WHERE kind IN ('proposal_accepted', 'proposal_rejected');
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check CHECK (kind IN (
    'confirm_email', 'amount_due', 'amount_due_reminder', 'arrived', 'store_link', 'payment_confirmed',
    'payment_rejected', 'payment_reported', 'manager_added', 'made_creator', 'deadline_soon',
    'discord_opened', 'discord_deadline_soon', 'discord_closed', 'discord_arrived'));
