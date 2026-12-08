-- Work item 4-1: three new tables for order adjustments, group-buy costs and
-- the cost shares that spread a cost over orders. Shape from
-- docs/wayfinder/impl/schema.sql.
-- order_adjustments hold signed amounts on one order (discounts are negative).
-- group_buy_costs are the costs a group buy carries (overseas and international
-- shipping, customs, other); cost_shares say how much of a shared cost each
-- order pays. Nothing existing changes.

-- +goose Up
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

-- +goose Down
DROP TABLE cost_shares;
DROP TABLE group_buy_costs;
DROP TABLE order_adjustments;
