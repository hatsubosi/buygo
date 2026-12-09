-- Work item 5-1: the event tables take their final shape from
-- docs/wayfinder/impl/schema.sql. The system is not launched, so the six old
-- tables are dropped (their rows are discarded) and created again instead of
-- altered one column at a time:
--   events              status text, created_at/updated_at, allow_modification
--                       (new meaning: registrants may edit while open), payment
--                       settings as three columns instead of payment_methods[]
--   event_discounts     replaces discount_rules; no min_quantity condition
--   registrations       no status or total; discount_amount is fixed at save
--                       time (RG-06); checkin_code; one per (event, user)
--   registration_items  composite key, unit_price, attendance columns
-- payments.registration_id and manager_invites.event_id already exist; only
-- their foreign keys have to be put back after the drop.

-- +goose Up
ALTER TABLE payments DROP CONSTRAINT payments_registration_id_fkey;
ALTER TABLE manager_invites DROP CONSTRAINT manager_invites_event_id_fkey;
DROP TABLE registration_items;
DROP TABLE registrations;
DROP TABLE discount_rules;
DROP TABLE event_items;
DROP TABLE event_managers;
DROP TABLE events;

CREATE TABLE events (
    id                        uuid PRIMARY KEY,
    creator_id                uuid NOT NULL REFERENCES users (id),
    title                     text NOT NULL CHECK (length(title) BETWEEN 1 AND 100),
    description               text CHECK (description IS NULL OR length(description) <= 5000),
    cover_image_key           text,
    status                    text NOT NULL DEFAULT 'draft'
                              CHECK (status IN ('draft', 'open', 'closed', 'archived')),
    start_time                timestamptz NOT NULL,
    end_time                  timestamptz NOT NULL,
    location                  text NOT NULL DEFAULT '' CHECK (length(location) <= 200),
    registration_deadline     timestamptz,
    allow_modification        boolean NOT NULL DEFAULT true,
    notice_text               text CHECK (notice_text IS NULL OR length(notice_text) <= 5000),
    payment_cash_enabled      boolean NOT NULL DEFAULT true,
    payment_transfer_enabled  boolean NOT NULL DEFAULT false,
    transfer_instructions     text CHECK (transfer_instructions IS NULL OR length(transfer_instructions) <= 1000),
    created_at                timestamptz NOT NULL DEFAULT now(),
    updated_at                timestamptz NOT NULL DEFAULT now(),
    CHECK (end_time >= start_time)
);
CREATE INDEX events_status_deadline_idx ON events (status, registration_deadline);
CREATE INDEX events_creator_idx ON events (creator_id);

CREATE TABLE event_managers (
    event_id    uuid NOT NULL REFERENCES events (id) ON DELETE CASCADE,
    user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (event_id, user_id)
);
CREATE INDEX event_managers_user_idx ON event_managers (user_id);

CREATE TABLE event_items (
    id                uuid PRIMARY KEY,
    event_id          uuid NOT NULL REFERENCES events (id) ON DELETE CASCADE,
    name              text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    price             bigint NOT NULL CHECK (price >= 0),
    start_time        timestamptz,
    end_time          timestamptz,
    min_participants  int CHECK (min_participants IS NULL OR min_participants > 0),
    max_participants  int CHECK (max_participants IS NULL OR max_participants >= 0),
    allow_multiple    boolean NOT NULL DEFAULT false,
    sort_order        int NOT NULL DEFAULT 0
);
CREATE INDEX event_items_event_idx ON event_items (event_id, sort_order);

CREATE TABLE event_discounts (
    id                  uuid PRIMARY KEY,
    event_id            uuid NOT NULL REFERENCES events (id) ON DELETE CASCADE,
    min_distinct_items  int NOT NULL CHECK (min_distinct_items >= 2),
    discount_amount     bigint NOT NULL CHECK (discount_amount > 0),
    UNIQUE (event_id, min_distinct_items)
);

CREATE TABLE registrations (
    id                uuid PRIMARY KEY,
    event_id          uuid NOT NULL REFERENCES events (id),
    user_id           uuid NOT NULL REFERENCES users (id),
    contact_platform  text NOT NULL CHECK (contact_platform IN ('line', 'discord', 'plurk', 'other')),
    contact_handle    text NOT NULL CHECK (length(contact_handle) BETWEEN 1 AND 100),
    note              text CHECK (note IS NULL OR length(note) <= 500),
    discount_amount   bigint NOT NULL DEFAULT 0 CHECK (discount_amount >= 0),
    notice_agreed_at  timestamptz,
    checkin_code      text NOT NULL UNIQUE CHECK (length(checkin_code) >= 22),
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (event_id, user_id)
);
CREATE INDEX registrations_user_idx ON registrations (user_id);

