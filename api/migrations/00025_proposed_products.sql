-- +goose Up
ALTER TABLE group_buys
    ADD COLUMN proposals_open boolean NOT NULL DEFAULT false,
    ADD COLUMN proposal_pending_limit integer NOT NULL DEFAULT 20
        CONSTRAINT group_buys_proposal_pending_limit_check CHECK (proposal_pending_limit BETWEEN 1 AND 50);

-- NULL: a product everyone who can read the group buy sees. Otherwise only
-- this member and the people who run the group buy do (PX-18).
ALTER TABLE products ADD COLUMN proposed_by uuid
    CONSTRAINT products_proposed_by_fkey REFERENCES users (id);
CREATE INDEX products_proposed_by_idx ON products (proposed_by) WHERE proposed_by IS NOT NULL;

-- +goose Down
-- Dropping the column would show every private product to everyone.
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM products WHERE proposed_by IS NOT NULL) THEN
        RAISE EXCEPTION 'products still has proposed products; convert or delete them first';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX products_proposed_by_idx;
ALTER TABLE products DROP COLUMN proposed_by;
ALTER TABLE group_buys DROP COLUMN proposal_pending_limit, DROP COLUMN proposals_open;
