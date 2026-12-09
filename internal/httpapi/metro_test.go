package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/hakim-134/api-geo-shafaq/internal/httpapi/oapi"
	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/testdb"
)

func TestMetroMapOtherPlace(t *testing.T) {
	w := httptest.NewRecorder()
	New(Deps{}).ServeHTTP(w, httptest.NewRequest("GET", "/v1/places/uzbekistan/metro", nil))
	if w.Code != 404 {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
}

func TestIntegrationMetroMap(t *testing.T) {
	pool := testdb.New(t)
	h := New(Deps{DB: pool})
	get := func(path string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/v1/places/toshkent/"+path, nil))
		if w.Code != status {
			t.Fatalf("%s: got %d %s", path, w.Code, w.Body)
		}
		return w
	}
	get("metro", 404) // retry once the city's drawing is available
	_, err := pool.Exec(t.Context(), `WITH shape AS (
		SELECT ST_Multi(ST_MakeEnvelope(69,41,69.5,41.5,4326)) g
	), city AS (
		INSERT INTO places(slug, kind, name_uz, size_km, geom, geom_simple)
		SELECT 'toshkent','city','Toshkent',1,g,g FROM shape RETURNING id
	)
	INSERT INTO places(slug, parent_id, kind, name_uz, size_km, geom, geom_simple)
	SELECT 'district',id,'district','District',1,g,g FROM city,shape`)
	if err != nil {
		t.Fatal(err)
	}
	var city oapi.PlaceMap
	if err := json.Unmarshal(get("map", 200).Body.Bytes(), &city); err != nil {
		t.Fatal(err)
	}
	w := get("metro", 200)
	var m oapi.MetroMap
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	network := places.Metro()
	if w.Header().Get("Cache-Control") != "public, max-age=86400" || m.Slug != city.Slug || m.Width != city.Width || m.Height != city.Height ||
		len(m.Lines) != len(network.Lines) || !reflect.DeepEqual(m.Meetings, network.Meetings) {
		t.Fatalf("unexpected metro map for %s (%v x %v), %d lines, transfers %v", m.Slug, m.Width, m.Height, len(m.Lines), m.Meetings)
	}
	for i, line := range m.Lines {
		want := network.Lines[i]
		if string(line.Slug) != want.Slug || line.Name != text(want.Name) || line.Colour != want.Colour || line.D == "" || line.Box.W <= 0 || line.Box.H <= 0 || len(line.Stations) != len(want.Stations) {
			t.Fatalf("incorrect line %s", line.Slug)
		}
		for j, station := range line.Stations {
			if station.Slug != want.Stations[j].Slug || station.Name != text(want.Stations[j].Name) || station.X <= 0 || station.X >= city.Width || station.Y <= 0 || station.Y >= city.Height {
				t.Fatalf("incorrect station %+v on %s", station, line.Slug)
			}
		}
	}
	// With the city's frame gone, a second request still serves the original body.
	if _, err := pool.Exec(t.Context(), "UPDATE places SET parent_id=NULL WHERE slug='district'"); err != nil {
		t.Fatal(err)
	}
	if again := get("metro", 200); again.Body.String() != w.Body.String() {
		t.Fatal("cached metro drawing changed")
	}
}
