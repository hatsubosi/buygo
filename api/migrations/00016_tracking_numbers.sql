-- +goose Up
-- The tracking numbers of parcels (TN-01 to TN-06). A parcel sent from
-- overseas belongs to the group buy (only group_buy_id is set), one sent
-- domestically to one order (only order_id is set): a row has exactly one
-- owner, so a domestic write never touches a group buy row (A-19). Both go
-- with their owner when it is deleted.
-- Lengths are in characters, as the Go code counts them.
CREATE TABLE tracking_numbers (
    id           uuid PRIMARY KEY,
    group_buy_id uuid REFERENCES group_buys (id) ON DELETE CASCADE,
    order_id     uuid REFERENCES orders (id) ON DELETE CASCADE,
    number       text NOT NULL CHECK (length(number) BETWEEN 1 AND 40),
    note         text NOT NULL DEFAULT '' CHECK (length(note) <= 30),
    created_by   uuid NOT NULL REFERENCES users (id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    CHECK (num_nonnulls(group_buy_id, order_id) = 1)
);
CREATE INDEX tracking_numbers_order_idx ON tracking_numbers (order_id) WHERE order_id IS NOT NULL;
CREATE INDEX tracking_numbers_group_buy_idx ON tracking_numbers (group_buy_id) WHERE group_buy_id IS NOT NULL;

-- +goose Down
DROP TABLE tracking_numbers;
