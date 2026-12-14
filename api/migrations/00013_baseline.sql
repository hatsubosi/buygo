-- The whole schema as of launch: migrations 00001 to 00012 merged into one.
-- What each table and column is for: docs/wayfinder/impl/schema.sql.
--
-- It keeps counting at 13, so that a database built from the old files fails
-- here ("already exists") instead of passing as up to date and later skipping
-- a new 00002. Such a development database has to be rebuilt: deploy/README.md.

-- +goose Up
CREATE TABLE users (
    id            uuid PRIMARY KEY,
    display_name  text NOT NULL CHECK (length(display_name) BETWEEN 1 AND 50),
    avatar_url    text,
    email         text,
    role          text NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'organizer', 'sysadmin')),
    suspended_at  timestamptz,
    default_contact_platform  text CHECK (default_contact_platform IS NULL OR default_contact_platform IN ('line', 'discord', 'plurk', 'other')),
    default_contact_handle    text CHECK (default_contact_handle IS NULL OR length(default_contact_handle) <= 100),
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX users_display_name_idx ON users (lower(display_name));

CREATE TABLE user_identities (
    id          uuid PRIMARY KEY,
    user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    provider    text NOT NULL CHECK (provider IN ('discord', 'line', 'google', 'apple', 'dev')),
    subject     text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (provider, subject),
    UNIQUE (user_id, provider)
);

CREATE TABLE sessions (
    id            uuid PRIMARY KEY,
    token_hash    bytea NOT NULL UNIQUE,
    user_id       uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at    timestamptz NOT NULL,
    last_seen_at  timestamptz NOT NULL,
    expires_at    timestamptz NOT NULL
);
CREATE INDEX sessions_user_id_idx ON sessions (user_id);
CREATE INDEX sessions_expires_at_idx ON sessions (expires_at);

