-- Work item 2-8: the two template tables take their stage 2 shape from
-- docs/wayfinder/impl/schema.sql, and categories go away.
-- price_templates is renamed to rate_rounding_templates: the rate becomes
-- numeric(12,6), the rounding method text, the source currency gets its
-- CHECK, and updated_at goes. There is no production data yet, so the old
-- rows are deleted instead of converted. spec_templates is new (it replaces
-- the spec names a category used to carry).

-- +goose Up
TRUNCATE price_templates;
ALTER TABLE price_templates RENAME TO rate_rounding_templates;
ALTER TABLE rate_rounding_templates RENAME CONSTRAINT price_templates_pkey TO rate_rounding_templates_pkey;
ALTER TABLE rate_rounding_templates
    DROP COLUMN updated_at,
    ALTER COLUMN name SET NOT NULL,
    ALTER COLUMN source_currency SET NOT NULL,
    ALTER COLUMN exchange_rate TYPE numeric(12,6),
    ALTER COLUMN exchange_rate SET NOT NULL,
    ALTER COLUMN rounding_method TYPE text USING CASE rounding_method WHEN 1 THEN 'floor' WHEN 2 THEN 'ceil' ELSE 'round' END,
    ALTER COLUMN rounding_method SET NOT NULL,
    ALTER COLUMN rounding_digit TYPE int,
    ALTER COLUMN rounding_digit SET NOT NULL,
    ALTER COLUMN created_at SET NOT NULL,
    ALTER COLUMN created_at SET DEFAULT now(),
    ADD CONSTRAINT rate_rounding_templates_name_check CHECK (length(name) BETWEEN 1 AND 50),
    ADD CONSTRAINT rate_rounding_templates_source_currency_check CHECK (source_currency ~ '^[A-Z]{3}$'),
    ADD CONSTRAINT rate_rounding_templates_exchange_rate_check CHECK (exchange_rate > 0),
    ADD CONSTRAINT rate_rounding_templates_rounding_method_check CHECK (rounding_method IN ('floor', 'ceil', 'round')),
    ADD CONSTRAINT rate_rounding_templates_rounding_digit_check CHECK (rounding_digit BETWEEN 0 AND 4);

CREATE TABLE spec_templates (
    id          uuid PRIMARY KEY,
    name        text NOT NULL CHECK (length(name) BETWEEN 1 AND 50),
    spec_names  text[] NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);

DROP TABLE categories;

-- +goose Down
CREATE TABLE categories (
    id uuid NOT NULL,
    name text,
    spec_names text[]
);
ALTER TABLE ONLY categories
    ADD CONSTRAINT categories_pkey PRIMARY KEY (id);

DROP TABLE spec_templates;

TRUNCATE rate_rounding_templates;
ALTER TABLE rate_rounding_templates
    DROP CONSTRAINT rate_rounding_templates_name_check,
    DROP CONSTRAINT rate_rounding_templates_source_currency_check,
    DROP CONSTRAINT rate_rounding_templates_exchange_rate_check,
    DROP CONSTRAINT rate_rounding_templates_rounding_method_check,
    DROP CONSTRAINT rate_rounding_templates_rounding_digit_check,
    ALTER COLUMN name DROP NOT NULL,
    ALTER COLUMN source_currency DROP NOT NULL,
    ALTER COLUMN exchange_rate DROP NOT NULL,
    ALTER COLUMN exchange_rate TYPE numeric,
    ALTER COLUMN rounding_method DROP NOT NULL,
    ALTER COLUMN rounding_method TYPE bigint USING CASE rounding_method WHEN 'floor' THEN 1 WHEN 'ceil' THEN 2 ELSE 3 END,
    ALTER COLUMN rounding_digit DROP NOT NULL,
    ALTER COLUMN rounding_digit TYPE bigint,
    ALTER COLUMN created_at DROP NOT NULL,
    ALTER COLUMN created_at DROP DEFAULT,
    ADD COLUMN updated_at timestamp with time zone;
ALTER TABLE rate_rounding_templates RENAME CONSTRAINT rate_rounding_templates_pkey TO price_templates_pkey;
ALTER TABLE rate_rounding_templates RENAME TO price_templates;
