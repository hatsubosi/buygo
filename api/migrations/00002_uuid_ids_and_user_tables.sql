-- Work item 1-1: every id and every column that refers to another table
-- becomes uuid (so later stages can add foreign keys to any table), and the
-- user tables take their stage 1 shape from docs/wayfinder/impl/schema.sql.
-- There is no production data yet: existing rows are deleted.
-- Apart from users, tables only change column types here.

-- +goose Up
TRUNCATE categories, discount_rules, event_items, event_managers, events, group_buys, order_items, orders, price_templates, product_specs, products, project_managers, registration_items, registrations, users CASCADE;

-- Foreign keys must go while their columns change type.
ALTER TABLE event_managers DROP CONSTRAINT fk_event_managers_event;
ALTER TABLE event_managers DROP CONSTRAINT fk_event_managers_user;
ALTER TABLE events DROP CONSTRAINT fk_events_creator;
ALTER TABLE discount_rules DROP CONSTRAINT fk_events_discounts;
ALTER TABLE event_items DROP CONSTRAINT fk_events_items;
ALTER TABLE group_buys DROP CONSTRAINT fk_group_buys_creator;
ALTER TABLE products DROP CONSTRAINT fk_group_buys_products;
ALTER TABLE order_items DROP CONSTRAINT fk_orders_items;
ALTER TABLE product_specs DROP CONSTRAINT fk_products_specs;
ALTER TABLE project_managers DROP CONSTRAINT fk_project_managers_group_buy;
ALTER TABLE project_managers DROP CONSTRAINT fk_project_managers_user;
ALTER TABLE registration_items DROP CONSTRAINT fk_registrations_selected_items;
ALTER TABLE registrations DROP CONSTRAINT fk_registrations_user;
DROP INDEX idx_users_email;

ALTER TABLE categories
    ALTER COLUMN id TYPE uuid USING id::uuid;

ALTER TABLE discount_rules
    ALTER COLUMN id TYPE uuid USING id::uuid,
    ALTER COLUMN event_id TYPE uuid USING event_id::uuid;

ALTER TABLE event_items
    ALTER COLUMN id TYPE uuid USING id::uuid,
    ALTER COLUMN event_id TYPE uuid USING event_id::uuid;

ALTER TABLE event_managers
    ALTER COLUMN event_id TYPE uuid USING event_id::uuid,
    ALTER COLUMN user_id TYPE uuid USING user_id::uuid;

ALTER TABLE events
    ALTER COLUMN id TYPE uuid USING id::uuid,
    ALTER COLUMN creator_id TYPE uuid USING creator_id::uuid;

ALTER TABLE group_buys
    ALTER COLUMN id TYPE uuid USING id::uuid,
    ALTER COLUMN creator_id TYPE uuid USING creator_id::uuid;

ALTER TABLE order_items
    ALTER COLUMN id TYPE uuid USING id::uuid,
    ALTER COLUMN order_id TYPE uuid USING order_id::uuid,
    ALTER COLUMN product_id TYPE uuid USING product_id::uuid,
    ALTER COLUMN spec_id TYPE uuid USING spec_id::uuid;

ALTER TABLE orders
    ALTER COLUMN id TYPE uuid USING id::uuid,
    ALTER COLUMN group_buy_id TYPE uuid USING group_buy_id::uuid,
    ALTER COLUMN user_id TYPE uuid USING user_id::uuid,
    ALTER COLUMN shipping_method_id TYPE uuid USING shipping_method_id::uuid;

ALTER TABLE price_templates
    ALTER COLUMN id TYPE uuid USING id::uuid;

ALTER TABLE product_specs
    ALTER COLUMN id TYPE uuid USING id::uuid,
    ALTER COLUMN product_id TYPE uuid USING product_id::uuid;

ALTER TABLE products
    ALTER COLUMN id TYPE uuid USING id::uuid,
    ALTER COLUMN group_buy_id TYPE uuid USING group_buy_id::uuid;

ALTER TABLE project_managers
    ALTER COLUMN group_buy_id TYPE uuid USING group_buy_id::uuid,
    ALTER COLUMN user_id TYPE uuid USING user_id::uuid;

ALTER TABLE registration_items
    ALTER COLUMN id TYPE uuid USING id::uuid,
    ALTER COLUMN registration_id TYPE uuid USING registration_id::uuid,
    ALTER COLUMN event_item_id TYPE uuid USING event_item_id::uuid;

ALTER TABLE registrations
    ALTER COLUMN id TYPE uuid USING id::uuid,
    ALTER COLUMN event_id TYPE uuid USING event_id::uuid,
    ALTER COLUMN user_id TYPE uuid USING user_id::uuid;

ALTER TABLE users
    ALTER COLUMN id TYPE uuid USING id::uuid;

