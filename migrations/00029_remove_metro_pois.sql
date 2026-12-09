-- +goose Up
DELETE FROM pois WHERE kind = 'metro';

-- +goose Down
-- Run the previous version's v0 importer to restore its metro seed rows.
SELECT 1;
