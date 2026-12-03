-- +goose Up
CREATE TABLE world_features (
    id text PRIMARY KEY,
    kind text NOT NULL CHECK (kind IN ('q', 'land')),
    continent text NOT NULL,
    name_uz text NOT NULL,
    name_ru text NOT NULL,
    name_en text NOT NULL,
    capital_uz text NOT NULL,
    capital_ru text NOT NULL,
    capital_en text NOT NULL,
    geom geometry(MultiPolygon,4326) NOT NULL,
    CHECK ((kind = 'q') = (continent <> ''))
);

-- +goose Down
DROP TABLE world_features;