ALTER TABLE event_managers ADD CONSTRAINT fk_event_managers_event FOREIGN KEY (event_id) REFERENCES events(id);
ALTER TABLE event_managers ADD CONSTRAINT fk_event_managers_user FOREIGN KEY (user_id) REFERENCES users(id);
ALTER TABLE events ADD CONSTRAINT fk_events_creator FOREIGN KEY (creator_id) REFERENCES users(id);
ALTER TABLE discount_rules ADD CONSTRAINT fk_events_discounts FOREIGN KEY (event_id) REFERENCES events(id);
ALTER TABLE event_items ADD CONSTRAINT fk_events_items FOREIGN KEY (event_id) REFERENCES events(id);
ALTER TABLE group_buys ADD CONSTRAINT fk_group_buys_creator FOREIGN KEY (creator_id) REFERENCES users(id);
ALTER TABLE products ADD CONSTRAINT fk_group_buys_products FOREIGN KEY (group_buy_id) REFERENCES group_buys(id);
ALTER TABLE order_items ADD CONSTRAINT fk_orders_items FOREIGN KEY (order_id) REFERENCES orders(id);
ALTER TABLE product_specs ADD CONSTRAINT fk_products_specs FOREIGN KEY (product_id) REFERENCES products(id);
ALTER TABLE project_managers ADD CONSTRAINT fk_project_managers_group_buy FOREIGN KEY (group_buy_id) REFERENCES group_buys(id);
ALTER TABLE project_managers ADD CONSTRAINT fk_project_managers_user FOREIGN KEY (user_id) REFERENCES users(id);
ALTER TABLE registration_items ADD CONSTRAINT fk_registrations_selected_items FOREIGN KEY (registration_id) REFERENCES registrations(id);
ALTER TABLE registrations ADD CONSTRAINT fk_registrations_user FOREIGN KEY (user_id) REFERENCES users(id);

-- users: the shape in schema.sql.
ALTER TABLE users RENAME COLUMN name TO display_name;
ALTER TABLE users RENAME COLUMN photo_url TO avatar_url;
ALTER TABLE users
    DROP COLUMN updated_at,
    DROP COLUMN role,
    ADD COLUMN role text NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'organizer', 'sysadmin')),
    ADD COLUMN suspended_at timestamptz,
    ADD COLUMN default_contact_platform text CHECK (default_contact_platform IS NULL OR default_contact_platform IN ('line', 'discord', 'plurk', 'other')),
    ADD COLUMN default_contact_handle text CHECK (default_contact_handle IS NULL OR length(default_contact_handle) <= 100),
    ALTER COLUMN display_name SET NOT NULL,
    ADD CONSTRAINT users_display_name_check CHECK (length(display_name) BETWEEN 1 AND 50),
    ALTER COLUMN created_at SET NOT NULL,
    ALTER COLUMN created_at SET DEFAULT now();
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
    created_at    timestamptz NOT NULL,          -- no default: written by the program from its clock
    last_seen_at  timestamptz NOT NULL,          -- same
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

-- +goose Down
DROP TABLE access_tokens, sessions, user_identities;

TRUNCATE categories, discount_rules, event_items, event_managers, events, group_buys, order_items, orders, price_templates, product_specs, products, project_managers, registration_items, registrations, users CASCADE;

DROP INDEX users_display_name_idx;
ALTER TABLE users
    DROP CONSTRAINT users_display_name_check,
    ALTER COLUMN display_name DROP NOT NULL,
    ALTER COLUMN created_at DROP NOT NULL,
    ALTER COLUMN created_at DROP DEFAULT,
    DROP COLUMN default_contact_handle,
    DROP COLUMN default_contact_platform,
    DROP COLUMN suspended_at,
    DROP COLUMN role,
    ADD COLUMN role bigint,
    ADD COLUMN updated_at timestamp with time zone;
ALTER TABLE users RENAME COLUMN avatar_url TO photo_url;
ALTER TABLE users RENAME COLUMN display_name TO name;

ALTER TABLE event_managers DROP CONSTRAINT fk_event_managers_event;
ALTER TABLE event_managers DROP CONSTRAINT fk_event_managers_user;
ALTER TABLE events DROP CONSTRAINT fk_events_creator;
ALTER TABLE discount_rules DROP CONSTRAINT fk_events_discounts;
ALTER TABLE event_items DROP CONSTRAINT fk_events_items;
ALTER TABLE group_buys DROP CONSTRAINT fk_group_buys_creator;
ALTER TABLE products DROP CONSTRAINT fk_group_buys_products;
ALTER TABLE order_items DROP CONSTRAINT fk_orders_items;
ALTER TABLE product_specs DROP CONSTRAINT fk_products_specs;
ALTER TABLE project_managers DROP CONSTRAINT fk_project_managers_group_buy;
ALTER TABLE project_managers DROP CONSTRAINT fk_project_managers_user;
ALTER TABLE registration_items DROP CONSTRAINT fk_registrations_selected_items;
ALTER TABLE registrations DROP CONSTRAINT fk_registrations_user;

