package httpapi

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hakim-134/api-geo-shafaq/internal/httpapi/oapi"
	"github.com/hakim-134/api-geo-shafaq/internal/match"
	"github.com/hakim-134/api-geo-shafaq/internal/room"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

func (s *Server) matchPlayer(w http.ResponseWriter, r *http.Request) *store.User {
	if !s.strangers {
		writeError(w, http.StatusForbidden, "strangers_off")
		return nil
	}
	u := s.player(w, r)
	if u == nil || !s.allow(w, r, "match:"+u.ID.String(), 90, time.Minute) {
		return nil
	}
	return u
}

func (s *Server) LeaveMatch(w http.ResponseWriter, r *http.Request) {
	u := s.matchPlayer(w, r)
	if u == nil {
		return
	}
	s.queue.Leave(u.ID)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) FindMatch(w http.ResponseWriter, r *http.Request) {
	u := s.matchPlayer(w, r)
	if u == nil {
		return
	}
	if u.BannedAt != nil {
		fail(w, r, errBanned)
		return
	}
	var req oapi.MatchRequest
	if !decode(r, &req) || !req.Kind.Valid() {
		writeError(w, 400, "bad_input")
		return
	}
	slug := "uzbekistan"
	if req.Kind == oapi.Rated {
		if u.Guest {
			writeError(w, 403, "sign_in")
			return
		}
	} else {
		if req.Place == nil || *req.Place == "" {
			writeError(w, 400, "bad_input")
			return
		}
		slug = *req.Place
	}
	m, err := s.catalog.Get(r.Context(), slug)
	if err != nil {
		fail(w, r, err)
		return
	}
	if m.Private {
		writeError(w, 404, "not_found")
		return
	}
	var providers []string
	if req.Providers != nil {
		providers = *req.Providers
		slices.Sort(providers)
		providers = slices.Compact(providers)
		for _, name := range providers {
			if _, ok := s.games.Reg.Get(name); !ok {
				writeError(w, 400, "bad_input")
				return
			}
		}
	}
	e := match.Entry{Key: match.Key{Kind: string(req.Kind), Place: m.Slug, Providers: strings.Join(providers, ",")}, Who: who(u), Rating: u.Rating}
	st, err := s.queue.Poll(r.Context(), e, s.rooms.ActiveMatch, func(ctx context.Context, a, b match.Entry) (string, error) {
		stranger := room.Stranger{Kind: a.Key.Kind, Queued: map[uuid.UUID]time.Time{a.Who.ID: a.Joined, b.Who.ID: b.Joined}}
		if req.Kind == oapi.Fun {
			stranger.Place = m.Slug
		}
		return s.rooms.CreateMatch(ctx, stranger, m, providers, a.Who, b.Who)
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	out := oapi.MatchStatus{Status: oapi.Waiting, Waited: int(st.Wait.Milliseconds()), Others: st.Others}
	if st.Code != "" {
		out.Status, out.Room = oapi.Matched, &st.Code
	}
	writeJSON(w, 200, out)
}

func accountRating(u store.User) *oapi.Rating {
	return &oapi.Rating{Value: int(u.Rating), Duels: int(u.RatedDuels)}
}

func (s *Server) GetRatings(w http.ResponseWriter, r *http.Request) {
	id := uuid.Nil
	if u := userFrom(r.Context()); u != nil && !u.Guest {
		id = u.ID
	}
	rows, err := s.q.RatingTable(r.Context(), id)
	if err != nil {
		fail(w, r, err)
		return
	}
	out := oapi.Ratings{Top: []oapi.RatingRow{}}
	for _, row := range rows {
		user := publicUser(row.User)
		entry := oapi.RatingRow{Rank: int(row.Place), User: user, Rating: *user.Rating}
		if row.InTop {
			out.Top = append(out.Top, entry)
		}
		if row.User.ID == id {
			out.You = &entry
		}
	}
	writeJSON(w, 200, out)
}