CREATE TABLE registration_items (
    registration_id  uuid NOT NULL REFERENCES registrations (id) ON DELETE CASCADE,
    event_item_id    uuid NOT NULL REFERENCES event_items (id),
    quantity         int NOT NULL CHECK (quantity > 0),
    unit_price       bigint NOT NULL CHECK (unit_price >= 0),
    attended_quantity int NOT NULL DEFAULT 0,
    attended_at      timestamptz,
    attended_by      uuid REFERENCES users (id),
    PRIMARY KEY (registration_id, event_item_id),
    CHECK (attended_quantity >= 0 AND attended_quantity <= quantity)
);
CREATE INDEX registration_items_item_idx ON registration_items (event_item_id);

ALTER TABLE payments ADD CONSTRAINT payments_registration_id_fkey
    FOREIGN KEY (registration_id) REFERENCES registrations (id) ON DELETE CASCADE;
ALTER TABLE manager_invites ADD CONSTRAINT manager_invites_event_id_fkey
    FOREIGN KEY (event_id) REFERENCES events (id) ON DELETE CASCADE;

-- +goose Down
-- Brings back the tables as migration 7 left them, empty.
ALTER TABLE payments DROP CONSTRAINT payments_registration_id_fkey;
ALTER TABLE manager_invites DROP CONSTRAINT manager_invites_event_id_fkey;
DROP TABLE registration_items;
DROP TABLE registrations;
DROP TABLE event_discounts;
DROP TABLE event_items;
DROP TABLE event_managers;
DROP TABLE events;

CREATE TABLE events (
    id                    uuid PRIMARY KEY,
    title                 text,
    description           text,
    cover_image_url       text,
    status                bigint,
    start_time            timestamptz,
    end_time              timestamptz,
    registration_deadline timestamptz,
    location              text,
    creator_id            uuid,
    payment_methods       text[],
    allow_modification    boolean
);
ALTER TABLE events ADD CONSTRAINT fk_events_creator FOREIGN KEY (creator_id) REFERENCES users (id);

CREATE TABLE event_managers (
    event_id  uuid NOT NULL,
    user_id   uuid NOT NULL,
    PRIMARY KEY (event_id, user_id)
);
ALTER TABLE event_managers ADD CONSTRAINT fk_event_managers_event FOREIGN KEY (event_id) REFERENCES events (id);
ALTER TABLE event_managers ADD CONSTRAINT fk_event_managers_user FOREIGN KEY (user_id) REFERENCES users (id);

CREATE TABLE event_items (
    id                uuid PRIMARY KEY,
    event_id          uuid,
    name              text,
    price             bigint,
    min_participants  integer,
    max_participants  integer,
    start_time        timestamptz,
    end_time          timestamptz,
    allow_multiple    boolean
);
ALTER TABLE event_items ADD CONSTRAINT fk_events_items FOREIGN KEY (event_id) REFERENCES events (id);

CREATE TABLE discount_rules (
    id                  uuid PRIMARY KEY,
    event_id            uuid,
    min_quantity        integer,
    min_distinct_items  integer,
    discount_amount     bigint
);
ALTER TABLE discount_rules ADD CONSTRAINT fk_events_discounts FOREIGN KEY (event_id) REFERENCES events (id);

CREATE TABLE registrations (
    id                uuid PRIMARY KEY,
    event_id          uuid,
    user_id           uuid,
    status            bigint,
    payment_status    bigint,
    contact_info      text,
    notes             text,
    total_amount      bigint,
    discount_applied  bigint
);
ALTER TABLE registrations ADD CONSTRAINT fk_registrations_user FOREIGN KEY (user_id) REFERENCES users (id);

CREATE TABLE registration_items (
    id               uuid PRIMARY KEY,
    registration_id  uuid,
    event_item_id    uuid,
    quantity         bigint
);
ALTER TABLE registration_items ADD CONSTRAINT fk_registrations_selected_items FOREIGN KEY (registration_id) REFERENCES registrations (id);

ALTER TABLE payments ADD CONSTRAINT payments_registration_id_fkey
    FOREIGN KEY (registration_id) REFERENCES registrations (id) ON DELETE CASCADE;
ALTER TABLE manager_invites ADD CONSTRAINT manager_invites_event_id_fkey
    FOREIGN KEY (event_id) REFERENCES events (id) ON DELETE CASCADE;
