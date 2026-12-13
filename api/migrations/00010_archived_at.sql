-- Work item 7-2a: when a group buy or event was archived. Recipient data and
-- account digits are cleared 90 days after it (GB-22, EV-04; algorithms.md
-- A-13b). The CHECK keeps the time and the status together, so nothing can be
-- archived without starting the count. What is archived already starts
-- counting when this runs: nobody recorded when it happened.

-- +goose Up
ALTER TABLE group_buys ADD COLUMN archived_at timestamptz;
UPDATE group_buys SET archived_at = now() WHERE status = 'archived';
ALTER TABLE group_buys ADD CONSTRAINT group_buys_archived_at_check
    CHECK ((status = 'archived') = (archived_at IS NOT NULL));

ALTER TABLE events ADD COLUMN archived_at timestamptz;
UPDATE events SET archived_at = now() WHERE status = 'archived';
ALTER TABLE events ADD CONSTRAINT events_archived_at_check
    CHECK ((status = 'archived') = (archived_at IS NOT NULL));

-- +goose Down
ALTER TABLE events DROP COLUMN archived_at;
ALTER TABLE group_buys DROP COLUMN archived_at;
