-- Baseline: the schema that GORM AutoMigrate produced for the models in
-- internal/adapter/repository/postgres/model before migrations existed
-- (pg_dump --schema-only of PostgreSQL 18, owner/privileges stripped).
-- Do not edit: later changes go in new migration files.

-- +goose Up
CREATE TABLE categories (
    id text NOT NULL,
    name text,
    spec_names text[]
);

CREATE TABLE discount_rules (
    id text NOT NULL,
    event_id text,
    min_quantity integer,
    min_distinct_items integer,
    discount_amount bigint
);

CREATE TABLE event_items (
    id text NOT NULL,
    event_id text,
    name text,
    price bigint,
    min_participants integer,
    max_participants integer,
    start_time timestamp with time zone,
    end_time timestamp with time zone,
    allow_multiple boolean
);

CREATE TABLE event_managers (
    event_id text NOT NULL,
    user_id text NOT NULL
);

CREATE TABLE events (
    id text NOT NULL,
    title text,
    description text,
    cover_image_url text,
    status bigint,
    start_time timestamp with time zone,
    end_time timestamp with time zone,
    registration_deadline timestamp with time zone,
    location text,
    creator_id text,
    payment_methods text[],
    allow_modification boolean
);

CREATE TABLE group_buys (
    id text NOT NULL,
    title text,
    description text,
    cover_image text,
    status bigint,
    exchange_rate numeric,
    source_currency text,
    rounding_method bigint,
    rounding_digit bigint,
    creator_id text,
    shipping_configs text,
    created_at timestamp with time zone,
    deadline timestamp with time zone
);

CREATE TABLE order_items (
    id text NOT NULL,
    order_id text,
    product_id text,
    spec_id text,
    quantity bigint,
    status bigint,
    product_name text,
    spec_name text,
    price bigint
);

CREATE TABLE orders (
    id text NOT NULL,
    group_buy_id text,
    user_id text,
    total_amount bigint,
    payment_status bigint,
    contact_info text,
    shipping_address text,
    payment_method text,
    payment_account_last5 text,
    paid_at timestamp with time zone,
    payment_amount bigint,
    shipping_method_id text,
    shipping_fee bigint,
    note text,
    created_at timestamp with time zone
);

CREATE TABLE price_templates (
    id text NOT NULL,
    name text,
    source_currency text,
    exchange_rate numeric,
    rounding_method bigint,
    rounding_digit bigint,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);

CREATE TABLE product_specs (
    id text NOT NULL,
    product_id text,
    name text
);

CREATE TABLE products (
    id text NOT NULL,
    group_buy_id text,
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

CREATE TABLE project_managers (
    group_buy_id text NOT NULL,
    user_id text NOT NULL
);

CREATE TABLE registration_items (
    id text NOT NULL,
    registration_id text,
    event_item_id text,
    quantity bigint
);

CREATE TABLE registrations (
    id text NOT NULL,
    event_id text,
    user_id text,
    status bigint,
    payment_status bigint,
    contact_info text,
    notes text,
    total_amount bigint,
    discount_applied bigint
);

CREATE TABLE users (
    id text NOT NULL,
    name text,
    email text,
    photo_url text,
    role bigint,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);

ALTER TABLE ONLY categories
    ADD CONSTRAINT categories_pkey PRIMARY KEY (id);

ALTER TABLE ONLY discount_rules
    ADD CONSTRAINT discount_rules_pkey PRIMARY KEY (id);

ALTER TABLE ONLY event_items
    ADD CONSTRAINT event_items_pkey PRIMARY KEY (id);

ALTER TABLE ONLY event_managers
    ADD CONSTRAINT event_managers_pkey PRIMARY KEY (event_id, user_id);

ALTER TABLE ONLY events
    ADD CONSTRAINT events_pkey PRIMARY KEY (id);

ALTER TABLE ONLY group_buys
    ADD CONSTRAINT group_buys_pkey PRIMARY KEY (id);

ALTER TABLE ONLY order_items
    ADD CONSTRAINT order_items_pkey PRIMARY KEY (id);

ALTER TABLE ONLY orders
    ADD CONSTRAINT orders_pkey PRIMARY KEY (id);

ALTER TABLE ONLY price_templates
    ADD CONSTRAINT price_templates_pkey PRIMARY KEY (id);

ALTER TABLE ONLY product_specs
    ADD CONSTRAINT product_specs_pkey PRIMARY KEY (id);

ALTER TABLE ONLY products
    ADD CONSTRAINT products_pkey PRIMARY KEY (id);

ALTER TABLE ONLY project_managers
    ADD CONSTRAINT project_managers_pkey PRIMARY KEY (group_buy_id, user_id);

ALTER TABLE ONLY registration_items
    ADD CONSTRAINT registration_items_pkey PRIMARY KEY (id);

ALTER TABLE ONLY registrations
    ADD CONSTRAINT registrations_pkey PRIMARY KEY (id);

ALTER TABLE ONLY users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);

CREATE UNIQUE INDEX idx_users_email ON users USING btree (email);

ALTER TABLE ONLY event_managers
    ADD CONSTRAINT fk_event_managers_event FOREIGN KEY (event_id) REFERENCES events(id);

ALTER TABLE ONLY event_managers
    ADD CONSTRAINT fk_event_managers_user FOREIGN KEY (user_id) REFERENCES users(id);

ALTER TABLE ONLY events
    ADD CONSTRAINT fk_events_creator FOREIGN KEY (creator_id) REFERENCES users(id);

ALTER TABLE ONLY discount_rules
    ADD CONSTRAINT fk_events_discounts FOREIGN KEY (event_id) REFERENCES events(id);

ALTER TABLE ONLY event_items
    ADD CONSTRAINT fk_events_items FOREIGN KEY (event_id) REFERENCES events(id);

ALTER TABLE ONLY group_buys
    ADD CONSTRAINT fk_group_buys_creator FOREIGN KEY (creator_id) REFERENCES users(id);

ALTER TABLE ONLY products
    ADD CONSTRAINT fk_group_buys_products FOREIGN KEY (group_buy_id) REFERENCES group_buys(id);

ALTER TABLE ONLY order_items
    ADD CONSTRAINT fk_orders_items FOREIGN KEY (order_id) REFERENCES orders(id);

ALTER TABLE ONLY product_specs
    ADD CONSTRAINT fk_products_specs FOREIGN KEY (product_id) REFERENCES products(id);

ALTER TABLE ONLY project_managers
    ADD CONSTRAINT fk_project_managers_group_buy FOREIGN KEY (group_buy_id) REFERENCES group_buys(id);

ALTER TABLE ONLY project_managers
    ADD CONSTRAINT fk_project_managers_user FOREIGN KEY (user_id) REFERENCES users(id);

ALTER TABLE ONLY registration_items
    ADD CONSTRAINT fk_registrations_selected_items FOREIGN KEY (registration_id) REFERENCES registrations(id);

ALTER TABLE ONLY registrations
    ADD CONSTRAINT fk_registrations_user FOREIGN KEY (user_id) REFERENCES users(id);

-- +goose Down
DROP TABLE categories, discount_rules, event_items, event_managers, events, group_buys, order_items, orders, price_templates, product_specs, products, project_managers, registration_items, registrations, users CASCADE;
