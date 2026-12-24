-- +goose Up
-- A bundle product is bought whole and split into its specs (BD-01).
-- bundle_opening NULL: an ordinary product.
ALTER TABLE products
    ADD COLUMN bundle_opening text CHECK (bundle_opening IN ('managers', 'members')),
    ADD COLUMN bundle_max     integer CHECK (bundle_max BETWEEN 1 AND 100),
    ADD CONSTRAINT products_bundle_check CHECK ((bundle_opening IS NULL) = (bundle_max IS NULL)),
    ADD CONSTRAINT products_bundle_listed CHECK (bundle_opening IS NULL OR proposed_by IS NULL);

-- How many of the spec one bundle holds; NULL outside a bundle product.
ALTER TABLE product_specs
    ADD COLUMN bundle_quantity integer CHECK (bundle_quantity BETWEEN 1 AND 1000),
    ADD CONSTRAINT product_specs_bundle_check CHECK (bundle_quantity IS NULL
        OR (NOT is_default AND price_original IS NOT NULL AND max_quantity IS NULL));

-- +goose Down
-- Without the columns a bundle would read as an ordinary product anyone can
-- order by the piece, so this refuses while one exists.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM products WHERE bundle_opening IS NOT NULL) THEN
        RAISE EXCEPTION 'bundle products exist; delete them before going down';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE product_specs DROP CONSTRAINT product_specs_bundle_check, DROP COLUMN bundle_quantity;
ALTER TABLE products DROP CONSTRAINT products_bundle_listed, DROP CONSTRAINT products_bundle_check,
    DROP COLUMN bundle_max, DROP COLUMN bundle_opening;
