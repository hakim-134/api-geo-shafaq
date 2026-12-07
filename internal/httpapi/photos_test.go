package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hakim-134/api-geo-shafaq/internal/auth"
	"github.com/hakim-134/api-geo-shafaq/internal/game"
	"github.com/hakim-134/api-geo-shafaq/internal/httpapi/oapi"
	"github.com/hakim-134/api-geo-shafaq/internal/maps"
	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/players"
	"github.com/hakim-134/api-geo-shafaq/internal/provider"
	"github.com/hakim-134/api-geo-shafaq/internal/room"
	"github.com/hakim-134/api-geo-shafaq/internal/rules"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
	"github.com/hakim-134/api-geo-shafaq/internal/testdb"
)

// The room fixture keeps its snapshots without opening a Valkey connection.
type photoRoomStore map[string][]byte

func (s photoRoomStore) Save(_ context.Context, code string, b []byte, _ bool) error {
	s[code] = b
	return nil
}
func (s photoRoomStore) Load(_ context.Context, code string) ([]byte, error) { return s[code], nil }
func (s photoRoomStore) Delete(_ context.Context, code string) error         { delete(s, code); return nil }
func (s photoRoomStore) ClosingRooms(context.Context) ([]string, error)      { return nil, nil }
func (s photoRoomStore) TTL() time.Duration                                  { return time.Hour }

