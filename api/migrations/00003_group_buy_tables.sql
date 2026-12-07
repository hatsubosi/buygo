-- Work item 2-1: the group buy tables take their stage 2 shape from
-- docs/wayfinder/impl/schema.sql: group_buys, group_buy_managers (was
-- project_managers), favorite_managers, pickup_options (was the JSON
-- shipping_configs column), products, product_specs (now with the quantity
-- cap) and manager_invites. Prices and exchange rates become numeric,
-- statuses text. The two template tables and dropping categories come with
-- work item 2-8; orders and order_items keep their shape until stage 3.
-- There is no production data yet: existing group buys and their orders are
-- deleted, and the tables are created anew.

-- +goose Up
TRUNCATE order_items, orders;
DROP TABLE product_specs, products, project_managers, group_buys;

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
    updated_at                 timestamptz NOT NULL DEFAULT now()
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
    image_key           text,
    external_image_url  text CHECK (external_image_url IS NULL OR length(external_image_url) <= 2000),
    source_url          text CHECK (source_url IS NULL OR length(source_url) <= 2000),
    sort_order          int NOT NULL DEFAULT 0,
    UNIQUE (product_id, name) DEFERRABLE INITIALLY DEFERRED
);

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
TRUNCATE order_items, orders;
DROP TABLE manager_invites, product_specs, products, pickup_options, favorite_managers, group_buy_managers, group_buys;

CREATE TABLE group_buys (
    id uuid NOT NULL,
    title text,
    description text,
    cover_image text,
    status bigint,
    exchange_rate numeric,
    source_currency text,
    rounding_method bigint,
    rounding_digit bigint,
    creator_id uuid,
    shipping_configs text,
    created_at timestamp with time zone,
    deadline timestamp with time zone
);

CREATE TABLE products (
    id uuid NOT NULL,
    group_buy_id uuid,
    name text,
    description text,
    image_url text,
    price_original bigint,
    exchange_rate numeric,
    price_final bigint,
    max_quantity integer,
    rounding_method bigint,
    rounding_digit bigint
);

CREATE TABLE product_specs (
    id uuid NOT NULL,
    product_id uuid,
    name text
);

CREATE TABLE project_managers (
    group_buy_id uuid NOT NULL,
    user_id uuid NOT NULL
);

ALTER TABLE ONLY group_buys ADD CONSTRAINT group_buys_pkey PRIMARY KEY (id);
ALTER TABLE ONLY product_specs ADD CONSTRAINT product_specs_pkey PRIMARY KEY (id);
ALTER TABLE ONLY products ADD CONSTRAINT products_pkey PRIMARY KEY (id);
ALTER TABLE ONLY project_managers ADD CONSTRAINT project_managers_pkey PRIMARY KEY (group_buy_id, user_id);
ALTER TABLE ONLY group_buys ADD CONSTRAINT fk_group_buys_creator FOREIGN KEY (creator_id) REFERENCES users(id);
ALTER TABLE ONLY products ADD CONSTRAINT fk_group_buys_products FOREIGN KEY (group_buy_id) REFERENCES group_buys(id);
ALTER TABLE ONLY product_specs ADD CONSTRAINT fk_products_specs FOREIGN KEY (product_id) REFERENCES products(id);
ALTER TABLE ONLY project_managers ADD CONSTRAINT fk_project_managers_group_buy FOREIGN KEY (group_buy_id) REFERENCES group_buys(id);
ALTER TABLE ONLY project_managers ADD CONSTRAINT fk_project_managers_user FOREIGN KEY (user_id) REFERENCES users(id);
