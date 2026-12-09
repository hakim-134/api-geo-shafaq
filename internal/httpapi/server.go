// Package httpapi is the HTTP side of the API. The routes and types come from
// api/openapi.yaml (oapi-codegen, package oapi); this package fills them in.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/hakim-134/api-geo-shafaq/internal/auth"
	"github.com/hakim-134/api-geo-shafaq/internal/barg"
	"github.com/hakim-134/api-geo-shafaq/internal/config"
	"github.com/hakim-134/api-geo-shafaq/internal/game"
	"github.com/hakim-134/api-geo-shafaq/internal/httpapi/oapi"
	"github.com/hakim-134/api-geo-shafaq/internal/kv"
	"github.com/hakim-134/api-geo-shafaq/internal/learn"
	"github.com/hakim-134/api-geo-shafaq/internal/maps"
	"github.com/hakim-134/api-geo-shafaq/internal/match"
	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/players"
	"github.com/hakim-134/api-geo-shafaq/internal/provider"
	"github.com/hakim-134/api-geo-shafaq/internal/room"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

type Server struct {
	strangers bool
	queue     match.Queue
	db        *pgxpool.Pool
	valkey    *redis.Client
	q         *store.Queries
	players   *players.Service
	learn     *learn.Service
	games     *game.Service
	catalog   *maps.Catalog
	places    *places.Cache
	demo      provider.Demo
	limit     kv.Limiter
	version   string
	bot       *telegramBot
	google    *auth.Google
	rooms     *room.Hub
	origins   Origins
	publicURL string // how browsers reach this API; empty on the laptop

	livePages pageCount
	mapCache  mapCache
	world     worldCache
	faces     faceCache
	buses     busDrawing
	metro     metroDrawing
	mahallas  sync.Map // KADASTR: decision 0023. District slug and face kind to *mahallaDrawing.

	cookieName   string
	cookieSecure bool
	cookieDomain string
	sessionTTL   time.Duration
	trustProxy   bool
}

type Deps struct {
	Config  config.Config
	DB      *pgxpool.Pool
	Valkey  *redis.Client
	Players *players.Service
	Games   *game.Service
	Catalog *maps.Catalog
	Places  *places.Cache
	Demo    provider.Demo
	Rooms   *room.Hub
	// WarmWorld draws the world's maps in the background at start (the first takes seconds).
	WarmWorld bool
	// Buses are Tashkent's routes; nil means the embedded data/buses/buses.json.
	Buses []places.BusRoute
	// Metro is Tashkent's network; nil selects the embedded data/metro/metro.json.
	Metro *places.MetroNetwork
}

// New builds the API's handler: the generated routes, wrapped in the middleware.
func New(d Deps) http.Handler {
	s := &Server{
		strangers: d.Config.Strangers,
		db:        d.DB, valkey: d.Valkey, q: store.New(d.DB), players: d.Players, games: d.Games,
		catalog: d.Catalog, places: d.Places, demo: d.Demo, limit: kv.Limiter{C: d.Valkey}, version: d.Config.Version,
		cookieName: "sg_session", cookieSecure: d.Config.CookieSecure, cookieDomain: d.Config.CookieDomain,
		sessionTTL: d.Config.SessionTTL, trustProxy: d.Config.TrustProxy,
		bot:    &telegramBot{token: d.Config.TelegramBotToken, client: &http.Client{Timeout: 10 * time.Second}},
		google: &auth.Google{ClientID: d.Config.GoogleClientID},
		rooms:  d.Rooms, publicURL: d.Config.PublicURL,
	}
	s.buses.routes = d.Buses
	if s.buses.routes == nil {
		s.buses.routes = places.Buses()
	}
	s.metro.network = d.Metro
	if s.metro.network == nil {
		s.metro.network = places.Metro()
	}
	s.learn = learn.New(d.DB, s.buses.routes, s.metro.network)
	origins := Origins(d.Config.WebOrigins)
	s.origins = origins
	if d.WarmWorld {
		go s.warmWorld()
	}
	if s.rooms != nil {
		s.rooms.Encode = s.encodeRoom
		s.rooms.Quizzes = s.learn // a room races at O‘rganish's quizzes
	}
	mux := http.NewServeMux()
	oapi.HandlerWithOptions(s, oapi.StdHTTPServerOptions{
		BaseRouter: mux,
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			writeError(w, http.StatusBadRequest, "bad_input") // a malformed path or query
		},
	})
	var h http.Handler = recordRoute(mux)
	h = s.withUser(h)
	h = origins.guardWrites(h)
	h = origins.cors(h)
	h = observe(h)
	ordinary := http.MaxBytesHandler(h, 64<<10)
	upload := http.MaxBytesHandler(h, photoLimit)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && r.URL.Path == "/v1/me/photo" {
			upload.ServeHTTP(w, r)
			return
		}
		ordinary.ServeHTTP(w, r)
	})
}

