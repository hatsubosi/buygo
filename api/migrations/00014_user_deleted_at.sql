-- +goose Up
-- A user who deleted themselves keeps the row their orders, registrations,
-- group buys and events point at, without any personal data (AU-15).
ALTER TABLE users ADD COLUMN deleted_at timestamptz;
ALTER TABLE users ADD CONSTRAINT users_deleted_check CHECK (deleted_at IS NULL OR
    (role = 'user' AND email IS NULL AND avatar_url IS NULL AND suspended_at IS NULL
     AND default_contact_platform IS NULL AND default_contact_handle IS NULL));

-- +goose Down
ALTER TABLE users DROP COLUMN deleted_at;
