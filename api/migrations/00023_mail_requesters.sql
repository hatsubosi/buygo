-- +goose Up
-- A confirmation letter is counted against every login of the person who
-- asked, and their ID: with one hash, linking or unlinking a login or
-- signing in again with another one started the count over (A-20).
ALTER TABLE mail_sends ADD COLUMN requester_hashes bytea[];
UPDATE mail_sends SET requester_hashes = ARRAY[requester_hash] WHERE requester_hash IS NOT NULL;
DROP INDEX mail_sends_requester_idx;
ALTER TABLE mail_sends
    DROP CONSTRAINT mail_sends_requester_check,
    DROP COLUMN requester_hash,
    ADD CONSTRAINT mail_sends_requester_check CHECK (requester_hashes IS NULL OR class = 'confirm');

-- +goose Down
-- Each letter keeps the first of its hashes, the smallest login identity.
ALTER TABLE mail_sends ADD COLUMN requester_hash bytea;
UPDATE mail_sends SET requester_hash = requester_hashes[1] WHERE requester_hashes IS NOT NULL;
ALTER TABLE mail_sends
    DROP CONSTRAINT mail_sends_requester_check,
    DROP COLUMN requester_hashes,
    ADD CONSTRAINT mail_sends_requester_check CHECK (requester_hash IS NULL OR class = 'confirm');
CREATE INDEX mail_sends_requester_idx ON mail_sends (requester_hash, sent_at) WHERE requester_hash IS NOT NULL;
