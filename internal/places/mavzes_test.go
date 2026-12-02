// KADASTR: address votes at both thresholds, atomic replacement and stable links (decision 0031).
package places

import (
	"testing"

	"github.com/hakim-134/api-geo-shafaq/internal/testdb"
)

func TestIntegrationMavzeAssignment(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	_, err := pool.Exec(ctx, `
        INSERT INTO places(slug,kind,name_uz,size_km,geom,geom_simple)
        SELECT slug,'district',slug,1,g,g FROM (VALUES ('first'),('second')) d(slug)
        CROSS JOIN (SELECT ST_Multi(ST_MakeEnvelope(0,0,5,1,4326)) g) s;
        INSERT INTO mahallas(source,ref,district_id,name_uz,area_km2,geom)
        SELECT 'soato',n::text,p.id,n::text,1,ST_Multi(ST_MakeEnvelope(n,0,n+1,1,4326))
        FROM generate_series(1,5) n JOIN places p ON p.slug=CASE WHEN n=3 THEN 'second' ELSE 'first' END`)
	if err != nil {
		t.Fatal(err)
	}
	var points []mavzePoint
	votes := func(x int, address string, n int) {
		name, ok := normalizeMavze(address)
		if !ok {
			t.Fatal(address)
		}
		for range n {
			points = append(points, mavzePoint{name, float64(x) + 0.5, 0.5})
		}
	}
	votes(1, "Chilonzor 9", 6)
	votes(1, "Chilonzor 8", 4)
	votes(2, "Chilonzor 9", 7)
	votes(3, "Chilonzor 9", 6)
	votes(4, "Chilonzor 8", 5)
	votes(5, "Chilonzor 8", 7)
	votes(5, "Chilonzor 9", 5)
	if err := replaceMavzes(ctx, pool, points); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		var district, refs string
		err := pool.QueryRow(ctx, `SELECT p.slug, string_agg(m.ref,',' ORDER BY m.ref)
            FROM mavzes v JOIN places p ON p.id=v.district_id
            JOIN mavze_mahallas l ON l.mavze_key=v.key JOIN mahallas m USING (source,ref)
            WHERE v.key='chilonzor-9' GROUP BY p.slug`).Scan(&district, &refs)
		if err != nil || district != "first" || refs != "1,2,3" {
			t.Fatalf("district %s refs %s: %v", district, refs, err)
		}
		var n int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM mavzes").Scan(&n); err != nil || n != 1 {
			t.Fatalf("%d mavzes: %v", n, err)
		}
	}
	check()
	_, err = pool.Exec(ctx, `WITH removed AS (DELETE FROM mahallas RETURNING *)
        INSERT INTO mahallas(source,ref,district_id,name_uz,name_ru,area_km2,geom)
        SELECT source,ref,district_id,name_uz,name_ru,area_km2,geom FROM removed`)
	if err != nil {
		t.Fatal(err)
	}
	check()
	if err := replaceMavzes(ctx, pool, nil); err != nil {
		t.Fatal(err)
	}
	var links int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM mavze_mahallas").Scan(&links); err != nil || links != 0 {
		t.Fatalf("%d stale links: %v", links, err)
	}
}
