// KADASTR: synthetic district drawings and faces for decision 0023.
package httpapi

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"strings"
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
		SELECT 'soato', ref, p.id, CASE WHEN ref='3' THEN 'Katta TEST-1' ELSE ref END, 'Тест', ST_Multi(ST_MakeEnvelope(l,10,r,12,4326)), area
		FROM places p CROSS JOIN (VALUES ('1',11,11.25,1), ('2',9.75,11,3), ('3',11.25,11.5,0.5)) v(ref,l,r,area)
		WHERE p.slug='qibray-tumani'`)
	if err != nil {
		t.Fatal(err)
	}
	// KADASTR: the two members have a two-metre seam opening into a wider
	// pocket midway along their border. Closing the seam encloses the pocket.
	// The detached speck is smaller than one square unit of the drawing.
	_, err = pool.Exec(ctx, `UPDATE mahallas SET geom=ST_GeomFromText(
            'MULTIPOLYGON(((11.25002 10,11.5 10,11.5 12,11.25002 12,11.25002 11.5,
                11.27 11.5,11.27 10.5,11.25002 10.5,11.25002 10)),
                ((11.6 11,11.60001 11,11.60001 11.00001,11.6 11.00001,11.6 11)))',4326)
        WHERE ref='3';
        INSERT INTO mavzes(key,district_id,name_uz,name_ru,name_en)
        SELECT 'test-1',id,'Test-1','Тест-1','Test-1' FROM places WHERE slug='qibray-tumani';
        INSERT INTO mavze_mahallas(source,ref,mavze_key) VALUES ('soato','1','test-1'), ('soato','3','test-1')`)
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
	if m.Slug != "qibray-tumani" || len(m.Shapes) != 3 || m.Shapes[0].Slug != "mahalla-2" || m.Shapes[1].Slug != "mahalla-1" || m.Shapes[0].D == "" {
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
	var v oapi.MahallaMap
	get("qibray-tumani/mavzes", 200, &v)
	if v.At != m.At || v.Width != m.Width || v.Height != m.Height || len(v.Shapes) != 2 {
		t.Fatal(v)
	}
	plain := v.Shapes[1]
	if plain.Slug != "mahalla-2" || plain.Name != m.Shapes[0].Name || plain.Label != m.Shapes[0].Label || plain.D == "" || plain.Hint != nil {
		t.Fatalf("plain mahalla in mavze drawing: %+v", plain)
	}
	shape := v.Shapes[0]
	if shape.Slug != "mavze-test-1" || strings.Count(shape.D, "M") != 1 || shape.D == m.Shapes[1].D || shape.D == m.Shapes[2].D {
		t.Fatal("expected one exterior path with no interior ring or detached sliver", shape)
	}
	if m.Shapes[0].Hint != nil || m.Shapes[1].Hint == nil || *m.Shapes[1].Hint != shape.Name || m.Shapes[2].Hint != nil || shape.Hint == nil || shape.Hint.Uz != "1 va Katta TEST-1 mahallalari" {
		t.Fatal(shape, m.Shapes)
	}
	get("mavze-test-1/face", 200, &f)
	if f.Kind != oapi.PlaceFaceKindMavze || f.Frame.Slug != m.Slug || f.Name != shape.Name || f.Slug != shape.Slug || len(f.Shapes) != 2 || f.Shapes[0].D != shape.D || f.Shapes[1].D != plain.D {
		t.Fatal(f)
	}
	for _, path := range []string{"unknown/mavzes", "mavze-missing/face", "no-mahallas/mavzes", "no-mahallas/mahallas", "unknown/mahallas", "mahalla-missing/face"} {
		var e oapi.Error
		get(path, 404, &e)
		if e.Code != "not_found" {
			t.Fatal(e)
		}
	}
}
