package httpapi

import (
	"encoding/json"
	"math"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/hakim-134/api-geo-shafaq/internal/httpapi/oapi"
	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/players"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
	"github.com/hakim-134/api-geo-shafaq/internal/testdb"
)

func TestIntegrationWorld(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	ps := &players.Service{Pool: pool, Q: store.New(pool), TTL: time.Hour}
	_, token, err := ps.NewGuest(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	h := New(Deps{DB: pool, Players: ps, Places: &places.Cache{Q: ps.Q}})
	get := func(path string, status int, out any) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/v1/places/"+path, nil))
		if w.Code != status {
			t.Fatalf("%s: got %d, want %d", path, w.Code, status)
		}
		if status == 200 && w.Header().Get("Cache-Control") != "public, max-age=86400" {
			t.Fatal(w.Header())
		}
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}

	var missing oapi.Error
	get("dunyo/map", 404, &missing)
	var list oapi.QuizList
	learnRequest(t, h, token, "GET", "", "", 200, &list)
	if len(list.Quizzes) != 2 {
		t.Fatal(list)
	}

	for range 2 {
		if err := places.ImportWorld(ctx, pool); err != nil {
			t.Fatal(err)
		}
	}
	var countries, land, invalid, gamePlaces int
	err = pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE kind='q'), count(*) FILTER (WHERE kind='land'),
		count(*) FILTER (WHERE ST_IsEmpty(geom) OR NOT ST_IsValid(geom)),
		(SELECT count(*) FROM places) FROM world_features`).Scan(&countries, &land, &invalid, &gamePlaces)
	if err != nil || countries != 195 || land != 40 || invalid != 0 || gamePlaces != 0 {
		t.Fatalf("imported %d countries, %d land, %d invalid, %d game places: %v", countries, land, invalid, gamePlaces, err)
	}
	// On the world, France's far pieces are plain land; Russia's mainland and Sakhalin stay in Europe.
	world, _ := places.FindWorldFrame(places.WorldSlug)
	rows, err := world.Draw(ctx, ps.Q)
	if err != nil {
		t.Fatal(err)
	}
	far := map[string]bool{}
	for _, r := range rows {
		far[r.Slug] = !r.Asked
	}
	if !far["fr-far"] || far["yevropa"] {
		t.Fatalf("world tiles and far pieces: %v", far)
	}

	for _, tc := range []struct {
		slug  string
		count int
		face  string
		kind  oapi.PlaceFaceKind
	}{
		{"yevropa", 44, "country-va", oapi.PlaceFaceKindCountry},
		{"okeaniya", 14, "country-nr", oapi.PlaceFaceKindCountry},
		{"dunyo", 6, "osiyo", oapi.PlaceFaceKindContinent},
	} {
		var face oapi.PlaceFace
		get(tc.face+"/face", 200, &face) // also exercises a cold face before the map
		var m oapi.PlaceMap
		get(tc.slug+"/map?mark=uzbekistan", 200, &m)
		if m.Slug != tc.slug || len(m.Shapes) != tc.count || m.Ground == nil || len(*m.Ground) == 0 || m.Marks == nil || len(m.Marks) != 0 ||
			math.Abs(math.Max(m.Width, m.Height)-1000) > 0.001 {
			t.Fatalf("bad %s frame or shape count %d", tc.slug, len(m.Shapes))
		}
		for _, g := range *m.Ground {
			if g.D == "" {
				t.Fatalf("%s has empty ground", tc.slug)
			}
		}
		found := false
		for _, sh := range m.Shapes {
			if sh.Name == nil || sh.Name.Uz == "" || sh.Name.Ru == "" || sh.Name.En == "" || sh.D == "" || sh.Label.Slug != sh.Slug ||
				sh.Label.X <= 0 || sh.Label.X >= m.Width || sh.Label.Y <= 0 || sh.Label.Y >= m.Height {
				t.Fatalf("invalid %s shape %s", tc.slug, sh.Slug)
			}
			if sh.Slug == tc.face {
				found = true
				if face.Name != *sh.Name {
					t.Fatal(face.Name, sh.Name)
				}
			}
		}
		if !found || face.Whole || face.Slug != tc.face || face.Kind != tc.kind || face.Frame.Slug != m.Slug ||
			face.Width != m.Width || face.Height != m.Height || !reflect.DeepEqual(face.Shapes, m.Shapes) {
			t.Fatalf("face %s differs from frame %s", tc.face, m.Slug)
		}
	}
	var whole oapi.PlaceFace
	get("dunyo/face", 200, &whole)
	if !whole.Whole || whole.Kind != "world" || whole.Frame.Slug != "dunyo" || len(whole.Shapes) != 6 {
		t.Fatal("invalid whole-world face")
	}

	for _, path := range []string{"country-aq/face", "country-zz/face", "country-uz/map", "country-uz"} {
		get(path, 404, &missing)
		if missing.Code != "not_found" {
			t.Fatal(missing)
		}
	}
	learnRequest(t, h, token, "GET", "", "", 200, &list)
	if len(list.Quizzes) != 23 || list.Quizzes[2].Id != "countries-dunyo" || list.Quizzes[2].Count != 195 ||
		list.Quizzes[4].Id != "capitals-dunyo" || list.Quizzes[4].Count != 193 || list.Quizzes[22].Id != "capitals-okeaniya" {
		t.Fatal(list)
	}
	var card oapi.QuizCard
	learnRequest(t, h, token, "POST", "/flags-yevropa/answers", `{"answers":[{"item":"flag-ru","right":true}]}`, 200, &card)
	var quiz oapi.Quiz
	learnRequest(t, h, token, "GET", "/flags-dunyo", "", 200, &quiz)
	if len(quiz.Items) != 195 {
		t.Fatal(len(quiz.Items))
	}
	first := quiz.Items[1] // largest in the second continent
	if first.Id != "flag-ru" || !first.Known || first.Place == nil || *first.Place != "country-ru" || first.Part == nil || *first.Part != "yevropa" ||
		first.Flag == nil || *first.Flag != "ru" || first.Capital == nil || first.Capital.En != "Moscow" {
		t.Fatal(first)
	}
}
