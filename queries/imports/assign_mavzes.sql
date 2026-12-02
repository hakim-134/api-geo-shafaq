-- KADASTR: decision 0031. Only recognized address points vote.
WITH votes AS (
    SELECT m.source, m.ref, m.district_id, a.key, count(*) AS n
    FROM mahallas m JOIN pg_temp.mavze_points a ON ST_Contains(m.geom, a.geom)
    GROUP BY m.source, m.ref, m.district_id, a.key
), totals AS (
    SELECT votes.*, sum(n) OVER (PARTITION BY source, ref) AS total FROM votes
), winners AS (
    SELECT * FROM totals WHERE n >= 6 AND 5*n >= 3*total
), districts AS (
    SELECT DISTINCT ON (key) key, district_id FROM winners
    GROUP BY key, district_id ORDER BY key, count(*) DESC, district_id
), names AS (
    SELECT DISTINCT ON (key) key, name_uz, name_ru, name_en FROM pg_temp.mavze_points
    ORDER BY key, name_uz, name_ru, name_en
), inserted AS (
    INSERT INTO mavzes (key, district_id, name_uz, name_ru, name_en)
    SELECT key, district_id, name_uz, name_ru, name_en FROM districts JOIN names USING (key)
    RETURNING key
), links AS (
    INSERT INTO mavze_mahallas (mavze_key, source, ref)
    SELECT key, source, ref FROM winners JOIN inserted USING (key)
    RETURNING ref
)
SELECT (SELECT count(*) FROM inserted), (SELECT count(*) FROM links)
