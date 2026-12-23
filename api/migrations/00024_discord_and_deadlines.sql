-- +goose Up
-- A group buy or event may name a Discord channel (NT-25), and the deadline
-- scan records for which deadline it has already said each thing (NT-28).
ALTER TABLE group_buys
    ADD COLUMN discord_webhook_url text,
    ADD COLUMN discord_webhook_failed_at timestamptz,
    ADD COLUMN deadline_reminded_for timestamptz,
    ADD COLUMN deadline_closed_posted_for timestamptz;
ALTER TABLE events
    ADD COLUMN discord_webhook_url text,
    ADD COLUMN discord_webhook_failed_at timestamptz,
    ADD COLUMN deadline_reminded_for timestamptz,
    ADD COLUMN deadline_closed_posted_for timestamptz;

-- +goose Down
ALTER TABLE group_buys
    DROP COLUMN discord_webhook_url,
    DROP COLUMN discord_webhook_failed_at,
    DROP COLUMN deadline_reminded_for,
    DROP COLUMN deadline_closed_posted_for;
ALTER TABLE events
    DROP COLUMN discord_webhook_url,
    DROP COLUMN discord_webhook_failed_at,
    DROP COLUMN deadline_reminded_for,
    DROP COLUMN deadline_closed_posted_for;
