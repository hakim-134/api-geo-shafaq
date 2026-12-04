package httpapi

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"testing"

	"github.com/hakim-134/api-geo-shafaq/internal/httpapi/oapi"
	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/testdb"
)

func TestIntegrationBusMap(t *testing.T) {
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
	place("toshkent", "uzbekistan", "city", 12, 16)
	place("toshkent-center", "toshkent", "district", 12, 14)
	place("toshkent-east", "toshkent", "district", 14, 16)
	routes := []places.BusRoute{{
		Number: "9T", From: places.NewText("A", "", ""), To: places.NewText("B", "", ""),
		Line:  [][2]float64{{13, 11}, {14, 11}, {15, 11.5}},
		Stops: []places.BusStop{{Name: places.NewText("A", "", ""), At: [2]float64{13, 11}}, {Name: places.NewText("B", "", ""), At: [2]float64{15, 11.5}}},
	}}
	fetch := func(deps Deps, path string, status int, out any) {
		t.Helper()
		w := httptest.NewRecorder()
		New(deps).ServeHTTP(w, httptest.NewRequest("GET", "/v1/places/"+path, nil))
		if w.Code != status {
			t.Fatalf("%s: got %d %s", path, w.Code, w.Body)
		}
		if status == 200 {
			if want := "public, max-age=86400"; w.Header().Get("Cache-Control") != want && path != "toshkent/map" {
				t.Fatal(w.Header())
			}
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	deps := Deps{DB: pool, Buses: routes}
	var m oapi.BusMap
	fetch(deps, "toshkent/buses", 200, &m)
	var city oapi.PlaceMap
	fetch(deps, "toshkent/map", 200, &city)
	if m.Slug != "toshkent" || m.Width != city.Width || m.Height != city.Height || len(m.Routes) != 1 {
		t.Fatal(m, city.Width, city.Height)
	}
	r := m.Routes[0]
	if r.Slug != "bus-9t" || r.Number != "9T" || r.Label.Slug != "bus-9t" || len(r.Stops) != 2 || r.From.Uz != "A" || r.To.Uz != "B" || r.D == "" {
		t.Fatal(r)
	}
	// The city spans longitude 12..16 and its map is 1000 wide, so a degree is 250 units
	// across, about; longitude 13 lies a quarter of the way in.
	if math.Abs(r.Stops[0].X-250) > 1 || r.Stops[0].X >= r.Stops[1].X || r.Box.W <= 0 || r.Label.X < r.Box.X || r.Label.X > r.Box.X+r.Box.W {
		t.Fatalf("%+v", r)
	}
	fetch(deps, "uzbekistan/buses", 404, nil)
	fetch(Deps{DB: pool, Buses: []places.BusRoute{}}, "toshkent/buses", 404, nil)
}
