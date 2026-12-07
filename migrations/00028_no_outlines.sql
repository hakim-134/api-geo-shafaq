-- +goose Up
-- Places are shown by their faces (decision 0025); the small SVG outlines are no longer drawn.
ALTER TABLE places DROP COLUMN outline_svg;

-- +goose Down
ALTER TABLE places ADD COLUMN outline_svg text;
