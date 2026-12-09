package httpapi

import (
	"encoding/json"
	"fmt"
	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hakim-134/api-geo-shafaq/internal/httpapi/oapi"
	"github.com/hakim-134/api-geo-shafaq/internal/players"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
	"github.com/hakim-134/api-geo-shafaq/internal/testdb"
)

func learnRequest(t *testing.T, h http.Handler, token, method, path, body string, status int, out any) {
	t.Helper()
	r := httptest.NewRequest(method, "/v1/learn"+path, strings.NewReader(body))
	if token != "" {
		r.AddCookie(&http.Cookie{Name: "sg_session", Value: token})
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s %s: got %d %s, want %d", method, path, w.Code, w.Body, status)
	}
	if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
		t.Fatal(err)
	}
}

func TestLearnNeedsSession(t *testing.T) {
	h := New(Deps{})
	for _, req := range []struct{ method, path string }{{"GET", ""}, {"GET", "/uz-regions"}, {"POST", "/uz-regions/answers"}} {
		var out oapi.Error
		learnRequest(t, h, "", req.method, req.path, "", 401, &out)
		if out.Code != "no_session" {
			t.Fatal(out)
		}
	}
}

func TestLearnProgress(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	ps := &players.Service{Pool: pool, Q: store.New(pool), TTL: time.Hour}
	u, token, err := ps.NewGuest(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	h := New(Deps{DB: pool, Players: ps, Buses: []places.BusRoute{}}) // the bus quiz has its own test
	place := func(slug, parent, kind string, size int) {
		t.Helper()
		_, err := pool.Exec(ctx, `INSERT INTO places (slug, name_uz, parent_id, kind, size_km, geom, geom_simple)
			SELECT $1, $1, (SELECT id FROM places WHERE slug=$2), $3, $4, shape, shape
			FROM (SELECT ST_Multi(ST_MakeEnvelope(60,40,61,41,4326)) AS shape) s`, slug, parent, kind, size)
		if err != nil {
			t.Fatal(err)
		}
	}
	place("uzbekistan", "", "country", 100)
	place("toshkent", "uzbekistan", "city", 10)
	place("buxoro", "uzbekistan", "region", 20)
	place("jondor", "buxoro", "district", 5)
	for i := 6; i > 0; i-- {
		place(fmt.Sprintf("d%d", i), "toshkent", "district", 2)
	}
	place("nested", "d1", "city", 1)
	get := func(path string, out any) { t.Helper(); learnRequest(t, h, token, "GET", path, "", 200, out) }
	save := func(body string) oapi.QuizCard {
		t.Helper()
		var c oapi.QuizCard
		learnRequest(t, h, token, "POST", "/uz-toshkent/answers", body, 200, &c)
		return c
	}
	streak := func(wantStreak, wantRights, wantMisses int) {
		t.Helper()
		var s, r, m int
		err := pool.QueryRow(ctx, `SELECT streak,rights,misses FROM learned WHERE user_id=$1 AND item='d1'`, u.ID).Scan(&s, &r, &m)
		if err != nil || s != wantStreak || r != wantRights || m != wantMisses {
			t.Fatalf("streak/rights/misses = %d/%d/%d, %v", s, r, m, err)
		}
	}
	var quiz oapi.Quiz
	get("/uz-districts", &quiz)
	if len(quiz.Items) != 7 || quiz.Items[0].Id != "jondor" || quiz.Items[1].Id != "d1" || quiz.Items[1].Part == nil || *quiz.Items[1].Part != "toshkent" || quiz.Items[1].Name.En != "d1" {
		t.Fatalf("all districts: %+v", quiz)
	}
	first := save(`{"answers":[{"item":"d1","right":true},{"item":"d1","right":false},{"item":"d1","right":true},{"item":"d1","right":true},{"item":"d2","right":true},{"item":"d3","right":true},{"item":"d4","right":true},{"item":"d5","right":true}]}`)
	if first.Known != 5 || first.Level != 1 || first.Count != 6 || !slices.Equal(first.Levels, []int{5, 6}) || first.Bests == nil {
		t.Fatal(first)
	}
	streak(2, 3, 1)
	var list oapi.QuizList
	get("", &list)
	if len(list.Quizzes) != 10 || list.Quizzes[1].Id != "uz-districts" || list.Quizzes[1].Known != 5 || list.Quizzes[2].Id != "uz-buxoro" ||
		list.Quizzes[4].Id != "metro-lines-toshkent" || list.Quizzes[5].Id != "metro-stations-toshkent" || list.Quizzes[6].Id != "metro-meetings-toshkent" ||
		list.Quizzes[7].Id != "metro-neighbours-toshkent" || list.Quizzes[8].Id != "metro-order-toshkent" || list.Quizzes[9].Id != "metro-names-toshkent" {
		t.Fatal(list)
	}
	get("/uz-districts", &quiz)
	if !quiz.Items[1].Known {
		t.Fatal("two-step quiz lost the district's progress")
	}
	c := save(`{"answers":[{"item":"d1","right":false}]}`)
	if c.Known != 4 || c.Level != 0 {
		t.Fatal(c)
	}
	streak(0, 3, 2)

	for _, score := range []struct{ rights, ms, wantRights, wantMs int }{
		{2, 20, 2, 20}, {3, 30, 3, 30}, {2, 10, 3, 30}, {3, 25, 3, 25}, {3, 26, 3, 25},
	} {
		c := save(fmt.Sprintf(`{"answers":[],"test":{"size":5,"rights":%d,"ms":%d}}`, score.rights, score.ms))
		if !slices.Equal(c.Bests, []oapi.QuizBest{{Size: 5, Rights: score.wantRights, Ms: score.wantMs}}) {
			t.Fatal(c)
		}
	}
	c = save(`{"answers":[],"test":{"size":6,"rights":1,"ms":10}}`)
	if !slices.Equal(c.Bests, []oapi.QuizBest{{Size: 5, Rights: 3, Ms: 25}, {Size: 6, Rights: 1, Ms: 10}}) {
		t.Fatal(c.Bests)
	}
	answer := `{"item":"d1","right":true}`
	for _, body := range []string{
		`{"answers":[` + strings.Repeat(answer+",", 50) + answer + `]}`,
		`{"answers":[{"item":"d1","right":true},{"item":"nested","right":true}]}`,
		`{"answers":[{"item":"d1","right":true}],"test":{"size":4,"rights":4,"ms":1}}`,
		`{"answers":[{"item":"d1"}]}`, `{"test":{"size":5,"rights":0,"ms":1}}`,
	} {
		var e oapi.Error
		learnRequest(t, h, token, "POST", "/uz-toshkent/answers", body, 400, &e)
		if e.Code != "bad_input" {
			t.Fatal(e)
		}
	}
	streak(0, 3, 2)
	for _, req := range []struct{ method, path string }{{"GET", "/unknown"}, {"POST", "/unknown/answers"}} {
		var e oapi.Error
		learnRequest(t, h, token, req.method, req.path, `{"answers":[]}`, 404, &e)
		if e.Code != "not_found" {
			t.Fatal(e)
		}
	}
}
