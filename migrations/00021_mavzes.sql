-- KADASTR: decision 0031. Address names group whole mahallas for learning.
-- +goose Up
CREATE TABLE mavzes (
    key text PRIMARY KEY,
    district_id bigint NOT NULL REFERENCES places(id),
    name_uz text NOT NULL,
    name_ru text NOT NULL,
    name_en text NOT NULL
);

-- Deliberately independent of the replaceable mahalla rows. A reimport
-- deletes a source before reinserting it with new identity values.
CREATE TABLE mavze_mahallas (
    source text NOT NULL,
    ref text NOT NULL,
    mavze_key text NOT NULL REFERENCES mavzes(key) ON DELETE CASCADE,
    PRIMARY KEY (source, ref)
);

-- The drawing and quiz share names, hint order and the area used for sorting.
CREATE VIEW mavze_groups AS
SELECT v.key, v.district_id, v.name_uz, v.name_ru, v.name_en,
       sum(m.area_km2) AS area_km2,
       array_agg(m.name_uz ORDER BY m.area_km2 DESC, m.ref, m.source) AS members_uz,
       array_agg(coalesce(nullif(m.name_ru, ''), m.name_uz) ORDER BY m.area_km2 DESC, m.ref, m.source) AS members_ru
FROM mavzes v JOIN mavze_mahallas l ON l.mavze_key = v.key
JOIN mahallas m ON (m.source, m.ref) = (l.source, l.ref)
GROUP BY v.key;

-- +goose Down
DROP VIEW mavze_groups;
DROP TABLE mavze_mahallas;
DROP TABLE mavzes;
