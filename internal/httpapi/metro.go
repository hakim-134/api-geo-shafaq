package httpapi

import (
	"encoding/json"
	"net/http"
	"sync"

	"github.com/hakim-134/api-geo-shafaq/internal/httpapi/oapi"
	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

type metroDrawing struct {
	network *places.MetroNetwork
	mu      sync.Mutex
	body    []byte
}

func (s *Server) metroBody(r *http.Request) ([]byte, bool, error) {
	s.metro.mu.Lock()
	defer s.metro.mu.Unlock()
	if s.metro.body != nil {
		return s.metro.body, true, nil
	}
	rows, err := s.q.PlaceMapShapes(r.Context(), store.PlaceMapShapesParams{Slug: places.MetroPlace, Also: []string{}})
	if err != nil || len(rows) == 0 {
		return nil, false, err
	}
	f := rows[0]
	frame := places.CityFrame{X0: f.X0, Y1: f.Y1, K: f.K, Width: f.Width, Height: f.Height}
	out := oapi.MetroMap{Slug: places.MetroPlace, Width: f.Width, Height: f.Height, Meetings: s.metro.network.Meetings}
	for _, d := range places.DrawMetro(s.metro.network, frame) {
		line := oapi.MetroLine{
			Slug: oapi.MetroLineSlug(d.Line.Slug), Name: text(d.Line.Name), Colour: d.Line.Colour, D: d.D,
			Box: oapi.Frame{X: d.Box[0], Y: d.Box[1], W: d.Box[2], H: d.Box[3]},
		}
		for i, st := range d.Line.Stations {
			line.Stations = append(line.Stations, oapi.MetroStation{Slug: st.Slug, Name: text(st.Name), X: d.Stations[i][0], Y: d.Stations[i][1]})
		}
		out.Lines = append(out.Lines, line)
	}
	body, err := json.Marshal(out)
	if err != nil {
		return nil, false, err
	}
	s.metro.body = body
	return body, true, nil
}

func (s *Server) GetMetroMap(w http.ResponseWriter, r *http.Request, slug string) {
	if slug != places.MetroPlace || len(s.metro.network.Lines) == 0 {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	body, ok, err := s.metroBody(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	writeCached(w, body, 86400)
}
