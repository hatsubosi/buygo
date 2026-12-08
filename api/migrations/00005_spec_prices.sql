-- Stage 2 screen difference 15 (developer decision 2026-12-08, PR-13): a
-- named spec may have its own original price, and every spec carries the
-- TWD price an order pays for it. Existing specs inherit their product's
-- price, so price_final starts as the product's.

-- +goose Up
ALTER TABLE product_specs
    ADD COLUMN price_original numeric(12,2) CHECK (price_original IS NULL OR price_original >= 0),
    ADD COLUMN price_final bigint CHECK (price_final >= 0),
    ADD CONSTRAINT product_specs_default_price_check CHECK (NOT (is_default AND price_original IS NOT NULL));
UPDATE product_specs s SET price_final = p.price_final FROM products p WHERE p.id = s.product_id;
ALTER TABLE product_specs ALTER COLUMN price_final SET NOT NULL;

-- +goose Down
ALTER TABLE product_specs
    DROP CONSTRAINT product_specs_default_price_check,
    DROP COLUMN price_final,
    DROP COLUMN price_original;
