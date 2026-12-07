package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hakim-134/api-geo-shafaq/internal/httpapi/oapi"
	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/room"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

// Saved quiz races (P1111 3.6): a race is written once when it ends (internal/room/race.go) and
// never changes, so friends can go over it afterwards.

// GetRace is public: anyone with the link sees the race.
func (s *Server) GetRace(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	ctx := r.Context()
	race, err := s.q.GetRace(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	rows, err := s.q.RaceRacers(ctx, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	ref, err := s.raceQuizRef(ctx, race.Quiz, race.Topic, race.Area, race.Size, race.Kind)
	if err != nil {
		fail(w, r, err)
		return
	}
	out := oapi.Race{
		Id: race.ID, Quiz: ref, Room: race.RoomCode, StartedAt: race.StartedAt, Questions: race.Questions,
		Racers: make([]oapi.RaceRacer, len(rows)),
	}
	for i, row := range rows {
		times := make([]int, len(row.Times))
		for j, ms := range row.Times {
			times[j] = int(ms)
		}
		out.Racers[i] = oapi.RaceRacer{
			Player: publicUser(row.User), Seat: int(row.Seat), Place: int(row.Place), Rights: int(row.Rights), Ms: int(row.Ms),
			Done: row.Done, Picks: row.Picks, Times: times,
		}
		if row.PrevMs >= 0 {
			out.Racers[i].Previous = &oapi.RacePrevious{Rights: int(row.PrevRights), Ms: int(row.PrevMs)}
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeCached(w, b, 600) // the race never changes; names and avatars may
}

func (s *Server) ListMyRaces(w http.ResponseWriter, r *http.Request, params oapi.ListMyRacesParams) {
	u := s.player(w, r)
	if u == nil {
		return
	}
	ctx := r.Context()
	limit, offset := 10, 0
	if params.Limit != nil && *params.Limit >= 1 && *params.Limit <= 50 {
		limit = *params.Limit
	}
	if params.Page != nil && *params.Page > 1 {
		offset = min(*params.Page-1, math.MaxInt32/limit) * limit
	}
	rows, err := s.q.MyRaces(ctx, store.MyRacesParams{UserID: u.ID, Lim: int32(limit), Off: int32(offset)})
	if err != nil {
		fail(w, r, err)
		return
	}
	total, err := s.q.CountMyRaces(ctx, u.ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	others := map[uuid.UUID][]oapi.PublicUser{}
	if len(ids) > 0 {
		os, err := s.q.RaceOthers(ctx, store.RaceOthersParams{RaceIds: ids, UserID: u.ID})
		if err != nil {
			fail(w, r, err)
			return
		}
		for _, o := range os {
			others[o.RaceID] = append(others[o.RaceID], publicUser(o.User))
		}
	}
	page := oapi.RacePage{Races: make([]oapi.RaceListItem, len(rows)), Total: int(total)}
	for i, row := range rows {
		ref, err := s.raceQuizRef(ctx, row.Quiz, row.Topic, row.Area, row.Size, row.Kind)
		if err != nil {
			fail(w, r, err)
			return
		}
		page.Races[i] = oapi.RaceListItem{
			Id: row.ID, Quiz: ref, StartedAt: row.StartedAt, Players: int(row.Players), Others: orNone(others[row.ID]),
			Place: int(row.Place), Rights: int(row.Rights), Ms: int(row.Ms),
		}
	}
	writeJSON(w, http.StatusOK, page)
}

// raceQuizRef is a saved race's quiz with its area's own name, as the area's drawing names it:
// a world frame's (the world, a continent), else the place's (Uzbekistan, a region, a district,
// Tashkent; KADASTR: the district of a mahallas or mavzes quiz).
func (s *Server) raceQuizRef(ctx context.Context, id, topic, area string, size int32, kind string) (oapi.RaceQuizRef, error) {
	ref := oapi.RaceQuizRef{Id: id, Topic: oapi.RaceQuizRefTopic(topic), Size: int(size), Kind: oapi.RaceQuizRefKind(kind)}
	ref.Area.Slug = area
	ref.Area.Name = text(places.NewText(area, "", "")) // a place gone since
	if frame, ok := places.FindWorldFrame(area); ok {
		ref.Area.Name = text(frame.Name)
		return ref, nil
	}
	t, err := s.places.Get(ctx)
	if err != nil {
		return ref, err
	}
	if p := t.Get(area); p != nil {
		ref.Area.Name = text(p.Name)
	}
	return ref, nil
}

func previousOut(p *room.Previous) *oapi.RacePrevious {
	if p == nil {
		return nil
	}
	return &oapi.RacePrevious{Rights: p.Rights, Ms: p.Ms}
}

// orNone is a slice that is never JSON null.
func orNone[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
