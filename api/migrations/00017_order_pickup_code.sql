-- +goose Up
-- The pickup code of an order (QR-03): the random string behind its pickup
-- QR. New orders get theirs from the program; the orders that exist here get
-- 64 hexadecimal characters from two random uuids.
ALTER TABLE orders ADD COLUMN pickup_code text;
UPDATE orders SET pickup_code = replace(gen_random_uuid()::text || gen_random_uuid()::text, '-', '');
ALTER TABLE orders
    ALTER COLUMN pickup_code SET NOT NULL,
    ADD CONSTRAINT orders_pickup_code_key UNIQUE (pickup_code),
    ADD CONSTRAINT orders_pickup_code_check CHECK (length(pickup_code) >= 22);

-- +goose Down
ALTER TABLE orders DROP COLUMN pickup_code;
