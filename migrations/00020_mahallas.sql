-- KADASTR: district mahallas for learning and faces (decision 0023).
-- +goose Up
CREATE TABLE mahallas (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    source text NOT NULL CHECK (source IN ('soato', 'osm')),
    ref text NOT NULL,
    district_id bigint NOT NULL REFERENCES places(id),
    name_uz text NOT NULL,
    name_ru text NOT NULL DEFAULT '',
    geom geometry(MultiPolygon,4326) NOT NULL,
    area_km2 double precision NOT NULL,
    UNIQUE (source, ref)
);
CREATE INDEX mahallas_district_idx ON mahallas (district_id);

-- +goose Down
DROP TABLE mahallas;