CREATE TABLE access_tokens (
    id            uuid PRIMARY KEY,
    user_id       uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name          text NOT NULL CHECK (length(name) BETWEEN 1 AND 50),
    token_hash    bytea NOT NULL UNIQUE,
    expires_at    timestamptz NOT NULL,
    revoked_at    timestamptz,
    last_used_at  timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX access_tokens_user_id_idx ON access_tokens (user_id);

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

CREATE TABLE rate_rounding_templates (
    id               uuid PRIMARY KEY,
    name             text NOT NULL CHECK (length(name) BETWEEN 1 AND 50),
    source_currency  text NOT NULL CHECK (source_currency ~ '^[A-Z]{3}$'),
    exchange_rate    numeric(12,6) NOT NULL CHECK (exchange_rate > 0),
    rounding_method  text NOT NULL CHECK (rounding_method IN ('floor', 'ceil', 'round')),
    rounding_digit   int  NOT NULL CHECK (rounding_digit BETWEEN 0 AND 4),
    created_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE spec_templates (
    id          uuid PRIMARY KEY,
    name        text NOT NULL CHECK (length(name) BETWEEN 1 AND 50),
    spec_names  text[] NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE group_buys (
    id                         uuid PRIMARY KEY,
    creator_id                 uuid NOT NULL REFERENCES users (id),
    title                      text NOT NULL CHECK (length(title) BETWEEN 1 AND 100),
    description                text CHECK (description IS NULL OR length(description) <= 5000),
    cover_image_key            text,
    status                     text NOT NULL DEFAULT 'draft'
                               CHECK (status IN ('draft', 'open', 'closed', 'archived')),
    deadline                   timestamptz,
    source_currency            text NOT NULL CHECK (source_currency ~ '^[A-Z]{3}$'),
    exchange_rate              numeric(12,6) NOT NULL CHECK (exchange_rate > 0),
    actual_exchange_rate       numeric(12,6) CHECK (actual_exchange_rate IS NULL OR actual_exchange_rate > 0),
    rounding_method            text NOT NULL DEFAULT 'ceil' CHECK (rounding_method IN ('floor', 'ceil', 'round')),
    rounding_digit             int  NOT NULL DEFAULT 0 CHECK (rounding_digit BETWEEN 0 AND 4),
    pricing_mode               text NOT NULL DEFAULT 'per_item' CHECK (pricing_mode IN ('per_item', 'whole_order')),
    notice_text                text CHECK (notice_text IS NULL OR length(notice_text) <= 5000),
    expected_arrival_text      text CHECK (expected_arrival_text IS NULL OR length(expected_arrival_text) <= 200),
    pickup_timing              text NOT NULL DEFAULT 'at_order' CHECK (pickup_timing IN ('at_order', 'at_arrival')),
    payment_timing             text NOT NULL DEFAULT 'at_order' CHECK (payment_timing IN ('at_order', 'at_delivery')),
    payment_timing_changed_at  timestamptz,
    payment_cash_enabled       boolean NOT NULL DEFAULT true,
    payment_transfer_enabled   boolean NOT NULL DEFAULT false,
    transfer_instructions      text CHECK (transfer_instructions IS NULL OR length(transfer_instructions) <= 1000),
    created_at                 timestamptz NOT NULL DEFAULT now(),
    updated_at                 timestamptz NOT NULL DEFAULT now(),
    archived_at                timestamptz,
    organizer_contacts         jsonb NOT NULL DEFAULT '[]'
        CHECK (jsonb_typeof(organizer_contacts) = 'array' AND jsonb_array_length(organizer_contacts) <= 5),
    organizer_contact_visibility text NOT NULL DEFAULT 'participants'
        CHECK (organizer_contact_visibility IN ('participants', 'everyone')),
    CONSTRAINT group_buys_archived_at_check CHECK ((status = 'archived') = (archived_at IS NOT NULL))
);
CREATE INDEX group_buys_status_deadline_idx ON group_buys (status, deadline);
CREATE INDEX group_buys_creator_idx ON group_buys (creator_id);

CREATE TABLE group_buy_managers (
    group_buy_id  uuid NOT NULL REFERENCES group_buys (id) ON DELETE CASCADE,
    user_id       uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (group_buy_id, user_id)
);
CREATE INDEX group_buy_managers_user_idx ON group_buy_managers (user_id);

CREATE TABLE favorite_managers (
    owner_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (owner_id, user_id),
    CHECK (owner_id <> user_id)
);

CREATE TABLE pickup_options (
    id            uuid PRIMARY KEY,
    group_buy_id  uuid NOT NULL REFERENCES group_buys (id) ON DELETE CASCADE,
    type          text NOT NULL CHECK (type IN ('self', 'home', 'store')),
    fee           bigint NOT NULL DEFAULT 0 CHECK (fee >= 0),
    info_mode     text NOT NULL DEFAULT 'collect' CHECK (info_mode IN ('collect', 'external_link')),
    external_url  text CHECK (external_url IS NULL OR length(external_url) <= 2000),
    note          text CHECK (note IS NULL OR length(note) BETWEEN 1 AND 30),
    UNIQUE (group_buy_id, type),
    CHECK (info_mode = 'collect' OR type = 'store')
);

CREATE TABLE products (
    id                  uuid PRIMARY KEY,
    group_buy_id        uuid NOT NULL REFERENCES group_buys (id) ON DELETE CASCADE,
    name                text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    description         text CHECK (description IS NULL OR length(description) <= 5000),
    image_key           text,
    external_image_url  text CHECK (external_image_url IS NULL OR length(external_image_url) <= 2000),
    price_original      numeric(12,2) NOT NULL CHECK (price_original >= 0),
    exchange_rate       numeric(12,6) CHECK (exchange_rate IS NULL OR exchange_rate > 0),
    rounding_method     text CHECK (rounding_method IS NULL OR rounding_method IN ('floor', 'ceil', 'round')),
    rounding_digit      int  CHECK (rounding_digit IS NULL OR rounding_digit BETWEEN 0 AND 4),
    CHECK ((rounding_method IS NULL) = (rounding_digit IS NULL)),
    price_final         bigint NOT NULL CHECK (price_final >= 0),
    source_url          text CHECK (source_url IS NULL OR length(source_url) <= 2000),
    sort_order          int NOT NULL DEFAULT 0,
    created_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX products_group_buy_idx ON products (group_buy_id, sort_order);

CREATE TABLE product_specs (
    id                  uuid PRIMARY KEY,
    product_id          uuid NOT NULL REFERENCES products (id) ON DELETE CASCADE,
    name                text NOT NULL CHECK (length(name) <= 50),
    is_default          boolean NOT NULL DEFAULT false,
    CHECK ((name = '') = is_default),
    max_quantity        int CHECK (max_quantity IS NULL OR max_quantity >= 0),
    per_person_limit    int CHECK (per_person_limit IS NULL OR per_person_limit > 0),
    price_original      numeric(12,2) CHECK (price_original IS NULL OR price_original >= 0),
    CONSTRAINT product_specs_default_price_check CHECK (NOT (is_default AND price_original IS NOT NULL)),
    price_final         bigint NOT NULL CHECK (price_final >= 0),
    image_key           text,
    external_image_url  text CHECK (external_image_url IS NULL OR length(external_image_url) <= 2000),
    source_url          text CHECK (source_url IS NULL OR length(source_url) <= 2000),
    sort_order          int NOT NULL DEFAULT 0,
    UNIQUE (product_id, name) DEFERRABLE INITIALLY DEFERRED
);

CREATE TABLE orders (
    id                       uuid PRIMARY KEY,
    group_buy_id             uuid NOT NULL REFERENCES group_buys (id),
    user_id                  uuid NOT NULL REFERENCES users (id),
    contact_platform         text NOT NULL CHECK (contact_platform IN ('line', 'discord', 'plurk', 'other')),
    contact_handle           text NOT NULL CHECK (length(contact_handle) BETWEEN 1 AND 100),
    note                     text CHECK (note IS NULL OR length(note) <= 500),
    pickup_type              text CHECK (pickup_type IS NULL OR pickup_type IN ('self', 'home', 'store')),
    shipping_fee             bigint NOT NULL DEFAULT 0 CHECK (shipping_fee >= 0),
    recipient_name           text CHECK (recipient_name IS NULL OR length(recipient_name) <= 50),
    recipient_phone          text CHECK (recipient_phone IS NULL OR length(recipient_phone) <= 50),
    address                  text CHECK (address IS NULL OR length(address) <= 200),
    store_brand              text CHECK (store_brand IS NULL OR length(store_brand) <= 50),
    store_name               text CHECK (store_name IS NULL OR length(store_name) <= 50),
    pickup_external_url      text CHECK (pickup_external_url IS NULL OR length(pickup_external_url) <= 2000),
    pickup_external_done_at  timestamptz,
    notice_agreed_at         timestamptz,
    created_at               timestamptz NOT NULL,
    updated_at               timestamptz NOT NULL DEFAULT now(),
    UNIQUE (group_buy_id, user_id)
);
CREATE INDEX orders_user_idx ON orders (user_id);

CREATE TABLE order_items (
    id          uuid PRIMARY KEY,
    order_id    uuid NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    product_id  uuid NOT NULL REFERENCES products (id),
    spec_id     uuid NOT NULL REFERENCES product_specs (id),
    quantity    int NOT NULL CHECK (quantity > 0),
    unit_price  bigint CHECK (unit_price IS NULL OR unit_price >= 0),
    status      text NOT NULL DEFAULT 'unordered'
                CHECK (status IN ('unordered', 'ordered', 'arrived_overseas', 'shipped_overseas',
                                  'arrived_domestic', 'delivered', 'failed')),
    ordered_at  timestamptz NOT NULL
);
CREATE INDEX order_items_order_idx ON order_items (order_id);
CREATE INDEX order_items_spec_status_idx ON order_items (spec_id, status, ordered_at, id);

CREATE TABLE order_adjustments (
    id          uuid PRIMARY KEY,
    order_id    uuid NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    label       text NOT NULL CHECK (length(label) BETWEEN 1 AND 100),
    amount      bigint NOT NULL CHECK (amount <> 0),
    created_by  uuid NOT NULL REFERENCES users (id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX order_adjustments_order_idx ON order_adjustments (order_id);

CREATE TABLE group_buy_costs (
    id                  uuid PRIMARY KEY,
    group_buy_id        uuid NOT NULL REFERENCES group_buys (id) ON DELETE CASCADE,
    kind                text NOT NULL CHECK (kind IN ('overseas_shipping', 'international_shipping', 'customs', 'other')),
    name                text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    amount              numeric(12,2) NOT NULL CHECK (amount > 0),
    currency            text NOT NULL,
    shared              boolean NOT NULL DEFAULT false,
    split_method        text NOT NULL DEFAULT 'by_amount' CHECK (split_method IN ('by_amount', 'per_head', 'by_quantity')),
    share_confirmed_at  timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CHECK (share_confirmed_at IS NULL OR shared)
);
CREATE INDEX group_buy_costs_group_buy_idx ON group_buy_costs (group_buy_id);

CREATE TABLE cost_shares (
    cost_id   uuid NOT NULL REFERENCES group_buy_costs (id) ON DELETE CASCADE,
    order_id  uuid NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    amount    bigint NOT NULL CHECK (amount >= 0),
    PRIMARY KEY (cost_id, order_id)
);
CREATE INDEX cost_shares_order_idx ON cost_shares (order_id);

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
    archived_at               timestamptz,
    organizer_contacts        jsonb NOT NULL DEFAULT '[]'
        CHECK (jsonb_typeof(organizer_contacts) = 'array' AND jsonb_array_length(organizer_contacts) <= 5),
    organizer_contact_visibility text NOT NULL DEFAULT 'participants'
        CHECK (organizer_contact_visibility IN ('participants', 'everyone')),
    time_zone                 text NOT NULL DEFAULT 'Asia/Taipei' CHECK (time_zone <> ''),
    CHECK (end_time >= start_time),
    CONSTRAINT events_archived_at_check CHECK ((status = 'archived') = (archived_at IS NOT NULL))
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

CREATE TABLE payments (
    id               uuid PRIMARY KEY,
    order_id         uuid REFERENCES orders (id) ON DELETE CASCADE,
    registration_id  uuid REFERENCES registrations (id) ON DELETE CASCADE,
    method           text NOT NULL CHECK (method IN ('cash', 'transfer')),
    account_last5    text CHECK (account_last5 IS NULL OR account_last5 ~ '^[0-9]{5}$'),
    amount           bigint NOT NULL CHECK (amount <> 0),
    paid_at          timestamptz NOT NULL,
    status           text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'confirmed', 'rejected')),
    reject_reason    text CHECK (reject_reason IS NULL OR length(reject_reason) <= 200),
    confirmed_at     timestamptz,
    confirmed_by     uuid REFERENCES users (id),
    recorded_by      uuid NOT NULL REFERENCES users (id),
    created_at       timestamptz NOT NULL DEFAULT now(),
    CHECK ((order_id IS NULL) <> (registration_id IS NULL))
);
CREATE INDEX payments_order_idx ON payments (order_id);
CREATE INDEX payments_registration_idx ON payments (registration_id);

CREATE TABLE manager_invites (
    id            uuid PRIMARY KEY,
    token_hash    bytea NOT NULL UNIQUE,
    group_buy_id  uuid REFERENCES group_buys (id) ON DELETE CASCADE,
    event_id      uuid REFERENCES events (id) ON DELETE CASCADE,
    created_by    uuid NOT NULL REFERENCES users (id),
    expires_at    timestamptz NOT NULL,
    revoked_at    timestamptz,
    used_at       timestamptz,
    used_by       uuid REFERENCES users (id),
    created_at    timestamptz NOT NULL DEFAULT now(),
    CHECK ((group_buy_id IS NULL) <> (event_id IS NULL)),
    CHECK ((used_at IS NULL) = (used_by IS NULL))
);

-- +goose Down
-- Rolling this back would drop every table and all data, so it is refused.
-- +goose StatementBegin
DO $$ BEGIN
    RAISE EXCEPTION 'the baseline migration cannot be rolled back: it would delete all data';
END $$;
-- +goose StatementEnd
