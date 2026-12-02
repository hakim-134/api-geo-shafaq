// KADASTR: decisions 0023 and 0031. District drawings serve mahalla and mavze maps and faces.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/hakim-134/api-geo-shafaq/internal/httpapi/oapi"
	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

type mahallaDrawing struct {
	body  []byte
	face  oapi.PlaceFace // shared frame and paths; each request fills in the slug and name
	names map[string]oapi.Text
}

func (s *Server) districtDrawing(ctx context.Context, slug string, kind oapi.PlaceFaceKind) (*mahallaDrawing, error) {
	cacheKey := struct {
		District string
		Kind     oapi.PlaceFaceKind
	}{slug, kind}
	if entry, ok := s.mahallas.Load(cacheKey); ok {
		return entry.(*mahallaDrawing), nil
	}
	mavzes := kind == oapi.PlaceFaceKindMavze
	parent, err := s.q.MahallaParent(ctx, store.MahallaParentParams{District: slug, Mavzes: mavzes})
	if err != nil {
		return nil, err
	}
	params := store.PlaceMapShapesParams{Slug: parent.Slug, Also: []string{}}
	if parent.Slug == "toshkent-viloyati" {
		params.Also = []string{"toshkent"}
	}
	parts, err := s.q.PlaceMapShapes(ctx, params)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(parts, func(p store.PlaceMapShapesRow) bool { return p.Slug == slug })
	if i < 0 {
		return nil, pgx.ErrNoRows
	}
	p := parts[i]
	args := store.MahallaShapesParams{District: slug, Xmin: p.Xmin, Xmax: p.Xmax, Ymin: p.Ymin, Ymax: p.Ymax, Coverage: true, Mavzes: mavzes}
	rows, err := s.q.MahallaShapes(ctx, args)
	if err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "coverage simplification failed, retrying district drawing", "district", slug, "err", err)
		args.Coverage = false
		rows, err = s.q.MahallaShapes(ctx, args)
	}
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, pgx.ErrNoRows
	}
	f := rows[0]
	out := oapi.MahallaMap{Slug: slug, Width: f.Width, Height: f.Height,
		At: oapi.Frame{X: (f.X0 - p.X0) * p.K, Y: (p.Y1 - f.Y1) * p.K, W: f.W * p.K, H: f.H * p.K}}
	district := places.Place{Slug: slug, Kind: parent.Kind, Name: places.NewText(parent.NameUz, parent.NameRu, parent.NameEn)}
	d := &mahallaDrawing{names: make(map[string]oapi.Text, len(rows)), face: oapi.PlaceFace{
		Width: f.Width, Height: f.Height, Frame: *placeRef(&district), Kind: kind,
	}}
	for _, row := range rows {
		id := places.MahallaPrefix + row.Ref
		name := places.MahallaName(row.NameUz, row.NameRu)
		hint := places.MavzeNameHint(row.NameUz, row.HintUz, row.HintRu, row.HintEn)
		if row.IsMavze {
			id = places.MavzePrefix + row.Ref
			name = places.NewText(row.NameUz, row.NameRu, row.NameEn)
			hint = places.MavzeMemberHint(row.MembersUz, row.MembersRu)
		}
		label := oapi.PlaceMapPoint{Slug: id, X: row.Lx, Y: row.Ly}
		out.Shapes = append(out.Shapes, oapi.MahallaShape{Slug: id, D: row.D, Label: label, Name: text(name), Hint: textPtr(hint)})
		d.face.Shapes = append(d.face.Shapes, oapi.PlaceMapShape{Slug: id, D: row.D, Label: label})
		d.names[id] = text(name)
	}
	d.body, err = json.Marshal(out)
	if err != nil {
		return nil, err
	}
	entry, _ := s.mahallas.LoadOrStore(cacheKey, d)
	return entry.(*mahallaDrawing), nil
}

func mahallaError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	fail(w, r, err)
}

func (s *Server) GetMahallaMap(w http.ResponseWriter, r *http.Request, slug string) {
	s.writeDistrictDrawing(w, r, slug, oapi.PlaceFaceKindMahalla)
}

func (s *Server) GetMavzeMap(w http.ResponseWriter, r *http.Request, slug string) {
	s.writeDistrictDrawing(w, r, slug, oapi.PlaceFaceKindMavze)
}

func (s *Server) writeDistrictDrawing(w http.ResponseWriter, r *http.Request, slug string, kind oapi.PlaceFaceKind) {
	d, err := s.districtDrawing(r.Context(), slug, kind)
	if err != nil {
		mahallaError(w, r, err)
		return
	}
	writeCached(w, d.body, 86400)
}

func (s *Server) learningFace(w http.ResponseWriter, r *http.Request, ref string, kind oapi.PlaceFaceKind) {
	lookup := s.q.MahallaDistrict
	slug := places.MahallaPrefix + ref
	if kind == oapi.PlaceFaceKindMavze {
		lookup = s.q.MavzeDistrict
		slug = places.MavzePrefix + ref
	}
	district, err := lookup(r.Context(), ref)
	if err != nil {
		mahallaError(w, r, err)
		return
	}
	d, err := s.districtDrawing(r.Context(), district, kind)
	if err != nil {
		mahallaError(w, r, err)
		return
	}
	face := d.face
	face.Slug = slug
	name, ok := d.names[face.Slug]
	if !ok {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	face.Name = name
	body, err := json.Marshal(face)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeCached(w, body, 86400)
}
