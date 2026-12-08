-- Work item 3-1: orders and order_items take their stage 3 shape from
-- docs/wayfinder/impl/schema.sql, and payments is new.
-- orders lose the amount, the free-text address and shipping method and the
-- embedded payment columns, and gain the structured pickup columns, the
-- contact columns, notice_agreed_at and the (group buy, user) unique key.
-- order_items lose the name snapshots, gain ordered_at and a nullable
-- unit_price (replacing price), and the status becomes text with seven
-- values. created_at and ordered_at have no DEFAULT on purpose: the code
-- writes them from the injected clock (algorithms.md, opening notes).
-- There is no production data yet, so existing orders are deleted instead
-- of converted.

-- +goose Up
TRUNCATE order_items, orders;

ALTER TABLE orders
    DROP COLUMN total_amount,
    DROP COLUMN payment_status,
    DROP COLUMN contact_info,
    DROP COLUMN shipping_address,
    DROP COLUMN payment_method,
    DROP COLUMN payment_account_last5,
    DROP COLUMN paid_at,
    DROP COLUMN payment_amount,
    DROP COLUMN shipping_method_id,
    ALTER COLUMN group_buy_id SET NOT NULL,
    ALTER COLUMN user_id SET NOT NULL,
    ALTER COLUMN shipping_fee SET NOT NULL,
    ALTER COLUMN shipping_fee SET DEFAULT 0,
    ALTER COLUMN created_at SET NOT NULL,
    ADD COLUMN contact_platform text NOT NULL CHECK (contact_platform IN ('line', 'discord', 'plurk', 'other')),
    ADD COLUMN contact_handle text NOT NULL CHECK (length(contact_handle) BETWEEN 1 AND 100),
    ADD COLUMN pickup_type text CHECK (pickup_type IS NULL OR pickup_type IN ('self', 'home', 'store')),
    ADD COLUMN recipient_name text CHECK (recipient_name IS NULL OR length(recipient_name) <= 50),
    ADD COLUMN recipient_phone text CHECK (recipient_phone IS NULL OR length(recipient_phone) <= 50),
    ADD COLUMN address text CHECK (address IS NULL OR length(address) <= 200),
    ADD COLUMN store_brand text CHECK (store_brand IS NULL OR length(store_brand) <= 50),
    ADD COLUMN store_name text CHECK (store_name IS NULL OR length(store_name) <= 50),
    ADD COLUMN pickup_external_url text CHECK (pickup_external_url IS NULL OR length(pickup_external_url) <= 2000),
    ADD COLUMN pickup_external_done_at timestamptz,
    ADD COLUMN notice_agreed_at timestamptz,
    ADD COLUMN updated_at timestamptz NOT NULL DEFAULT now(),
    ADD CONSTRAINT orders_shipping_fee_check CHECK (shipping_fee >= 0),
    ADD CONSTRAINT orders_note_check CHECK (note IS NULL OR length(note) <= 500),
    ADD FOREIGN KEY (group_buy_id) REFERENCES group_buys (id),
    ADD FOREIGN KEY (user_id) REFERENCES users (id),
    ADD UNIQUE (group_buy_id, user_id);
CREATE INDEX orders_user_idx ON orders (user_id);

ALTER TABLE order_items DROP CONSTRAINT fk_orders_items;
ALTER TABLE order_items
    DROP COLUMN product_name,
    DROP COLUMN spec_name,
    DROP COLUMN price,
    ALTER COLUMN order_id SET NOT NULL,
    ALTER COLUMN product_id SET NOT NULL,
    ALTER COLUMN spec_id SET NOT NULL,
    ALTER COLUMN quantity TYPE int,
    ALTER COLUMN quantity SET NOT NULL,
    ALTER COLUMN status TYPE text USING CASE status
        WHEN 2 THEN 'ordered' WHEN 3 THEN 'arrived_overseas' WHEN 4 THEN 'arrived_domestic'
        WHEN 5 THEN 'arrived_domestic' WHEN 6 THEN 'delivered' WHEN 7 THEN 'failed' ELSE 'unordered' END,
    ALTER COLUMN status SET DEFAULT 'unordered',
    ALTER COLUMN status SET NOT NULL,
    ADD COLUMN unit_price bigint CHECK (unit_price IS NULL OR unit_price >= 0),
    ADD COLUMN ordered_at timestamptz NOT NULL,
    ADD CONSTRAINT order_items_quantity_check CHECK (quantity > 0),
    ADD CONSTRAINT order_items_status_check CHECK (status IN ('unordered', 'ordered', 'arrived_overseas',
        'shipped_overseas', 'arrived_domestic', 'delivered', 'failed')),
    ADD FOREIGN KEY (order_id) REFERENCES orders (id) ON DELETE CASCADE,
    ADD FOREIGN KEY (product_id) REFERENCES products (id),
    ADD FOREIGN KEY (spec_id) REFERENCES product_specs (id);
