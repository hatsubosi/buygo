-- +goose Up
-- One row per person who ever proposed in a group buy: how to reach them until
-- they have an order, and the row that serializes their proposals (PX-05, PX-06).
CREATE TABLE proposers (
    group_buy_id     uuid NOT NULL REFERENCES group_buys (id) ON DELETE CASCADE,
    user_id          uuid NOT NULL REFERENCES users (id),
    contact_platform text NOT NULL CHECK (contact_platform IN ('line', 'discord', 'plurk', 'other')),
    contact_handle   text NOT NULL CHECK (length(contact_handle) BETWEEN 1 AND 100),
    notice_agreed_at timestamptz,
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL,
    PRIMARY KEY (group_buy_id, user_id)
);
CREATE INDEX proposers_user_idx ON proposers (user_id);

CREATE TABLE proposals (
    id              uuid PRIMARY KEY,
    group_buy_id    uuid NOT NULL REFERENCES group_buys (id) ON DELETE CASCADE,
    user_id         uuid NOT NULL REFERENCES users (id),
    url             text CHECK (length(url) BETWEEN 1 AND 2000),          -- NULL: cleared (PX-37, PX-38)
    name            text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    spec_name       text NOT NULL DEFAULT '' CHECK (length(spec_name) <= 50),
    price_original  numeric(12,2) NOT NULL CHECK (price_original >= 0),
    source_currency text NOT NULL CHECK (source_currency ~ '^[A-Z]{3}$'),
    quantity        integer NOT NULL CHECK (quantity BETWEEN 1 AND 100000),
    note            text CHECK (length(note) <= 500),
    status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'accepted', 'rejected')),
    version         integer NOT NULL DEFAULT 1 CHECK (version >= 1),
    reject_reason   text CHECK (length(reject_reason) <= 200),
    product_id      uuid REFERENCES products (id) ON DELETE SET NULL,
    decided_by      uuid REFERENCES users (id),
    decided_at      timestamptz,
    created_at      timestamptz NOT NULL,
    updated_at      timestamptz NOT NULL,
    CONSTRAINT proposals_decided_check CHECK ((status = 'pending') = (decided_at IS NULL)
        AND (decided_at IS NULL) = (decided_by IS NULL)),
    CONSTRAINT proposals_reason_check CHECK (reject_reason IS NULL OR status = 'rejected'),
    CONSTRAINT proposals_product_check CHECK (product_id IS NULL OR status = 'accepted')
);
CREATE INDEX proposals_group_buy_idx ON proposals (group_buy_id, status, created_at, id);
CREATE INDEX proposals_member_idx ON proposals (user_id, group_buy_id);
CREATE UNIQUE INDEX proposals_product_idx ON proposals (product_id) WHERE product_id IS NOT NULL;

-- +goose Down
-- Going further down stops at 00025 while there are proposed products; what is
-- still pending, and how to reach its proposer, must not be gone by then.
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM proposals) OR EXISTS (SELECT 1 FROM proposers) THEN
        RAISE EXCEPTION 'proposals or proposers still has rows';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE proposals;
DROP TABLE proposers;
