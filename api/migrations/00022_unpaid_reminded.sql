-- +goose Up
-- When the people running a group buy or event last pressed 通知還沒付清的人:
-- once in 24 hours (A-20).
ALTER TABLE group_buys ADD COLUMN unpaid_reminded_at timestamptz;
ALTER TABLE events ADD COLUMN unpaid_reminded_at timestamptz;

-- +goose Down
-- The button may be pressed again at once.
ALTER TABLE group_buys DROP COLUMN unpaid_reminded_at;
ALTER TABLE events DROP COLUMN unpaid_reminded_at;
