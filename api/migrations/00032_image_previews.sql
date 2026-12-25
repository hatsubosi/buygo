-- +goose Up
-- The JPEG copy of an uploaded cover, for link previews. file_id is the uuid in the cover's key. Its type must
-- stay uuid: prune-images reads every text column as a reference to a picture.
CREATE TABLE image_previews (
    file_id    uuid PRIMARY KEY,
    width      integer NOT NULL CHECK (width BETWEEN 1 AND 1200),
    height     integer NOT NULL CHECK (height BETWEEN 1 AND 1200),
    created_at timestamptz NOT NULL
);

-- +goose Down
DROP TABLE image_previews;
