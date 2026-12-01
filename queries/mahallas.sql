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
-- KADASTR: decision 0023. Skip the parent drawing entirely for districts without mahallas.
SELECT parent.slug, p.kind, p.name_uz, p.name_ru, p.name_en
FROM places p JOIN places parent ON parent.id = p.parent_id
WHERE p.slug = @district AND EXISTS (SELECT 1 FROM mahallas m WHERE m.district_id = p.id);

-- name: MahallaShapes :many
-- KADASTR: decision 0023. The district's bounds come from PlaceMapShapes in projected metres.
WITH raw AS (
    SELECT m.id, m.ref, m.name_uz, m.name_ru, m.area_km2, ST_Transform(m.geom, 3857) AS g
    FROM mahallas m JOIN places p ON p.id = m.district_id WHERE p.slug = @district
), box AS (
    SELECT least(@xmin::float8, ST_XMin(e)) AS x0, greatest(@xmax::float8, ST_XMax(e)) AS x1,
           least(@ymin::float8, ST_YMin(e)) AS y0, greatest(@ymax::float8, ST_YMax(e)) AS y1
    FROM (SELECT ST_Extent(g) AS e FROM raw) ext
), frame AS (
    SELECT x0, y1, x1-x0 AS w, y1-y0 AS h, greatest(x1-x0, y1-y0)/1000 AS u FROM box
), shapes AS (
    SELECT raw.id, ST_CoverageSimplify(raw.g, f.u) OVER () AS g
    FROM raw CROSS JOIN frame f WHERE @coverage::boolean
    UNION ALL
    SELECT raw.id, ST_SimplifyPreserveTopology(raw.g, f.u) AS g
    FROM raw CROSS JOIN frame f WHERE NOT @coverage::boolean
)
SELECT r.ref, r.name_uz, r.name_ru,
       ST_AsSVG(ST_ForcePolygonCW(ST_Scale(ST_Translate(s.g, -f.x0, -f.y1), 1/f.u, 1/f.u)), 0, 1)::text AS d,
       ((ST_X(m.c)-f.x0)/f.u)::float8 AS lx, ((f.y1-ST_Y(m.c))/f.u)::float8 AS ly,
       f.x0::float8 AS x0, f.y1::float8 AS y1, f.w::float8 AS w, f.h::float8 AS h,
       (f.w/f.u)::float8 AS width, (f.h/f.u)::float8 AS height
FROM shapes s JOIN raw r ON r.id = s.id CROSS JOIN frame f
CROSS JOIN LATERAL (SELECT (ST_MaximumInscribedCircle(s.g)).center AS c) m
ORDER BY r.area_km2 DESC, r.ref;
