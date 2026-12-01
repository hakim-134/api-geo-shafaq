// KADASTR: Synthetic mahallas exercise the optional border redraw (decision 0023). Remove with border.go.
package places

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/hakim-134/api-geo-shafaq/internal/testdb"
)

func TestBorderMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.geojson")
	if err := RedrawBorder(t.Context(), nil, path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing mahallas file: got %v, want a file-not-found error", err)
	}
}

func TestIntegrationRedrawBorder(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	_, err := pool.Exec(ctx, `
		INSERT INTO places (kind, slug, name_uz, geom, geom_simple, size_km)
		SELECT 'district', slug, slug, g, g, 0 FROM (VALUES
			($1::text, ST_Multi(ST_MakeEnvelope(0, 0, 0.02, 0.02, 4326))),
			($2::text, ST_Multi(ST_MakeEnvelope(0.02, 0, 0.04, 0.02, 4326)))
		) AS districts(slug, g)`, mirzoUlugbek, yashnobod)
	if err != nil {
		t.Fatal(err)
	}

	// The mahallas cross the old line in opposite directions. Each encloses a small
	// hole (~0.012 km²) of the old district. The first also reaches outside the city.
	const mahallas = `{"type":"FeatureCollection","features":[
		{"type":"Feature","properties":{"district_slug":"mirzo-ulugbek-tumani"},
		 "geometry":{"type":"Polygon","coordinates":[
		   [[0.02,-0.001],[0.03,-0.001],[0.03,0.01],[0.02,0.01],[0.02,-0.001]],
		   [[0.025,0.004],[0.025,0.005],[0.026,0.005],[0.026,0.004],[0.025,0.004]]]}},
		{"type":"Feature","properties":{"district_slug":"yashnobod-tumani"},
		 "geometry":{"type":"Polygon","coordinates":[
		   [[0.01,0.012],[0.02,0.012],[0.02,0.018],[0.01,0.018],[0.01,0.012]],
		   [[0.015,0.014],[0.015,0.015],[0.016,0.015],[0.016,0.014],[0.015,0.014]]]}}
	]}`
	path := filepath.Join(t.TempDir(), "mahallas.geojson")
	if err := os.WriteFile(path, []byte(mahallas), 0600); err != nil {
		t.Fatal(err)
	}
	for run := 1; run <= 2; run++ {
		if err := RedrawBorder(ctx, pool, path); err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		var sameUnion, disjointInteriors, muMatches, yMatches, refreshed bool
		err := pool.QueryRow(ctx, `
			WITH expected AS (
				SELECT ST_MakeEnvelope(0, 0, 0.04, 0.02, 4326) AS whole,
				       ST_Difference(ST_Union(ST_MakeEnvelope(0, 0, 0.02, 0.02, 4326),
				                              ST_MakeEnvelope(0.02, 0, 0.03, 0.01, 4326)),
				                     ST_MakeEnvelope(0.01, 0.012, 0.02, 0.018, 4326)) AS mu
			)
			SELECT ST_Equals(ST_Union(mu.geom, y.geom), e.whole),
			       ST_Relate(mu.geom, y.geom, 'F********'),
			       ST_Equals(mu.geom, e.mu), ST_Equals(y.geom, ST_Difference(e.whole, e.mu)),
			       mu.size_km > 0 AND y.size_km > 0 AND mu.outline_svg LIKE '<svg%'
			       AND y.outline_svg LIKE '<svg%' AND ST_Equals(mu.geom, mu.geom_simple)
			       AND ST_Equals(y.geom, y.geom_simple)
			FROM expected e, places mu, places y WHERE mu.slug = $1 AND y.slug = $2`,
			mirzoUlugbek, yashnobod).Scan(&sameUnion, &disjointInteriors, &muMatches, &yMatches, &refreshed)
		if err != nil {
			t.Fatal(err)
		}
		if !sameUnion || !disjointInteriors || !muMatches || !yMatches || !refreshed {
			t.Fatalf("run %d: same union=%t, disjoint interiors=%t, districts including slivers match: MU=%t Y=%t, derived fields refreshed=%t",
				run, sameUnion, disjointInteriors, muMatches, yMatches, refreshed)
		}
	}
}
