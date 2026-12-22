-- +goose Up
-- Notifications by mail: who confirmed their address and what they want to
-- hear, the address change waiting for its link, the letters counted for the
-- daily limit, and the outbox (A-20).
ALTER TABLE users
    ADD COLUMN email_confirmed_at timestamptz,
    ADD COLUMN notify_activity boolean NOT NULL DEFAULT true,
    ADD COLUMN notify_deadline boolean NOT NULL DEFAULT false,
    ADD COLUMN unsubscribe_token text;

-- An address counts as confirmed only where it came from Discord or Google:
-- the identity the user was created with has the user's own created_at, one
-- linked later does not. Not "the earliest identity": the one the address
-- came from may have been unlinked since.
UPDATE users u SET email_confirmed_at = u.created_at
WHERE u.email IS NOT NULL AND u.deleted_at IS NULL AND EXISTS (
    SELECT 1 FROM user_identities i
    WHERE i.user_id = u.id AND i.provider IN ('discord', 'google') AND i.created_at = u.created_at);

UPDATE users SET notify_activity = false, notify_deadline = false WHERE deleted_at IS NOT NULL;

CREATE UNIQUE INDEX users_unsubscribe_token_idx ON users (unsubscribe_token) WHERE unsubscribe_token IS NOT NULL;

ALTER TABLE users DROP CONSTRAINT users_deleted_check;
ALTER TABLE users ADD CONSTRAINT users_deleted_check CHECK (deleted_at IS NULL OR
    (role = 'user' AND email IS NULL AND avatar_url IS NULL AND suspended_at IS NULL
     AND default_contact_platform IS NULL AND default_contact_handle IS NULL
     AND email_confirmed_at IS NULL AND unsubscribe_token IS NULL AND NOT notify_activity AND NOT notify_deadline));

-- One per user; taken only while the users row is held.
CREATE TABLE email_changes (
    user_id    uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    email      text NOT NULL CHECK (length(email) BETWEEN 3 AND 254),
    token      text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL
);

-- One row per letter handed to the mail server, for the limits. It points at
-- nobody, so deleting oneself does not reset them.
CREATE TABLE mail_sends (
    id           uuid PRIMARY KEY,
    sent_at      timestamptz NOT NULL,
    class        text NOT NULL CHECK (class IN ('confirm', 'activity', 'deadline')),
    address_hash bytea NOT NULL
);
CREATE INDEX mail_sends_sent_at_idx ON mail_sends (sent_at);
CREATE INDEX mail_sends_address_idx ON mail_sends (address_hash, sent_at);

-- The outbox. No foreign key at all: a foreign key is a lock, and the writes
-- that record here hold an order's lock only.
CREATE TABLE notifications (
    id         uuid PRIMARY KEY,
    kind       text NOT NULL CHECK (kind IN ('confirm_email', 'amount_due', 'amount_due_reminder', 'arrived',
                   'store_link', 'payment_confirmed', 'payment_rejected', 'payment_reported', 'manager_added',
                   'made_creator', 'deadline_soon', 'discord_opened', 'discord_deadline_soon', 'discord_closed',
                   'discord_arrived')),
    user_id    uuid,
    context_id uuid NOT NULL,
    subject_id uuid NOT NULL,
    created_at timestamptz NOT NULL,
    not_before timestamptz NOT NULL,
    claimed_at timestamptz,
    done_at    timestamptz,
    outcome    text CHECK (outcome IN ('sent', 'skipped', 'gave_up')),
    attempts   integer NOT NULL DEFAULT 0,
    deferrals  integer NOT NULL DEFAULT 0,
    CHECK ((done_at IS NULL) = (outcome IS NULL))
);
-- One unclaimed row per thing. A claimed row never goes back into it.
CREATE UNIQUE INDEX notifications_pending_idx ON notifications (kind, subject_id, user_id) NULLS NOT DISTINCT
    WHERE claimed_at IS NULL AND done_at IS NULL;
CREATE INDEX notifications_due_idx ON notifications (not_before) WHERE done_at IS NULL;
CREATE INDEX notifications_user_idx ON notifications (user_id);
CREATE INDEX notifications_subject_idx ON notifications (kind, subject_id, created_at);

-- +goose Down
-- What had not been sent is never sent; confirmations and switches are gone.
DROP TABLE notifications;
DROP TABLE mail_sends;
DROP TABLE email_changes;
ALTER TABLE users DROP CONSTRAINT users_deleted_check;
ALTER TABLE users ADD CONSTRAINT users_deleted_check CHECK (deleted_at IS NULL OR
    (role = 'user' AND email IS NULL AND avatar_url IS NULL AND suspended_at IS NULL
     AND default_contact_platform IS NULL AND default_contact_handle IS NULL));
DROP INDEX users_unsubscribe_token_idx;
ALTER TABLE users
    DROP COLUMN email_confirmed_at,
    DROP COLUMN notify_activity,
    DROP COLUMN notify_deadline,
    DROP COLUMN unsubscribe_token;
