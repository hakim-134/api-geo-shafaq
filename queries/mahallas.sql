-- name: DeleteMahallaSource :exec
-- KADASTR: decision 0023. Replace just the imported source.
DELETE FROM mahallas WHERE source = @source;

-- name: InsertMahalla :execrows
-- KADASTR: decision 0023. A missing district or empty polygon inserts zero rows and aborts the import.
INSERT INTO mahallas (source, ref, district_id, name_uz, name_ru, geom, area_km2)
SELECT @source, @ref, p.id, @name_uz, @name_ru, shape.g, @area_km2
FROM places p CROSS JOIN (
    SELECT ST_Multi(ST_CollectionExtract(ST_MakeValid(ST_GeomFromGeoJSON(@geometry::text)), 3)) AS g
) shape
WHERE p.slug = @district AND p.kind = 'district' AND NOT ST_IsEmpty(shape.g);

-- name: MahallaDistrict :one
-- KADASTR: decision 0023. The district drawing containing this face.
SELECT p.slug FROM mahallas m JOIN places p ON p.id = m.district_id WHERE m.ref = @ref;

-- name: MahallaParent :one
-- KADASTR: skip the parent drawing if the requested layer is absent.
SELECT parent.slug, p.kind, p.name_uz, p.name_ru, p.name_en
FROM places p JOIN places parent ON parent.id = p.parent_id
WHERE p.slug = @district AND CASE WHEN @mavzes::boolean
    THEN EXISTS (SELECT 1 FROM mavze_groups v WHERE v.district_id = p.id)
    ELSE EXISTS (SELECT 1 FROM mahallas m WHERE m.district_id = p.id) END;

