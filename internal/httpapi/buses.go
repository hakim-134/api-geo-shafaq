package httpapi

import (
	"encoding/json"
	"net/http"
	"sync"

	"github.com/hakim-134/api-geo-shafaq/internal/httpapi/oapi"
	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

// busDrawing is Tashkent's buses in the frame of its map: the same for everyone, drawn once
// per process.
type busDrawing struct {
	routes []places.BusRoute
	mu     sync.Mutex
	body   []byte
}

func (s *Server) busBody(r *http.Request) ([]byte, bool, error) {
	s.buses.mu.Lock()
	defer s.buses.mu.Unlock()
	if s.buses.body != nil {
		return s.buses.body, true, nil
	}
	rows, err := s.q.PlaceMapShapes(r.Context(), store.PlaceMapShapesParams{Slug: places.BusPlace, Also: []string{}})
	if err != nil || len(rows) == 0 {
		return nil, false, err
	}
	f := rows[0]
	out := oapi.BusMap{Slug: places.BusPlace, Width: f.Width, Height: f.Height, Routes: []oapi.BusRoute{}}
	frame := places.CityFrame{X0: f.X0, Y1: f.Y1, K: f.K, Width: f.Width, Height: f.Height}
	for _, d := range places.DrawBuses(s.buses.routes, frame) {
		route := oapi.BusRoute{
			Slug: d.Route.ID(), Number: d.Route.Number, D: d.D,
			Label: oapi.PlaceMapPoint{Slug: d.Route.ID(), X: d.LabelX, Y: d.LabelY},
			Box:   oapi.Frame{X: d.Box[0], Y: d.Box[1], W: d.Box[2], H: d.Box[3]},
			From:  text(d.Route.From), To: text(d.Route.To), Stops: []oapi.BusStop{},
		}
		for i, st := range d.Route.Stops {
			route.Stops = append(route.Stops, oapi.BusStop{Name: text(st.Name), X: d.Stops[i][0], Y: d.Stops[i][1]})
		}
		out.Routes = append(out.Routes, route)
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, false, err
	}
	s.buses.body = b
	return b, true, nil
}

func (s *Server) GetBusMap(w http.ResponseWriter, r *http.Request, slug string) {
	if slug != places.BusPlace || len(s.buses.routes) == 0 {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	b, ok, err := s.busBody(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	writeCached(w, b, 86400)
}
