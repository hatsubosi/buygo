-- Work item 6-1: site-wide announcements, in the shape of
-- docs/wayfinder/impl/schema.sql. The window the rows are read through
-- ("now" comes from the application's clock) is indexed on
-- (starts_at, ends_at).

-- +goose Up
CREATE TABLE announcements (
    id          uuid PRIMARY KEY,
    title       text NOT NULL CHECK (length(title) BETWEEN 1 AND 100),
    body        text NOT NULL DEFAULT '' CHECK (length(body) <= 5000),
    pinned      boolean NOT NULL DEFAULT false,
    starts_at   timestamptz NOT NULL,
    ends_at     timestamptz CHECK (ends_at IS NULL OR ends_at > starts_at),
    created_by  uuid NOT NULL REFERENCES users (id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX announcements_window_idx ON announcements (starts_at, ends_at);

-- +goose Down
DROP TABLE announcements;