CREATE INDEX order_items_order_idx ON order_items (order_id);
CREATE INDEX order_items_spec_status_idx ON order_items (spec_id, status, ordered_at, id);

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

-- +goose Down
DROP TABLE payments;
TRUNCATE order_items, orders;

DROP INDEX order_items_spec_status_idx;
DROP INDEX order_items_order_idx;
ALTER TABLE order_items
    DROP CONSTRAINT order_items_order_id_fkey,
    DROP CONSTRAINT order_items_product_id_fkey,
    DROP CONSTRAINT order_items_spec_id_fkey,
    DROP CONSTRAINT order_items_quantity_check,
    DROP CONSTRAINT order_items_status_check,
    DROP COLUMN unit_price,
    DROP COLUMN ordered_at,
    ALTER COLUMN status DROP DEFAULT,
    ALTER COLUMN status DROP NOT NULL,
    ALTER COLUMN status TYPE bigint USING CASE status
        WHEN 'ordered' THEN 2 WHEN 'arrived_overseas' THEN 3 WHEN 'shipped_overseas' THEN 3
        WHEN 'arrived_domestic' THEN 4 WHEN 'delivered' THEN 6 WHEN 'failed' THEN 7 ELSE 1 END,
    ALTER COLUMN quantity DROP NOT NULL,
    ALTER COLUMN quantity TYPE bigint,
    ALTER COLUMN spec_id DROP NOT NULL,
    ALTER COLUMN product_id DROP NOT NULL,
    ALTER COLUMN order_id DROP NOT NULL,
    ADD COLUMN product_name text,
    ADD COLUMN spec_name text,
    ADD COLUMN price bigint;
ALTER TABLE order_items ADD CONSTRAINT fk_orders_items FOREIGN KEY (order_id) REFERENCES orders(id);

DROP INDEX orders_user_idx;
ALTER TABLE orders
    DROP CONSTRAINT orders_group_buy_id_user_id_key,
    DROP CONSTRAINT orders_group_buy_id_fkey,
    DROP CONSTRAINT orders_user_id_fkey,
    DROP CONSTRAINT orders_shipping_fee_check,
    DROP CONSTRAINT orders_note_check,
    DROP COLUMN contact_platform,
    DROP COLUMN contact_handle,
    DROP COLUMN pickup_type,
    DROP COLUMN recipient_name,
    DROP COLUMN recipient_phone,
    DROP COLUMN address,
    DROP COLUMN store_brand,
    DROP COLUMN store_name,
    DROP COLUMN pickup_external_url,
    DROP COLUMN pickup_external_done_at,
    DROP COLUMN notice_agreed_at,
    DROP COLUMN updated_at,
    ALTER COLUMN created_at DROP NOT NULL,
    ALTER COLUMN shipping_fee DROP DEFAULT,
    ALTER COLUMN shipping_fee DROP NOT NULL,
    ALTER COLUMN user_id DROP NOT NULL,
    ALTER COLUMN group_buy_id DROP NOT NULL,
    ADD COLUMN total_amount bigint,
    ADD COLUMN payment_status bigint,
    ADD COLUMN contact_info text,
    ADD COLUMN shipping_address text,
    ADD COLUMN payment_method text,
    ADD COLUMN payment_account_last5 text,
    ADD COLUMN paid_at timestamp with time zone,
    ADD COLUMN payment_amount bigint,
    ADD COLUMN shipping_method_id uuid;