-- name: MahallaShapes :many
-- KADASTR: decisions 0023 and 0031. Include out-of-district members of this
-- district's mavzes, but always frame the drawing using its own mahallas.
WITH raw AS (
    SELECT m.ref, m.name_uz, m.name_ru, m.area_km2, ST_Transform(m.geom, 3857) AS g,
           p.slug AS district_slug, v.key, v.name_uz AS mavze_uz, v.name_ru AS mavze_ru,
           v.name_en AS mavze_en, vp.slug AS mavze_district
    FROM mahallas m JOIN places p ON p.id = m.district_id
    LEFT JOIN mavze_mahallas l USING (source, ref)
    LEFT JOIN mavzes v ON v.key = l.mavze_key
    LEFT JOIN places vp ON vp.id = v.district_id
    WHERE p.slug = @district OR (@mavzes::boolean AND vp.slug = @district)
), box AS (
    SELECT least(@xmin::float8, ST_XMin(e)) AS x0, greatest(@xmax::float8, ST_XMax(e)) AS x1,
           least(@ymin::float8, ST_YMin(e)) AS y0, greatest(@ymax::float8, ST_YMax(e)) AS y1
    FROM (SELECT ST_Extent(g) AS e FROM raw WHERE district_slug = @district) ext
), frame AS (
    SELECT x0, y1, x1-x0 AS w, y1-y0 AS h, greatest(x1-x0, y1-y0)/1000 AS u FROM box
), joined AS (
    -- Close seams up to about six projected metres wide before simplification.
    SELECT r.key, ST_Buffer(ST_Buffer(ST_Union(r.g), 3, 'join=mitre'), -3, 'join=mitre') AS g
    FROM raw r WHERE @mavzes::boolean AND r.mavze_district = @district GROUP BY r.key
), shells AS (
    SELECT j.key, ST_MakePolygon(ST_ExteriorRing(part.geom)) AS g,
           row_number() OVER (PARTITION BY j.key ORDER BY ST_Area(part.geom) DESC, part.path) AS size_rank
    FROM joined j CROSS JOIN LATERAL ST_Dump(j.g) part
), items AS (
    SELECT false AS is_mavze, r.ref AS key, r.name_uz, r.name_ru, r.name_uz AS name_en, r.area_km2, r.g,
           coalesce(r.mavze_uz, '') AS hint_uz, coalesce(r.mavze_ru, '') AS hint_ru,
           coalesce(r.mavze_en, '') AS hint_en, ARRAY[]::text[] AS members_uz, ARRAY[]::text[] AS members_ru
    FROM raw r WHERE r.district_slug = @district AND (NOT @mavzes::boolean OR r.key IS NULL)
    UNION ALL
    SELECT true, v.key, v.name_uz, v.name_ru, v.name_en, v.area_km2, grouped.g,
           '', '', '', v.members_uz, v.members_ru
    FROM (
        -- Keep visible islands and always keep the largest component.
        SELECT sh.key, ST_Union(sh.g) AS g FROM shells sh CROSS JOIN frame f
        WHERE sh.size_rank = 1 OR ST_Area(sh.g) >= f.u*f.u GROUP BY sh.key
    ) grouped JOIN mavze_groups v USING (key)
), borders AS (
    -- Closing and filling can encroach on neighbours. Node all final outlines
    -- together, then give each bounded face to exactly one covering item.
    SELECT ST_Union(ST_Boundary(i.g)) AS g FROM items i WHERE @mavzes::boolean
), cells AS (
    SELECT part.geom::geometry AS g, ST_PointOnSurface(part.geom) AS pt FROM borders b
    CROSS JOIN LATERAL ST_Dump(ST_Polygonize(ARRAY[b.g])) part
    WHERE b.g IS NOT NULL
), coverage AS (
    SELECT owner.is_mavze, owner.key, ST_Union(c.g) AS g
    FROM cells c CROSS JOIN LATERAL (
        SELECT i.is_mavze, i.key FROM items i WHERE ST_Covers(i.g, c.pt)
        ORDER BY i.is_mavze, i.area_km2 DESC, i.key LIMIT 1
    ) owner GROUP BY owner.is_mavze, owner.key
    UNION ALL
    SELECT i.is_mavze, i.key, i.g FROM items i WHERE NOT @mavzes::boolean
), shapes AS (
    SELECT c.is_mavze, c.key, ST_CoverageSimplify(c.g, f.u) OVER () AS g
    FROM coverage c CROSS JOIN frame f WHERE @coverage::boolean
    UNION ALL
    SELECT c.is_mavze, c.key, CASE WHEN @mavzes::boolean THEN c.g ELSE ST_SimplifyPreserveTopology(c.g, f.u) END
    FROM coverage c CROSS JOIN frame f WHERE NOT @coverage::boolean
)
SELECT s.is_mavze::boolean AS is_mavze, s.key::text AS ref, s.name_uz::text AS name_uz, s.name_ru::text AS name_ru, s.name_en::text AS name_en,
       s.hint_uz::text AS hint_uz, s.hint_ru::text AS hint_ru, s.hint_en::text AS hint_en,
       s.members_uz::text[] AS members_uz, s.members_ru::text[] AS members_ru,
       ST_AsSVG(ST_ForcePolygonCW(ST_Scale(ST_Translate(shape.g, -f.x0, -f.y1), 1/f.u, 1/f.u)), 0, 1)::text AS d,
       ((ST_X(m.c)-f.x0)/f.u)::float8 AS lx, ((f.y1-ST_Y(m.c))/f.u)::float8 AS ly,
       f.x0::float8 AS x0, f.y1::float8 AS y1, f.w::float8 AS w, f.h::float8 AS h,
       (f.w/f.u)::float8 AS width, (f.h/f.u)::float8 AS height
FROM items s JOIN shapes shape USING (is_mavze, key) CROSS JOIN frame f
-- Use each mahalla's source polygon so its label stays fixed across drawings.
CROSS JOIN LATERAL (SELECT (ST_MaximumInscribedCircle(CASE WHEN s.is_mavze THEN shape.g ELSE s.g END)).center AS c) m
ORDER BY s.is_mavze DESC, s.area_km2 DESC, s.key;

-- name: DeleteMavzes :exec
-- KADASTR: decision 0031. The import replaces every mavze; their links go with them.
DELETE FROM mavzes;

-- name: MahallaNames :many
-- KADASTR: decision 0031. What a row of mavzes.tsv names: a district's mahalla.
SELECT p.slug AS district, m.name_uz, m.source, m.ref, m.district_id
FROM mahallas m JOIN places p ON p.id = m.district_id
ORDER BY p.slug, m.name_uz, m.ref;

-- name: InsertMavze :exec
-- KADASTR: decision 0031.
INSERT INTO mavzes (key, district_id, name_uz, name_ru, name_en, kind)
VALUES (@key, @district_id, @name_uz, @name_ru, @name_en, @kind);

-- name: InsertMavzeMahalla :exec
-- KADASTR: decision 0031.
INSERT INTO mavze_mahallas (mavze_key, source, ref) VALUES (@mavze_key, @source, @ref);

-- name: MavzeDistrict :one
-- KADASTR: a mavze face uses the drawing of its majority district.
SELECT p.slug FROM mavzes v JOIN places p ON p.id = v.district_id WHERE v.key = @key;
