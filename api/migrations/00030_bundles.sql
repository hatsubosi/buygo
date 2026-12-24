-- +goose Up
-- One opened bundle (BD-09 to BD-14). It points at the product and not at the
-- group buy: a foreign key is a lock, and this is written under order locks.
-- No ON DELETE CASCADE: a product with a bundle, failed or not, stays (BD-06).
CREATE TABLE bundles (
    id          uuid PRIMARY KEY,
    product_id  uuid NOT NULL REFERENCES products (id),
    number      integer NOT NULL CHECK (number > 0),
    owner_id    uuid NOT NULL REFERENCES users (id),
    self_opened boolean NOT NULL,
    created_at  timestamptz NOT NULL,
    settled_at  timestamptz,
    ordered_at  timestamptz,
    failed_at   timestamptz,
    UNIQUE (product_id, number),
    UNIQUE (id, product_id),
    CHECK (ordered_at IS NULL OR settled_at IS NOT NULL)
);
CREATE INDEX bundles_unsettled ON bundles (product_id) WHERE settled_at IS NULL AND failed_at IS NULL;
CREATE INDEX bundles_owner ON bundles (owner_id);

ALTER TABLE order_items
    ADD COLUMN bundle_id       uuid,
    ADD COLUMN bundle_fallback boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT order_items_bundle_fkey FOREIGN KEY (bundle_id, product_id) REFERENCES bundles (id, product_id),
    ADD CONSTRAINT order_items_fallback_check CHECK (NOT bundle_fallback OR bundle_id IS NOT NULL);
CREATE INDEX order_items_bundle ON order_items (bundle_id) WHERE bundle_id IS NOT NULL;

-- +goose Down
-- Who holds which piece, and what fell to an owner, would be lost.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM bundles) THEN
        RAISE EXCEPTION 'opened bundles exist; this migration cannot go down';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX order_items_bundle;
ALTER TABLE order_items DROP CONSTRAINT order_items_fallback_check, DROP CONSTRAINT order_items_bundle_fkey,
    DROP COLUMN bundle_fallback, DROP COLUMN bundle_id;
DROP TABLE bundles;
