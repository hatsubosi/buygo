-- Work item 7-2c: the time zone an event takes place in (EV-06), an IANA name.
-- Events that exist today were all entered as Taipei time. The service checks
-- that the name is a real zone; the table only keeps it from being empty.

-- +goose Up
ALTER TABLE events
    ADD COLUMN time_zone text NOT NULL DEFAULT 'Asia/Taipei' CHECK (time_zone <> '');

-- +goose Down
ALTER TABLE events
    DROP COLUMN time_zone;
