-- Work item 7-2b: how to reach the organizer (GB-23, EV-05). A JSON array of
-- at most 5 {label, platform, handle}, and who sees it: the people with an
-- order or registration (the default) or everyone. The service checks what is
-- inside each one; the table keeps the count and the visibility honest.

-- +goose Up
ALTER TABLE group_buys
    ADD COLUMN organizer_contacts jsonb NOT NULL DEFAULT '[]'
        CHECK (jsonb_typeof(organizer_contacts) = 'array' AND jsonb_array_length(organizer_contacts) <= 5),
    ADD COLUMN organizer_contact_visibility text NOT NULL DEFAULT 'participants'
        CHECK (organizer_contact_visibility IN ('participants', 'everyone'));

ALTER TABLE events
    ADD COLUMN organizer_contacts jsonb NOT NULL DEFAULT '[]'
        CHECK (jsonb_typeof(organizer_contacts) = 'array' AND jsonb_array_length(organizer_contacts) <= 5),
    ADD COLUMN organizer_contact_visibility text NOT NULL DEFAULT 'participants'
        CHECK (organizer_contact_visibility IN ('participants', 'everyone'));

-- +goose Down
ALTER TABLE events
    DROP COLUMN organizer_contact_visibility,
    DROP COLUMN organizer_contacts;
ALTER TABLE group_buys
    DROP COLUMN organizer_contact_visibility,
    DROP COLUMN organizer_contacts;