ALTER TABLE categories
    ALTER COLUMN id TYPE text USING id::text;

ALTER TABLE discount_rules
    ALTER COLUMN id TYPE text USING id::text,
    ALTER COLUMN event_id TYPE text USING event_id::text;

ALTER TABLE event_items
    ALTER COLUMN id TYPE text USING id::text,
    ALTER COLUMN event_id TYPE text USING event_id::text;

ALTER TABLE event_managers
    ALTER COLUMN event_id TYPE text USING event_id::text,
    ALTER COLUMN user_id TYPE text USING user_id::text;

ALTER TABLE events
    ALTER COLUMN id TYPE text USING id::text,
    ALTER COLUMN creator_id TYPE text USING creator_id::text;

ALTER TABLE group_buys
    ALTER COLUMN id TYPE text USING id::text,
    ALTER COLUMN creator_id TYPE text USING creator_id::text;

ALTER TABLE order_items
    ALTER COLUMN id TYPE text USING id::text,
    ALTER COLUMN order_id TYPE text USING order_id::text,
    ALTER COLUMN product_id TYPE text USING product_id::text,
    ALTER COLUMN spec_id TYPE text USING spec_id::text;

ALTER TABLE orders
    ALTER COLUMN id TYPE text USING id::text,
    ALTER COLUMN group_buy_id TYPE text USING group_buy_id::text,
    ALTER COLUMN user_id TYPE text USING user_id::text,
    ALTER COLUMN shipping_method_id TYPE text USING shipping_method_id::text;

ALTER TABLE price_templates
    ALTER COLUMN id TYPE text USING id::text;

ALTER TABLE product_specs
    ALTER COLUMN id TYPE text USING id::text,
    ALTER COLUMN product_id TYPE text USING product_id::text;

ALTER TABLE products
    ALTER COLUMN id TYPE text USING id::text,
    ALTER COLUMN group_buy_id TYPE text USING group_buy_id::text;

ALTER TABLE project_managers
    ALTER COLUMN group_buy_id TYPE text USING group_buy_id::text,
    ALTER COLUMN user_id TYPE text USING user_id::text;

ALTER TABLE registration_items
    ALTER COLUMN id TYPE text USING id::text,
    ALTER COLUMN registration_id TYPE text USING registration_id::text,
    ALTER COLUMN event_item_id TYPE text USING event_item_id::text;

ALTER TABLE registrations
    ALTER COLUMN id TYPE text USING id::text,
    ALTER COLUMN event_id TYPE text USING event_id::text,
    ALTER COLUMN user_id TYPE text USING user_id::text;

ALTER TABLE users
    ALTER COLUMN id TYPE text USING id::text;

ALTER TABLE event_managers ADD CONSTRAINT fk_event_managers_event FOREIGN KEY (event_id) REFERENCES events(id);
ALTER TABLE event_managers ADD CONSTRAINT fk_event_managers_user FOREIGN KEY (user_id) REFERENCES users(id);
ALTER TABLE events ADD CONSTRAINT fk_events_creator FOREIGN KEY (creator_id) REFERENCES users(id);
ALTER TABLE discount_rules ADD CONSTRAINT fk_events_discounts FOREIGN KEY (event_id) REFERENCES events(id);
ALTER TABLE event_items ADD CONSTRAINT fk_events_items FOREIGN KEY (event_id) REFERENCES events(id);
ALTER TABLE group_buys ADD CONSTRAINT fk_group_buys_creator FOREIGN KEY (creator_id) REFERENCES users(id);
ALTER TABLE products ADD CONSTRAINT fk_group_buys_products FOREIGN KEY (group_buy_id) REFERENCES group_buys(id);
ALTER TABLE order_items ADD CONSTRAINT fk_orders_items FOREIGN KEY (order_id) REFERENCES orders(id);
ALTER TABLE product_specs ADD CONSTRAINT fk_products_specs FOREIGN KEY (product_id) REFERENCES products(id);
ALTER TABLE project_managers ADD CONSTRAINT fk_project_managers_group_buy FOREIGN KEY (group_buy_id) REFERENCES group_buys(id);
ALTER TABLE project_managers ADD CONSTRAINT fk_project_managers_user FOREIGN KEY (user_id) REFERENCES users(id);
ALTER TABLE registration_items ADD CONSTRAINT fk_registrations_selected_items FOREIGN KEY (registration_id) REFERENCES registrations(id);
ALTER TABLE registrations ADD CONSTRAINT fk_registrations_user FOREIGN KEY (user_id) REFERENCES users(id);
CREATE UNIQUE INDEX idx_users_email ON users USING btree (email);
