// KADASTR: synthetic district drawings and faces for decision 0023.
package httpapi

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"testing"

	"github.com/hakim-134/api-geo-shafaq/internal/httpapi/oapi"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
	"github.com/hakim-134/api-geo-shafaq/internal/testdb"
)

func TestIntegrationMahallaMapAndFace(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	place := func(slug, parent, kind string, left, right float64) {
		t.Helper()
		_, err := pool.Exec(ctx, `INSERT INTO places(slug, parent_id, kind, name_uz, size_km, geom, geom_simple)
			SELECT $1, (SELECT id FROM places WHERE slug=$2), $3, $1, 1, g, g
			FROM (SELECT ST_Multi(ST_MakeEnvelope($4,10,$5,12,4326)) g) s`, slug, parent, kind, left, right)
		if err != nil {
			t.Fatal(err)
		}
	}
	place("uzbekistan", "", "country", 8, 16)
	place("toshkent-viloyati", "uzbekistan", "region", 8, 12)
	place("toshkent", "uzbekistan", "city", 12, 16)
	place("no-mahallas", "toshkent-viloyati", "district", 8, 10)
	place("qibray-tumani", "toshkent-viloyati", "district", 10, 12)
	// The mahallas extend left of the district and stop short of its right edge.
	_, err := pool.Exec(ctx, `INSERT INTO mahallas(source,ref,district_id,name_uz,name_ru,geom,area_km2)
		SELECT 'soato', ref, p.id, ref, 'Тест', ST_Multi(ST_MakeEnvelope(l,10,r,12,4326)), area
		FROM places p CROSS JOIN (VALUES ('1',11,11.5,1), ('2',9.75,11,3)) v(ref,l,r,area)
		WHERE p.slug='qibray-tumani'`)
	if err != nil {
		t.Fatal(err)
	}
	h := New(Deps{DB: pool})
	get := func(path string, status int, out any) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/v1/places/"+path, nil))
		if w.Code != status {
			t.Fatalf("%s: got %d %s", path, w.Code, w.Body)
		}
		if status == 200 && w.Header().Get("Cache-Control") != "public, max-age=86400" {
			t.Fatal(w.Header())
		}
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
	var m oapi.MahallaMap
	get("qibray-tumani/mahallas", 200, &m)
	if m.Slug != "qibray-tumani" || len(m.Shapes) != 2 || m.Shapes[0].Slug != "mahalla-2" || m.Shapes[1].Slug != "mahalla-1" || m.Shapes[0].D == "" {
		t.Fatal(m)
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.01 }
	// The parent spans 8..16 with the city included. The child spans 9.75..12.
	if !near(m.At.X, 218.75) || !near(m.At.W, 281.25) || !near(m.At.Y, 0) || !near(m.Width, 1000) || !near(m.Height/m.Width, m.At.H/m.At.W) {
		t.Fatalf("frame %+v, drawing %v x %v", m.At, m.Width, m.Height)
	}
	parent, err := store.New(pool).PlaceMapShapes(ctx, store.PlaceMapShapesParams{Slug: "toshkent-viloyati", Also: []string{"toshkent"}})
	if err != nil || len(parent) != 3 {
		t.Fatalf("parent %v, %v", parent, err)
	}
	if m.At.X < 0 || m.At.X+m.At.W > parent[0].Width+0.01 || !near(m.At.Y+m.At.H, parent[0].Height) {
		t.Fatal(m.At)
	}
	for _, sh := range m.Shapes {
		if sh.Label.Slug != sh.Slug || sh.Label.X <= 0 || sh.Label.X >= m.Width || sh.Label.Y <= 0 || sh.Label.Y >= m.Height {
			t.Fatal(sh)
		}
	}
	var f oapi.PlaceFace
	get("mahalla-2/face", 200, &f)
	if f.Slug != m.Shapes[0].Slug || f.Name != m.Shapes[0].Name || f.Name != (oapi.Text{Uz: "2 mahallasi", Ru: "махалля Тест", En: "2 mahalla"}) || f.Kind != oapi.PlaceFaceKindMahalla || f.Whole || f.Frame.Slug != m.Slug || f.Frame.Map != "place-qibray-tumani" || f.Frame.Kind != "district" || f.Width != m.Width || f.Height != m.Height || len(f.Shapes) != len(m.Shapes) {
		t.Fatal(f)
	}
	for i, shape := range f.Shapes {
		sh := m.Shapes[i]
		if shape.Slug != sh.Slug || shape.D != sh.D || shape.Label.X != sh.Label.X || shape.Label.Y != sh.Label.Y {
			t.Fatal(shape)
		}
	}
	for _, path := range []string{"no-mahallas/mahallas", "unknown/mahallas", "mahalla-missing/face"} {
		var e oapi.Error
		get(path, 404, &e)
		if e.Code != "not_found" {
			t.Fatal(e)
		}
	}
}
