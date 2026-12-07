package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hakim-134/api-geo-shafaq/internal/httpapi/oapi"
	"github.com/hakim-134/api-geo-shafaq/internal/maps"
	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/players"
	"github.com/hakim-134/api-geo-shafaq/internal/room"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
	"github.com/hakim-134/api-geo-shafaq/internal/testdb"
)

// Integration (Postgres): saved races (P1111 3.6), as the room writes them, read back by
// /v1/races/{id} (anyone with the link) and /v1/me/races (the player's, newest first).
func TestSavedRaces(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	q := store.New(pool)
	ps := &players.Service{Pool: pool, Q: q, TTL: time.Hour}
	h := New(Deps{DB: pool, Players: ps, Places: &places.Cache{Q: q}, Buses: []places.BusRoute{}})
	if _, err := pool.Exec(ctx, `INSERT INTO places (slug, name_uz, name_ru, name_en, kind, size_km, geom, geom_simple)
		SELECT 'uzbekistan', 'O‘zbekiston', 'Узбекистан', 'Uzbekistan', 'country', 1700, s, s
		FROM (SELECT ST_Multi(ST_MakeEnvelope(56, 37, 73, 46, 4326)) AS s) e`); err != nil {
		t.Fatal(err)
	}
	ali, aliToken, err := ps.NewGuest(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	vali, _, err := ps.NewGuest(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	race := func(quiz, topic, area string, start time.Time, racers ...store.CreateRacePlayerParams) uuid.UUID {
		t.Helper()
		id := uuid.New()
		err := q.CreateRace(ctx, store.CreateRaceParams{ID: id, RoomCode: "RACES", Quiz: quiz, Topic: topic, Area: area, Size: 3,
			Kind: "find", Questions: []string{"x", "y", "z"}, StartedAt: start, EndedAt: start.Add(time.Minute)})
		if err != nil {
			t.Fatal(err)
		}
		for _, rc := range racers {
			rc.RaceID = id
			if err := q.CreateRacePlayer(ctx, rc); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	cleo, _, err := ps.NewGuest(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	seat := map[uuid.UUID]int32{ali.ID: 0, vali.ID: 1, cleo.ID: 2}
	run := func(user uuid.UUID, place, rights, ms int32, picks []string, times []int32) store.CreateRacePlayerParams {
		return store.CreateRacePlayerParams{UserID: user, Seat: seat[user], Place: place, Rights: rights, Ms: ms, Done: len(picks) == 3, Picks: picks, Times: times}
	}
	first := race("uz-regions", "regions", "uzbekistan", at,
		run(ali.ID, 1, 2, 9000, []string{"x", "q", "z"}, []int32{3000, 3000, 3000}),
		run(vali.ID, 2, 1, 4000, []string{"x", ""}, []int32{1000, 3000}))
	second := race("uz-regions", "regions", "uzbekistan", at.Add(time.Hour),
		run(ali.ID, 2, 3, 8000, []string{"x", "y", "z"}, []int32{2000, 3000, 3000}),
		run(vali.ID, 1, 3, 6000, []string{"x", "y", "z"}, []int32{2000, 2000, 2000}),
		run(cleo.ID, 3, 0, 20000, []string{"q"}, []int32{20000}),
		run(uuid.New(), 1, 3, 1, nil, nil)) // a racer whose user is gone: left out
	world := race("flags-dunyo", "flags", "dunyo", at.Add(2*time.Hour), run(ali.ID, 1, 0, 60000, []string{}, []int32{}))

	get := func(path, token string, status int, out any) http.Header {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		if token != "" {
			r.AddCookie(&http.Cookie{Name: "sg_session", Value: token})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("GET %s: %d %s", path, w.Code, w.Body)
		}
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
		return w.Header()
	}

	var got oapi.Race
	hdr := get("/v1/races/"+second.String(), "", 200, &got) // no session needed
	if hdr.Get("Cache-Control") == "no-store" {
		t.Fatal("a saved race never changes: it caches")
	}
	if got.Id != second || got.Room != "RACES" || !got.StartedAt.Equal(at.Add(time.Hour)) || len(got.Questions) != 3 {
		t.Fatalf("the race: %+v", got)
	}
	if got.Quiz.Id != "uz-regions" || got.Quiz.Topic != "regions" || got.Quiz.Size != 3 || got.Quiz.Kind != "find" ||
		got.Quiz.Area.Slug != "uzbekistan" || got.Quiz.Area.Name.Uz != "O‘zbekiston" || got.Quiz.Area.Name.En != "Uzbekistan" {
		t.Fatalf("its quiz, with the area's name: %+v", got.Quiz)
	}
	if len(got.Racers) != 3 || got.Racers[0].Player.Id != vali.ID || got.Racers[0].Place != 1 || got.Racers[1].Player.Id != ali.ID {
		t.Fatalf("best first: %+v", got.Racers)
	}
	if got.Racers[0].Seat != 1 || got.Racers[1].Seat != 0 || got.Racers[2].Seat != 2 {
		t.Fatalf("seats as saved, not by place: %+v", got.Racers)
	}
	r := got.Racers[1]
	if r.Rights != 3 || r.Ms != 8000 || !r.Done || len(r.Picks) != 3 || len(r.Times) != 3 || r.Times[0] != 2000 || r.Player.Name != ali.Name {
		t.Fatalf("Ali's run: %+v", r)
	}
	if p := r.Previous; p == nil || p.Rights != 2 || p.Ms != 9000 {
		t.Fatalf("Ali's previous race at this quiz and size: %+v", p)
	}
	if p := got.Racers[0].Previous; p == nil || p.Rights != 1 || p.Ms != 4000 {
		t.Fatalf("Vali's previous race: %+v", p)
	}
	got = oapi.Race{}
	get("/v1/races/"+first.String(), "", 200, &got)
	if got.Racers[0].Previous != nil || len(got.Racers[1].Picks) != 2 || got.Racers[1].Picks[1] != "" {
		t.Fatalf("the first race has no previous; Vali answered two: %+v", got.Racers)
	}
	got = oapi.Race{}
	get("/v1/races/"+world.String(), "", 200, &got)
	if got.Quiz.Area.Name.Uz != "Dunyo" || got.Racers[0].Picks == nil {
		t.Fatalf("the world's name; no answers is an empty list: %+v", got)
	}
	var e oapi.Error
	get("/v1/races/"+uuid.NewString(), "", 404, &e)
	get("/v1/races/nope", "", 400, &e)

	var page oapi.RacePage
	get("/v1/me/races", "", 401, &e)
	get("/v1/me/races?limit=2", aliToken, 200, &page)
	if page.Total != 3 || len(page.Races) != 2 || page.Races[0].Id != world || page.Races[1].Id != second {
		t.Fatalf("Ali's races, newest first: %+v", page)
	}
	if it := page.Races[1]; it.Players != 3 || it.Place != 2 || it.Rights != 3 || it.Ms != 8000 || it.Quiz.Area.Name.Uz != "O‘zbekiston" {
		t.Fatalf("a race in the list: %+v", it)
	}
	if o := page.Races[1].Others; len(o) != 2 || o[0].Id != vali.ID || o[1].Id != cleo.ID {
		t.Fatalf("the others, best first, never Ali: %+v", o)
	}
	if o := page.Races[0].Others; o == nil || len(o) != 0 {
		t.Fatalf("a race alone has an empty list: %+v", o)
	}
	page = oapi.RacePage{}
	get("/v1/me/races?limit=2&page=2", aliToken, 200, &page)
	if page.Total != 3 || len(page.Races) != 1 || page.Races[0].Id != first || page.Races[0].Place != 1 {
		t.Fatalf("page 2: %+v", page)
	}
	get("/v1/me/races?limit=2&page=2147483647", aliToken, 200, &page)
	if page.Total != 3 || len(page.Races) != 0 {
		t.Fatalf("huge page: %+v", page)
	}
	crowd := []store.CreateRacePlayerParams{run(ali.ID, 7, 0, 1, []string{}, []int32{})}
	var crowdIDs []uuid.UUID
	for i := 0; i < 5; i++ {
		g, _, err := ps.NewGuest(ctx, "test")
		if err != nil {
			t.Fatal(err)
		}
		crowdIDs = append(crowdIDs, g.ID)
		crowd = append(crowd, run(g.ID, int32(i+1), 3, int32(1000*(i+1)), []string{"x"}, []int32{1}))
	}
	big := race("uz-regions", "regions", "uzbekistan", at.Add(3*time.Hour), crowd...)
	page = oapi.RacePage{}
	get("/v1/me/races?limit=1", aliToken, 200, &page)
	if page.Races[0].Id != big || page.Races[0].Players != 6 || len(page.Races[0].Others) != 4 {
		t.Fatalf("at most 4 others of 6: %+v", page.Races[0])
	}
	for i, o := range page.Races[0].Others {
		if o.Id != crowdIDs[i] {
			t.Fatalf("the best four, in order: %d %+v", i, page.Races[0].Others)
		}
	}
}

func TestDecodeRaceAnswer(t *testing.T) {
	id := uuid.New()
	for _, body := range []string{
		`{"n":1,"pick":""}`,
		`{"race":"` + id.String() + `","n":1}`,
		`{"race":"` + id.String() + `","n":1,"pick":"` + string([]byte{0xff}) + `"}`,
	} {
		if _, ok := decodeRaceAnswer(httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))); ok {
			t.Fatalf("accepted %q", body)
		}
	}
	body := `{"race":"` + id.String() + `","n":1,"pick":""}`
	got, ok := decodeRaceAnswer(httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
	if !ok || got.Race != id || got.N != 1 || got.Pick != "" {
		t.Fatalf("timeout answer: %+v", got)
	}
}

func TestRoomRunAnswerDetailsOnThePodium(t *testing.T) {
	s := &Server{}
	s.mapCache.m = map[string]mapCacheEntry{"city|": {at: time.Now()}}
	v := &room.View{Map: &maps.Map{Slug: "city"}, Race: &room.RaceView{Runs: []room.Run{{Picks: []string{"x"}, Times: []int{15}}, {}}}}
	for _, phase := range []room.Phase{room.Playing, room.Final} {
		v.Phase = phase
		state := s.roomOut(t.Context(), v)
		for i, run := range state.Race.Runs {
			raw, err := json.Marshal(run)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatal(err)
			}
			picks, times := string(fields["picks"]), string(fields["times"])
			if phase == room.Playing && (picks != "" || times != "") {
				t.Fatalf("live run: %s", raw)
			}
			if phase == room.Final && ((i == 0 && (picks != `["x"]` || times != "[15]")) || (i == 1 && (picks != "[]" || times != "[]"))) {
				t.Fatalf("podium run: %s", raw)
			}
		}
	}
}
