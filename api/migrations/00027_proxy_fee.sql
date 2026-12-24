-- +goose Up
-- The fee on proposed products (PX-24, PX-25): what the group buy charges, the
-- per-unit fee each spec carries now, and the one pinned on an order line.
ALTER TABLE group_buys
    ADD COLUMN proxy_fee_kind text NOT NULL DEFAULT 'none'
        CONSTRAINT group_buys_proxy_fee_kind_check CHECK (proxy_fee_kind IN ('none', 'fixed', 'percent')),
    ADD COLUMN proxy_fee_amount bigint
        CONSTRAINT group_buys_proxy_fee_amount_check CHECK (proxy_fee_amount BETWEEN 1 AND 1000000000),
    ADD COLUMN proxy_fee_percent numeric(5,2)
        CONSTRAINT group_buys_proxy_fee_percent_check CHECK (proxy_fee_percent > 0 AND proxy_fee_percent <= 100),
    ADD CONSTRAINT group_buys_proxy_fee_check CHECK ((proxy_fee_kind = 'fixed') = (proxy_fee_amount IS NOT NULL)
        AND (proxy_fee_kind = 'percent') = (proxy_fee_percent IS NOT NULL));
ALTER TABLE product_specs
    ADD COLUMN proxy_fee_final bigint NOT NULL DEFAULT 0
        CONSTRAINT product_specs_proxy_fee_final_check CHECK (proxy_fee_final >= 0),
    ADD COLUMN vip_proxy_fee_final bigint
        CONSTRAINT product_specs_vip_proxy_fee_final_check CHECK (vip_proxy_fee_final >= 0);
ALTER TABLE order_items
    ADD COLUMN unit_fee bigint NOT NULL DEFAULT 0
        CONSTRAINT order_items_unit_fee_check CHECK (unit_fee >= 0);

-- +goose Down
-- Dropping the columns would change what members owe.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM order_items WHERE unit_fee <> 0)
        OR EXISTS (SELECT 1 FROM group_buys WHERE proxy_fee_kind <> 'none') THEN
        RAISE EXCEPTION 'proxy fees are in use';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE order_items DROP COLUMN unit_fee;
ALTER TABLE product_specs DROP COLUMN vip_proxy_fee_final, DROP COLUMN proxy_fee_final;
ALTER TABLE group_buys
    DROP CONSTRAINT group_buys_proxy_fee_check,
    DROP COLUMN proxy_fee_percent,
    DROP COLUMN proxy_fee_amount,
    DROP COLUMN proxy_fee_kind;