func TestPlayerPhoto(t *testing.T) {
	ctx := t.Context()
	pool := testdb.New(t)
	q := store.New(pool)
	ps := &players.Service{Pool: pool, Q: q, TTL: time.Hour}
	reg, err := provider.NewRegistry(nil, []string{"demo"}, provider.Demo{})
	if err != nil {
		t.Fatal(err)
	}
	tree := &places.Cache{Q: q, Providers: reg.Names()}
	catalog := maps.NewCatalog(pool, reg, tree)
	games := &game.Service{Pool: pool, Reg: reg, Catalog: catalog}
	hub := &room.Hub{Pool: pool, Games: games, Store: photoRoomStore{}}
	h := New(Deps{DB: pool, Players: ps, Games: games, Catalog: catalog, Places: tree, Rooms: hub})
	rs := rules.Default
	rs.Providers = []string{"demo"}
	settings, err := json.Marshal(rs)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `WITH m AS (INSERT INTO maps (slug, name_uz, rules, pick)
		VALUES ('city', 'City', $1, '{}') RETURNING id),
		p AS (INSERT INTO panoramas (provider, ref, pos, source)
		VALUES ('demo', '1', ST_SetSRID(ST_MakePoint(69,41),4326), 'test') RETURNING id)
		INSERT INTO map_sources (map_id,panorama_id) SELECT m.id,p.id FROM m,p`, settings)
	if err != nil {
		t.Fatal(err)
	}
	u, token, err := ps.NewGuest(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	_, reporter, err := ps.NewGuest(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}

	request := func(method, path, cookie string, body []byte, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: "sg_session", Value: cookie})
		}
		if method == "PUT" {
			r.Header.Set("Content-Type", "image/png")
		} else if body != nil {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %.200s", method, path, w.Code, status, w.Body.Bytes())
		}
		return w
	}
	read := func(w *httptest.ResponseRecorder, into any) {
		t.Helper()
		if err := json.Unmarshal(w.Body.Bytes(), into); err != nil {
			t.Fatal(err)
		}
	}
	wantError := func(w *httptest.ResponseRecorder, code string) {
		t.Helper()
		var e oapi.Error
		read(w, &e)
		if e.Code != code {
			t.Fatalf("got %q, want %q", e.Code, code)
		}
	}
	const own = "/v1/me/photo"
	profile := "/v1/users/" + u.ID.String()
	report := func(status int) *httptest.ResponseRecorder {
		t.Helper()
		return request("POST", profile+"/report", reporter, []byte(`{"reason":"photo"}`), status)
	}
	wantError(request("PUT", own, token, nil, 403), "guest_photo")
	wantError(request("DELETE", own, token, nil, 403), "guest_photo")
	if _, err = ps.SignIn(ctx, &u, "test", auth.Identity{Provider: "google", Subject: "photo-test"}); err != nil {
		t.Fatal(err)
	}
	wantError(report(400), "bad_input")
	wantError(request("PUT", own, token, make([]byte, photoLimit+1), 413), "too_big")
	wantError(request("PUT", own, token, []byte("hello"), 400), "bad_photo")

	var lobby oapi.RoomState
	read(request("POST", "/v1/rooms", token, []byte(`{"map":"city"}`), 201), &lobby)
	userVersion := func() string {
		t.Helper()
		var version string
		if err := pool.QueryRow(ctx, `SELECT xmin::text FROM users WHERE id = $1`, u.ID).Scan(&version); err != nil {
			t.Fatal(err)
		}
		return version
	}
	beforeDelete := userVersion()
	var empty oapi.Me
	read(request("DELETE", own, token, nil, 200), &empty)
	var afterDelete oapi.RoomState
	read(request("GET", "/v1/rooms/"+lobby.Code, token, nil, 200), &afterDelete)
	if empty.User.Id != u.ID || empty.User.Photo != nil || userVersion() != beforeDelete || afterDelete.Ver != lobby.Ver {
		t.Fatalf("empty delete: user %v, room version %d (was %d)", empty.User, afterDelete.Ver, lobby.Ver)
	}
	// Exercise the route-specific body limit with an incompressible PNG above 64 KiB.
	src := image.NewGray(image.Rect(0, 0, 300, 300))
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range src.Pix {
		src.Pix[i] = byte(rng.Uint32())
	}
	var pngBody bytes.Buffer
	if err := png.Encode(&pngBody, src); err != nil {
		t.Fatal(err)
	}
	if pngBody.Len() <= 64<<10 {
		t.Fatal("fixture too small")
	}
	upload := func() string {
		t.Helper()
		var me oapi.Me
		read(request("PUT", own, token, pngBody.Bytes(), 200), &me)
		if me.User.Photo == nil {
			t.Fatal("upload returned no photo")
		}
		return *me.User.Photo
	}
	checkFaces := func(want string) {
		t.Helper()
		var me oapi.Me
		var public oapi.Profile
		var state oapi.RoomState
		read(request("GET", "/v1/me", token, nil, 200), &me)
		read(request("GET", profile, "", nil, 200), &public)
		read(request("GET", "/v1/rooms/"+lobby.Code, token, nil, 200), &state)
		if len(state.Players) != 1 || state.Players[0].Id != u.ID {
			t.Fatal(state.Players)
		}
		for _, photo := range []*string{me.User.Photo, public.User.Photo, state.Players[0].Photo} {
			if want == "" && photo != nil || want != "" && (photo == nil || *photo != want) {
				t.Fatalf("unexpected face, want %q", want)
			}
		}
	}
	first := upload()
	checkFaces(first)
	jpg := request("GET", first, "", nil, 200)
	cfg, err := jpeg.DecodeConfig(jpg.Body)
	if err != nil || cfg.Width != 256 || cfg.Height != 256 || jpg.Header().Get("Content-Type") != "image/jpeg" ||
		jpg.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("served JPEG: %+v %v %v", cfg, err, jpg.Header())
	}
	report(204)
	second := upload()
	if first == second {
		t.Fatal("replacement reused the old URL")
	}
	checkFaces(second)
	request("GET", first, "", nil, 404)
	request("GET", second, "", nil, 200)
	if _, err := pool.Exec(ctx, `UPDATE users SET photo_blocked_at = now() WHERE id = $1`, u.ID); err != nil {
		t.Fatal(err)
	}
	var deleted oapi.Me
	read(request("DELETE", own, token, nil, 200), &deleted)
	if deleted.User.Photo != nil || deleted.User.Avatar != u.Avatar {
		t.Fatal(deleted.User)
	}
	request("GET", second, "", nil, 404)
	checkFaces("")
	wantError(report(400), "bad_input")

	wantError(request("PUT", own, token, pngBody.Bytes(), 403), "photo_blocked")
	if _, err := q.UnblockPhoto(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	third := upload()
	request("POST", profile+"/report", reporter, []byte(`{"reason":"name"}`), 204)
	n, err := ps.TakeDownPhoto(ctx, u.ID)
	if err != nil || n != 1 {
		t.Fatalf("photo reports closed: %d, %v", n, err)
	}
	open, err := q.OpenReports(ctx)
	if err != nil || len(open) != 1 || open[0].Reason != "name" {
		t.Fatalf("open reports: %+v %v", open, err)
	}
	request("GET", third, "", nil, 404)
	wantError(request("PUT", own, token, pngBody.Bytes(), 403), "photo_blocked")
	wantError(report(400), "bad_input")
	if _, err := q.UnblockPhoto(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	upload()
	report(204)
	open, err = q.OpenReports(ctx)
	if err != nil || len(open) != 2 {
		t.Fatalf("new photo report: %+v %v", open, err)
	}
}
