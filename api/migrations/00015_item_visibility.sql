-- +goose Up
-- Who can see a group buy or an event (GB-25, EV-07): everyone (listed on the
-- home page, readable without signing in) or signed-in people only (never
-- listed, readable by anyone signed in who has the link). Every row that
-- exists keeps today's behaviour, everyone.
ALTER TABLE group_buys ADD COLUMN visibility text NOT NULL DEFAULT 'everyone'
    CHECK (visibility IN ('everyone', 'signed_in'));
ALTER TABLE events ADD COLUMN visibility text NOT NULL DEFAULT 'everyone'
    CHECK (visibility IN ('everyone', 'signed_in'));

-- +goose Down
ALTER TABLE events DROP COLUMN visibility;
ALTER TABLE group_buys DROP COLUMN visibility;