// ---------- responses ----------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeCached sends a JSON answer that is the same for everyone, for browsers to keep a while.
func writeCached(w http.ResponseWriter, b []byte, maxAgeSec int) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age="+strconv.Itoa(maxAgeSec))
	_, _ = w.Write(b)
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, oapi.Error{Code: code})
}

var errBanned = errors.New("banned")

// fail maps the services' errors to HTTP answers with their stable codes.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusInternalServerError
	code := "internal"
	switch {
	case errors.Is(err, learn.ErrNotFound), errors.Is(err, game.ErrNotFound), errors.Is(err, maps.ErrNotFound), errors.Is(err, players.ErrNotFound), errors.Is(err, barg.ErrNoItem):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, learn.ErrBadInput), errors.Is(err, game.ErrBadInput), errors.Is(err, players.ErrBadAvatar), errors.Is(err, players.ErrBadPrefs), errors.Is(err, barg.ErrNotWearable),
		errors.Is(err, maps.ErrBadMix):
		status, code = http.StatusBadRequest, "bad_input"
	case errors.Is(err, players.ErrBadName):
		status, code = http.StatusBadRequest, "bad_name"
	case errors.Is(err, players.ErrLastIdentity):
		status, code = http.StatusConflict, "last_identity"
	case errors.Is(err, auth.ErrBadLogin):
		status, code = http.StatusUnauthorized, "bad_login"
	case errors.Is(err, barg.ErrNotEnough), errors.Is(err, barg.ErrNotOwned):
		status, code = http.StatusConflict, err.Error()
	case errors.Is(err, game.ErrWrongPhase), errors.Is(err, game.ErrGameOver), errors.Is(err, game.ErrTooFar),
		errors.Is(err, game.ErrNoHints), errors.Is(err, game.ErrTooManyFails):
		status, code = http.StatusConflict, err.Error()
	case errors.Is(err, game.ErrNoPanorama), errors.Is(err, game.ErrDailyCap):
		status, code = http.StatusServiceUnavailable, err.Error()
	case errors.Is(err, room.ErrNotFound):
		status, code = http.StatusNotFound, err.Error()
	case errors.Is(err, room.ErrFull), errors.Is(err, room.ErrDuelTwo):
		status, code = http.StatusConflict, err.Error()
	case errors.Is(err, room.ErrKicked), errors.Is(err, room.ErrNotHost), errors.Is(err, room.ErrNotInRoom):
		status, code = http.StatusForbidden, err.Error()
	case errors.Is(err, players.ErrBadPhoto):
		status, code = http.StatusBadRequest, err.Error()
	case errors.Is(err, errBanned), errors.Is(err, players.ErrGuestPhoto), errors.Is(err, players.ErrPhotoBlocked):
		status, code = http.StatusForbidden, err.Error()
	case errors.Is(err, room.ErrTooManyRooms):
		status, code = http.StatusServiceUnavailable, err.Error()
	case errors.Is(err, context.Canceled):
		return // the player went away
	}
	if status == http.StatusInternalServerError {
		slog.ErrorContext(r.Context(), "request failed", "route", r.Pattern, "err", err)
	}
	writeError(w, status, code)
}

func decode(r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v) == nil
}

// player returns the session's user, or answers 401.
func (s *Server) player(w http.ResponseWriter, r *http.Request) *store.User {
	u := userFrom(r.Context())
	if u == nil {
		writeError(w, http.StatusUnauthorized, "no_session")
	}
	return u
}

// allow applies a rate limit, answering 429 when it is used up.
func (s *Server) allow(w http.ResponseWriter, r *http.Request, key string, limit int, window time.Duration) bool {
	if s.limit.Allow(r.Context(), key, limit, window) {
		return true
	}
	w.Header().Set("Retry-After", "60")
	writeError(w, http.StatusTooManyRequests, "rate_limited")
	return false
}

func (s *Server) setSession(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName, Value: token, Path: "/", Domain: s.cookieDomain,
		MaxAge: int(s.sessionTTL.Seconds()), HttpOnly: true, Secure: s.cookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

var _ oapi.ServerInterface = (*Server)(nil)
