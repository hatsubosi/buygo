-- +goose Up
-- VIP exchange rate (VP-01): a second quoted rate, the members it applies to
-- and the VIP price stored beside every price_final. Every existing row stays
-- NULL: no VIP rate, no VIP price.
ALTER TABLE group_buys
    ADD COLUMN vip_exchange_rate numeric(12,6),
    ADD CONSTRAINT group_buys_vip_exchange_rate_check CHECK (vip_exchange_rate > 0);
ALTER TABLE products
    ADD COLUMN vip_price_final bigint,
    ADD CONSTRAINT products_vip_price_final_check CHECK (vip_price_final >= 0);
ALTER TABLE product_specs
    ADD COLUMN vip_price_final bigint,
    ADD CONSTRAINT product_specs_vip_price_final_check CHECK (vip_price_final >= 0);

-- Written only while the group buy row is held FOR UPDATE (VP-07).
CREATE TABLE group_buy_vips (
    group_buy_id uuid NOT NULL REFERENCES group_buys (id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (group_buy_id, user_id)
);
CREATE INDEX group_buy_vips_user_idx ON group_buy_vips (user_id);

-- A creator's own list of people to make VIPs (VP-10).
CREATE TABLE favorite_vips (
    owner_id   uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (owner_id, user_id),
    CHECK (owner_id <> user_id)
);

-- +goose Down
-- Lines already saved keep their unit price; the list and the rate are gone,
-- so a whole-order VIP's payable goes back to the normal rate.
DROP TABLE favorite_vips;
DROP TABLE group_buy_vips;
ALTER TABLE product_specs DROP COLUMN vip_price_final;
ALTER TABLE products DROP COLUMN vip_price_final;
ALTER TABLE group_buys DROP COLUMN vip_exchange_rate;
