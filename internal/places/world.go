package places

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hakim-134/api-geo-shafaq/data"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

type WorldFrame struct {
	Slug                     string
	Name                     Text
	Projection               string
	West, South, East, North float64
}

const WorldSlug = "dunyo"

// WorldFrames returns the atlas frames in quiz catalogue order.
func WorldFrames() []WorldFrame {
	const suffix = " +datum=WGS84 +units=m +no_defs"
	return []WorldFrame{
		{WorldSlug, Text{"Dunyo", "Мир", "World"}, "+proj=eqearth +lon_0=0" + suffix, -180, -58, 180, 84},
		{"osiyo", Text{"Osiyo", "Азия", "Asia"}, "+proj=laea +lat_0=30 +lon_0=90" + suffix, 25, -12, 150, 56},
		{"yevropa", Text{"Yevropa", "Европа", "Europe"}, "+proj=laea +lat_0=52 +lon_0=15" + suffix, -25, 34, 50, 71.5},
		{"afrika", Text{"Afrika", "Африка", "Africa"}, "+proj=laea +lat_0=2 +lon_0=17" + suffix, -26, -36, 64, 38},
		{"shimoliy-amerika", Text{"Shimoliy Amerika", "Северная Америка", "North America"}, "+proj=laea +lat_0=40 +lon_0=-100" + suffix, -170, 7, -50, 84},
		{"janubiy-amerika", Text{"Janubiy Amerika", "Южная Америка", "South America"}, "+proj=laea +lat_0=-20 +lon_0=-60" + suffix, -92, -56, -30, 13},
		{"okeaniya", Text{"Okeaniya", "Океания", "Oceania"}, "+proj=laea +lat_0=-15 +lon_0=160" + suffix, 110, -48, 200, 20},
	}
}

func FindWorldFrame(slug string) (WorldFrame, bool) {
	for _, frame := range WorldFrames() {
		if frame.Slug == slug {
			return frame, true
		}
	}
	return WorldFrame{}, false
}

func (f WorldFrame) Draw(ctx context.Context, q *store.Queries) ([]store.WorldDrawingRow, error) {
	tolerance := 2.0
	if f.Slug == WorldSlug {
		tolerance = 1.5
	}
	// On the world, each continent's frame says which of a country's pieces join its tile.
	p := store.WorldDrawingParams{
		Area: f.Slug, Projection: f.Projection, Wrap: f.East > 180, Tolerance: tolerance,
		West: f.West, South: f.South, East: f.East, North: f.North,
	}
	for _, c := range WorldFrames()[1:] {
		p.Continents = append(p.Continents, c.Slug)
		p.Cwest, p.Csouth = append(p.Cwest, c.West), append(p.Csouth, c.South)
		p.Ceast, p.Cnorth = append(p.Ceast, c.East), append(p.Cnorth, c.North)
	}
	return q.WorldDrawing(ctx, p)
}

// ImportWorld atomically replaces the learning atlas from the embedded files.
func ImportWorld(ctx context.Context, pool *pgxpool.Pool) error {
	meta, err := data.World.ReadFile("world/countries.json")
	if err != nil {
		return err
	}
	type country struct {
		A2, Continent string
		Name, Capital Text
	}
	var countries []country
	if err := json.Unmarshal(meta, &countries); err != nil {
		return err
	}
	byID := make(map[string]country, len(countries))
	for _, c := range countries {
		byID[c.A2] = c
	}
	src, err := data.World.ReadFile("world/world.topojson")
	if err != nil {
		return err
	}
	features, err := decodeWorldTopology(src)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := q.ClearWorld(ctx); err != nil {
			return err
		}
		for _, f := range features {
			id := strings.ToLower(f.ID)
			c := country{Name: Text{En: f.Name}}
			if f.Kind == "q" {
				var ok bool
				c, ok = byID[id]
				if !ok {
					return fmt.Errorf("missing country metadata for %s", id)
				}
				delete(byID, id)
			}
			geom, err := json.Marshal(struct {
				Type        string           `json:"type"`
				Coordinates [][][][2]float64 `json:"coordinates"`
			}{"MultiPolygon", f.Coordinates})
			if err != nil {
				return err
			}
			err = q.InsertWorldFeature(ctx, store.InsertWorldFeatureParams{
				ID: id, Kind: f.Kind, Continent: c.Continent, NameUz: c.Name.Uz, NameRu: c.Name.Ru, NameEn: c.Name.En,
				CapitalUz: c.Capital.Uz, CapitalRu: c.Capital.Ru, CapitalEn: c.Capital.En, Geojson: string(geom),
			})
			if err != nil {
				return fmt.Errorf("import world feature %s: %w", id, err)
			}
		}
		if len(byID) > 0 {
			return fmt.Errorf("%d countries missing geometry", len(byID))
		}
		return nil
	})
}
