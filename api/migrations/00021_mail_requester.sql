-- +goose Up
-- Who asked for a confirmation letter, as a hash of their smallest login
-- identity: the limit per person holds after they delete themselves and sign
-- in again (A-20).
ALTER TABLE mail_sends
    ADD COLUMN requester_hash bytea,
    ADD CONSTRAINT mail_sends_requester_check CHECK (requester_hash IS NULL OR class = 'confirm');
CREATE INDEX mail_sends_requester_idx ON mail_sends (requester_hash, sent_at) WHERE requester_hash IS NOT NULL;

-- +goose Down
-- The letters stay counted; the limit per person starts again.
DROP INDEX mail_sends_requester_idx;
ALTER TABLE mail_sends
    DROP CONSTRAINT mail_sends_requester_check,
    DROP COLUMN requester_hash;
