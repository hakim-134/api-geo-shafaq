-- name: ClearWorld :exec
TRUNCATE world_features;

-- name: InsertWorldFeature :exec
INSERT INTO world_features (id, kind, continent, name_uz, name_ru, name_en,
                           capital_uz, capital_ru, capital_en, geom)
VALUES (@id, @kind, @continent, @name_uz, @name_ru, @name_en, @capital_uz, @capital_ru, @capital_en,
        ST_Multi(ST_CollectionExtract(ST_MakeValid(ST_SetSRID(ST_GeomFromGeoJSON(@geojson::text), 4326)), 3)));

-- name: WorldCountries :many
SELECT id, continent, name_uz, name_ru, name_en, capital_uz, capital_ru, capital_en
FROM world_features WHERE kind = 'q'
ORDER BY ST_Area(geom::geography) DESC, id;

-- name: WorldCountryFrame :one
SELECT continent FROM world_features WHERE kind = 'q' AND id = @id;

-- name: WorldDrawing :many
-- The measured s6_frames.py frame. Clip in lon/lat before projecting (wrap the
-- Pacific first). Neighbours reach beyond the countries' box to fill its margin.
WITH bounds AS (
    SELECT @west::float8 AS w, @south::float8 AS s, @east::float8 AS e, @north::float8 AS n,
           @wrap::boolean AS wrap, @area::text AS area
), boxes AS (
    SELECT ST_MakeEnvelope(w, s, e, n, 4326) AS own,
           ST_MakeEnvelope(CASE WHEN wrap THEN w-40 ELSE greatest(w-40, -180) END, greatest(s-20, -85),
                           CASE WHEN wrap THEN e+40 ELSE least(e+40, 180) END, least(n+20, 85), 4326) AS wider
    FROM bounds
), continents AS (
    SELECT unnest(@continents::text[]) AS slug, unnest(@cwest::float8[]) AS w, unnest(@csouth::float8[]) AS s,
           unnest(@ceast::float8[]) AS e, unnest(@cnorth::float8[]) AS n
), dumped AS (
    SELECT w.id, w.kind, w.continent, w.name_uz, w.name_ru, w.name_en, (ST_Dump(w.geom)).geom::geometry AS g
    FROM world_features w
    WHERE w.id <> 'aq'
), pieces AS (
    SELECT d.*, rank() OVER (PARTITION BY d.id ORDER BY ST_Area(d.g) DESC, ST_XMin(d.g), ST_YMin(d.g)) AS rk
    FROM dumped d
), sorted AS (
    -- The world: a country's tile keeps its largest piece whole (Russia's mainland stays in
    -- Europe), the pieces within about 200 km (2°) of it (Sakhalin) and the pieces that touch its
    -- continent's own frame; its far pieces (French Guiana, Réunion, the Canaries, Svalbard …)
    -- are plain land, so a tap there never opens the wrong continent. The continents' own
    -- drawings keep every piece.
    SELECT p.*, p.kind = 'q' AND b.area = 'dunyo' AND p.rk > 1 AND NOT EXISTS (
               SELECT 1 FROM continents c
               WHERE c.slug = p.continent AND ST_Intersects(
                   CASE WHEN c.e > 180 THEN ST_WrapX(p.g, -30, 360) ELSE p.g END,
                   ST_MakeEnvelope(c.w, c.s, c.e, c.n, 4326))) AND NOT EXISTS (
               SELECT 1 FROM pieces m
               WHERE m.id = p.id AND m.rk = 1 AND ST_DWithin(ST_Simplify(m.g, 0.1), p.g, 2)) AS far
    FROM pieces p CROSS JOIN bounds b
), source AS (
    SELECT CASE WHEN far THEN id || '-far' ELSE id END AS id,
           CASE WHEN far THEN 'land' ELSE kind END AS kind,
           CASE WHEN far THEN '' ELSE continent END AS continent,
           name_uz, name_ru, name_en, ST_Multi(ST_Collect(g)) AS geom
    FROM sorted GROUP BY 1, 2, 3, 4, 5, 6
), features AS (
    SELECT w.id, w.continent, w.name_uz, w.name_ru, w.name_en,
           w.kind = 'q' AND (b.area = 'dunyo' OR w.continent = b.area) AS asked,
           CASE WHEN b.wrap THEN ST_WrapX(w.geom, -30, 360) ELSE w.geom END AS g
    FROM source w CROSS JOIN bounds b
), clip AS (
    -- A country is drawn as far as the wider box, so a country cut by its continent's frame
    -- (Russia, at 50° E on Europe's map) runs on off the map instead of ending in a straight
    -- line; its part inside the frame alone sets the frame and its label.
    SELECT f.*, ST_CollectionExtract(ST_Intersection(f.g, boxes.wider), 3) AS clipped,
           CASE WHEN f.asked THEN ST_CollectionExtract(ST_Intersection(f.g, boxes.own), 3) END AS own_clipped
    FROM features f CROSS JOIN boxes
), projected AS (
    SELECT c.id, c.continent, c.name_uz, c.name_ru, c.name_en, c.asked,
           ST_CollectionExtract(ST_MakeValid(ST_Transform(c.clipped, @projection::text)), 3) AS g,
           ST_CollectionExtract(ST_MakeValid(ST_Transform(c.own_clipped, @projection::text)), 3) AS g_own
    FROM clip c WHERE NOT ST_IsEmpty(c.clipped)
), extent AS (
    SELECT ST_Extent(g_own)::geometry AS e FROM projected WHERE asked
), frame AS (
    SELECT ST_Expand(e, 0.03 * greatest(ST_XMax(e)-ST_XMin(e), ST_YMax(e)-ST_YMin(e))) AS e FROM extent
), unit AS (
    SELECT e, ST_XMin(e) AS x0, ST_YMax(e) AS y1, ST_XMax(e)-ST_XMin(e) AS w, ST_YMax(e)-ST_YMin(e) AS h,
           greatest(ST_XMax(e)-ST_XMin(e), ST_YMax(e)-ST_YMin(e))/1000 AS u FROM frame
), raw AS (
    SELECT p.id, p.continent, p.name_uz, p.name_ru, p.name_en, p.asked, p.g_own,
           CASE WHEN p.asked THEN p.g ELSE ST_CollectionExtract(ST_Intersection(p.g, unit.e), 3) END AS g
    FROM projected p CROSS JOIN unit
), parts AS (
    SELECT r.id, d.geom::geometry AS geom, rank() OVER (PARTITION BY r.id ORDER BY ST_Area(d.geom) DESC) AS rk
    FROM raw r CROSS JOIN LATERAL ST_Dump(r.g) d
    WHERE NOT ST_IsEmpty(r.g)
), kept AS (
    SELECT p.id, ST_Multi(ST_Collect(p.geom)) AS g FROM parts p CROSS JOIN unit
    WHERE p.rk = 1 OR ST_Area(p.geom) >= 2 * unit.u * unit.u GROUP BY p.id
), members AS (
    SELECT r.*, k.g AS kept, r.asked AND b.area = 'dunyo' AS dissolve
    FROM raw r JOIN kept k ON k.id = r.id CROSS JOIN bounds b
), grouped AS (
    SELECT CASE WHEN m.asked THEN 'country-' || m.id ELSE m.id END AS slug,
           m.asked, m.name_uz, m.name_ru, m.name_en, m.kept AS g, coalesce(m.g_own, m.g) AS original
    FROM members m WHERE NOT m.dissolve
    UNION ALL
    -- The world has one shape per continent, including its offshore islands.
    -- Its translated name is supplied by the frame table in places.WorldFrames.
    SELECT m.continent, true, '', '', '', ST_Union(m.kept), ST_Union(coalesce(m.g_own, m.g))
    FROM members m WHERE m.dissolve GROUP BY m.continent
), kids AS (
    SELECT g.*, ST_CoverageSimplify(g.g, unit.u * @tolerance::float8) OVER () AS simplified
    FROM grouped g CROSS JOIN unit
), drawing AS MATERIALIZED (
    SELECT k.slug, k.asked, k.name_uz, k.name_ru, k.name_en,
           CASE WHEN NOT k.asked AND ST_IsEmpty(k.simplified) THEN k.g ELSE k.simplified END AS path_geom,
           CASE WHEN k.asked THEN (ST_MaximumInscribedCircle(k.original)).center END AS label
    FROM kids k
)
SELECT d.slug::text AS slug, d.asked::boolean AS asked,
       d.name_uz::text AS name_uz, d.name_ru::text AS name_ru, d.name_en::text AS name_en,
       coalesce(ST_AsSVG(ST_ForcePolygonCW(ST_Scale(ST_Translate(d.path_geom, -f.x0, -f.y1), 1/f.u, 1/f.u)), 0, 1), '')::text AS path,
       coalesce((ST_X(d.label)-f.x0)/f.u, 0)::float8 AS lx, coalesce((f.y1-ST_Y(d.label))/f.u, 0)::float8 AS ly,
       (f.w/f.u)::float8 AS width, (f.h/f.u)::float8 AS height
FROM drawing d CROSS JOIN unit f
ORDER BY d.slug;
