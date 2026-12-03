// KADASTR: synthetic import and rollback for decision 0023.
package places

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hakim-134/api-geo-shafaq/internal/testdb"
)

func TestIntegrationImportMahallas(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	_, err := pool.Exec(ctx, `
		INSERT INTO places (slug, kind, name_uz, size_km, geom, geom_simple)
		SELECT 'district', 'district', 'Test', 1, g, g FROM (SELECT ST_Multi(ST_MakeEnvelope(0,0,1,1,4326)) g) s;
		INSERT INTO mahallas (source, ref, district_id, name_uz, area_km2, geom)
		SELECT 'osm', 'old', id, 'Other', 1, geom FROM places WHERE slug='district'`)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "mahallas.geojson")
	feature := func(ref int, district string) string {
		// A self-intersecting ring must become a valid MultiPolygon.
		return fmt.Sprintf(`{"type":"Feature","properties":{"source":"soato","soato_mahalla_id":%d,"district_slug":%q,"name_uz":"Test","name_cyrl":"Тест","area_km2":2},
			"geometry":{"type":"MultiPolygon","coordinates":[[[[0,0],[1,1],[0,1],[1,0],[0,0]]]]}}`, ref, district)
	}
	importFile := func(features ...string) error {
		t.Helper()
		data := `{"type":"FeatureCollection","features":[` + strings.Join(features, ",") + `]}`
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		return ImportMahallas(ctx, pool, path)
	}
	if err := importFile(feature(1, "district"), feature(2, "district")); err != nil {
		t.Fatal(err)
	}
	if err := importFile(feature(3, "district"), feature(4, "unknown")); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("bad district: %v", err)
	}
	check := func(want string) {
		t.Helper()
		var refs string
		var valid bool
		err := pool.QueryRow(ctx, `SELECT string_agg(ref, ',' ORDER BY ref), bool_and(ST_IsValid(geom) AND NOT ST_IsEmpty(geom) AND ST_GeometryType(geom)='ST_MultiPolygon' AND (source='osm' OR (name_ru='Тест' AND area_km2=2))) FROM mahallas`).Scan(&refs, &valid)
		if err != nil || !valid || refs != want {
			t.Fatalf("refs %q valid %v, want %q: %v", refs, valid, want, err)
		}
	}
	check("1,2,old")
	if err := importFile(feature(3, "district")); err != nil {
		t.Fatal(err)
	}
	check("3,old")
}

func TestCleanMahallaName(t *testing.T) {
	for in, want := range map[string]string{
		"”. Chig‘atoy-Oqtepa": "Chig‘atoy-Oqtepa",
		"‘”. Hamdo‘st":        "Hamdo‘st",
		"”. Charog‘on":        "Charog‘on",
		" «Bunyodkor». ":      "Bunyodkor",
		"Gulbog‘":             "Gulbog‘",
		"“Yangibog‘”.":        "Yangibog‘",
		"Ma’rifat":            "Ma’rifat",
		"Чоштепа":             "Чоштепа",
		"”. ":                 "",
	} {
		if got := cleanMahallaName(in); got != want {
			t.Errorf("cleanMahallaName(%q) = %q, want %q", in, got, want)
		}
	}
}
