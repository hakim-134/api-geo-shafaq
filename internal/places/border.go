// KADASTR: Under decision 0023 the cadastre's mahallas correct the old OSM line between two Tashkent districts.
// Remove this file and its KADASTR: callers, then run places and tag to restore the OSM line.
package places

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

const (
	mirzoUlugbek = "mirzo-ulugbek-tumani"
	yashnobod    = "yashnobod-tumani"
)

// RedrawBorder updates both districts and their outlines in a single transaction.
func RedrawBorder(ctx context.Context, pool *pgxpool.Pool, mahallasPath string) error {
	if mahallasPath == "" {
		return fmt.Errorf("border: supply a mahallas file with -mahallas or KADASTR_MAHALLAS")
	}
	data, err := os.ReadFile(mahallasPath)
	if err != nil {
		return fmt.Errorf("border: read mahallas: %w", err)
	}
	type district struct {
		ID            int64
		Slug, GeoJSON string
		Before, After float64
	}
	var districts []district
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, redrawBorderSQL, data, mirzoUlugbek, yashnobod, simplifyFor("district"))
		if err != nil {
			return err
		}
		districts, err = pgx.CollectRows(rows, pgx.RowToStructByPos[district])
		if err != nil {
			return err
		}
		if len(districts) != 2 {
			return fmt.Errorf("redraw requires both district rows, their mahallas and two nonempty results")
		}

		q := store.New(tx)
		for _, d := range districts {
			svg, err := OutlineSVG(d.GeoJSON)
			if err != nil {
				return fmt.Errorf("outline of %s: %w", d.Slug, err)
			}
			if err := q.SetPlaceOutline(ctx, store.SetPlaceOutlineParams{ID: d.ID, OutlineSvg: svg}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("border: %w", err)
	}
	for _, d := range districts {
		slog.Info("border", "district", d.Slug, "before_km2", d.Before, "after_km2", d.After)
	}
	return nil
}

const redrawBorderSQL = `
WITH original AS (
    SELECT id, slug, geom FROM places
    WHERE kind = 'district' AND slug IN ($2, $3)
    ORDER BY id FOR UPDATE
), mahallas AS (
    SELECT f->'properties'->>'district_slug' AS slug,
           ST_Union(ST_CollectionExtract(ST_MakeValid(ST_GeomFromGeoJSON(f->'geometry')), 3)) AS geom
    FROM jsonb_array_elements($1::jsonb->'features') AS f
    WHERE f->'properties'->>'district_slug' IN ($2, $3)
    GROUP BY 1
), pair AS (
    SELECT ST_Union(mu.geom, y.geom) AS whole,
           ST_Union(ST_Difference(mu.geom, my.geom), mmu.geom) AS claimed
    FROM original mu JOIN mahallas mmu ON mmu.slug = mu.slug,
         original y JOIN mahallas my ON my.slug = y.slug
    WHERE mu.slug = $2 AND y.slug = $3
), clipped AS (
    SELECT whole, ST_CollectionExtract(ST_Intersection(whole, claimed), 3) AS mu FROM pair
), districts AS (
    SELECT true AS is_mu, mu AS geom FROM clipped
    UNION ALL
    SELECT false, ST_CollectionExtract(ST_Difference(whole, mu), 3) FROM clipped
), pieces AS (
    -- Decide both transfers before merging, so a sliver changes hands only once.
    SELECT CASE WHEN ST_Area(p.geom::geography) < 50000 THEN NOT is_mu ELSE is_mu END AS to_mu,
           p.geom
    FROM districts CROSS JOIN LATERAL ST_Dump(districts.geom) AS p
), cleaned AS (
    SELECT CASE WHEN to_mu THEN $2 ELSE $3 END AS slug,
           ST_Multi(ST_CollectionExtract(ST_MakeValid(ST_Union(geom)), 3)) AS geom
    FROM pieces GROUP BY to_mu
)
UPDATE places p
SET geom = c.geom,
    geom_simple = ST_Multi(ST_CollectionExtract(ST_MakeValid(ST_SimplifyPreserveTopology(c.geom, $4::float8)), 3)),
    size_km = ST_DistanceSphere(ST_SetSRID(ST_MakePoint(ST_XMin(c.geom), ST_YMin(c.geom)), 4326),
                                ST_SetSRID(ST_MakePoint(ST_XMax(c.geom), ST_YMax(c.geom)), 4326)) / 1000
FROM cleaned c JOIN original ON original.slug = c.slug
WHERE p.id = original.id AND NOT ST_IsEmpty(c.geom)
RETURNING p.id, p.slug, ST_AsGeoJSON(p.geom_simple, 5),
          ST_Area(original.geom::geography) / 1000000, ST_Area(p.geom::geography) / 1000000
`
