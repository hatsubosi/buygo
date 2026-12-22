-- +goose Up
-- Walk-in registrations (RG-21): a person at the venue who has no account.
-- The row has a typed name and no user or contact; '' is a name that was
-- cleared (A-13b). Every row that exists has a user and keeps everything.
ALTER TABLE registrations
    ALTER COLUMN user_id DROP NOT NULL,
    ALTER COLUMN contact_platform DROP NOT NULL,
    ALTER COLUMN contact_handle DROP NOT NULL,
    ADD COLUMN walk_in_name text,
    ADD CONSTRAINT registrations_walk_in_name_check CHECK (length(walk_in_name) <= 50),
    ADD CONSTRAINT registrations_walk_in_check CHECK ((user_id IS NULL) = (walk_in_name IS NOT NULL)),
    ADD CONSTRAINT registrations_walk_in_platform_check CHECK ((user_id IS NULL) = (contact_platform IS NULL)),
    ADD CONSTRAINT registrations_walk_in_handle_check CHECK ((user_id IS NULL) = (contact_handle IS NULL));

-- +goose Down
-- A walk-in row cannot exist without these columns, so it is refused while there is one.
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM registrations WHERE user_id IS NULL) THEN
        RAISE EXCEPTION 'walk-in registrations exist: rolling this back would mean deleting them';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE registrations
    DROP CONSTRAINT registrations_walk_in_handle_check,
    DROP CONSTRAINT registrations_walk_in_platform_check,
    DROP CONSTRAINT registrations_walk_in_check,
    DROP COLUMN walk_in_name,
    ALTER COLUMN contact_handle SET NOT NULL,
    ALTER COLUMN contact_platform SET NOT NULL,
    ALTER COLUMN user_id SET NOT NULL;
