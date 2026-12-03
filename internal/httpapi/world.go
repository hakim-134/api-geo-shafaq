package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"

	"github.com/hakim-134/api-geo-shafaq/internal/httpapi/oapi"
	"github.com/hakim-134/api-geo-shafaq/internal/maps"
	"github.com/hakim-134/api-geo-shafaq/internal/places"
)

// Faces in a frame share its shape slice. Only seven drawings need PostGIS.
type worldCache struct {
	mu    sync.Mutex
	maps  map[string]oapi.PlaceMap
	faces map[string]oapi.PlaceFace
}

func (s *Server) loadWorldMap(ctx context.Context, frame places.WorldFrame) (oapi.PlaceMap, error) {
	if m, ok := s.world.maps[frame.Slug]; ok {
		return m, nil
	}
	rows, err := frame.Draw(ctx, s.q)
	if err != nil {
		return oapi.PlaceMap{}, err
	}
	if len(rows) == 0 {
		return oapi.PlaceMap{}, places.ErrNoPlace
	}

	ground := []oapi.PlaceMapGround{}
	m := oapi.PlaceMap{
		Slug: frame.Slug, Width: rows[0].Width, Height: rows[0].Height,
		Marks: []oapi.PlaceMapPoint{}, Ground: &ground,
	}
	for _, r := range rows {
		if !r.Asked {
			if r.Path != "" {
				ground = append(ground, oapi.PlaceMapGround{D: r.Path})
			}
			continue
		}
		name := text(places.NewText(r.NameUz, r.NameRu, r.NameEn))
		if continent, ok := places.FindWorldFrame(r.Slug); ok {
			name = text(continent.Name)
		}
		path := r.Path
		if path == "" {
			path = fmt.Sprintf("M%.1f %.1fh0.1v0.1z", r.Lx, r.Ly)
		}
		m.Shapes = append(m.Shapes, oapi.PlaceMapShape{
			Slug: r.Slug, Name: &name, D: path,
			Label: oapi.PlaceMapPoint{Slug: r.Slug, X: r.Lx, Y: r.Ly},
		})
	}

	if s.world.maps == nil {
		s.world.maps = make(map[string]oapi.PlaceMap)
		s.world.faces = make(map[string]oapi.PlaceFace)
	}
	s.world.maps[m.Slug] = m
	// Copy the frame's face for each subject. The immutable shapes share storage.
	face := oapi.PlaceFace{
		Frame: oapi.PlaceRef{Slug: m.Slug, Name: text(frame.Name), Map: maps.PlaceMap(m.Slug), Kind: oapi.PlaceRefKindContinent},
		Width: m.Width, Height: m.Height, Shapes: m.Shapes, Kind: oapi.PlaceFaceKindCountry,
	}
	if frame.Slug == places.WorldSlug {
		face.Frame.Kind = oapi.PlaceRefKindWorld
		face.Kind = oapi.PlaceFaceKindContinent
		whole := face
		whole.Slug, whole.Name, whole.Kind, whole.Whole = m.Slug, face.Frame.Name, oapi.PlaceFaceKindWorld, true
		s.world.faces[m.Slug] = whole
	}
	for _, sh := range m.Shapes {
		face.Slug, face.Name = sh.Slug, *sh.Name
		s.world.faces[sh.Slug] = face
	}
	return m, nil
}

// warmWorld draws the seven world maps once at start, so no player waits for PostGIS. A world
// not imported yet is simply drawn later, on the first request after the import and a restart.
func (s *Server) warmWorld() {
	for _, frame := range places.WorldFrames() {
		if _, err := s.worldMap(context.Background(), frame); err != nil {
			return
		}
	}
}

func (s *Server) worldMap(ctx context.Context, frame places.WorldFrame) (oapi.PlaceMap, error) {
	s.world.mu.Lock()
	defer s.world.mu.Unlock()
	return s.loadWorldMap(ctx, frame)
}

func (s *Server) worldFace(ctx context.Context, slug string) (oapi.PlaceFace, error) {
	s.world.mu.Lock()
	defer s.world.mu.Unlock()
	if face, ok := s.world.faces[slug]; ok {
		return face, nil
	}
	parent := places.WorldSlug
	if id, ok := strings.CutPrefix(slug, "country-"); ok {
		if len(id) != 2 {
			return oapi.PlaceFace{}, places.ErrNoPlace
		}
		area, err := s.q.WorldCountryFrame(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return oapi.PlaceFace{}, places.ErrNoPlace
		}
		if err != nil {
			return oapi.PlaceFace{}, err
		}
		parent = area
	}
	frame, ok := places.FindWorldFrame(parent)
	if !ok {
		return oapi.PlaceFace{}, places.ErrNoPlace
	}
	if _, err := s.loadWorldMap(ctx, frame); err != nil {
		return oapi.PlaceFace{}, err
	}
	face, ok := s.world.faces[slug]
	if !ok {
		return oapi.PlaceFace{}, places.ErrNoPlace
	}
	return face, nil
}

func writeWorldDrawing(w http.ResponseWriter, r *http.Request, drawing any, err error) {
	if errors.Is(err, places.ErrNoPlace) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	b, err := json.Marshal(drawing)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeCached(w, b, 86400)
}
