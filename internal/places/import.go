package places

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

// The admin levels the game uses, and how much each is simplified for its drawn shape (degrees).
var levels = map[string]int{"2": 2, "3": 3, "4": 4, "6": 6}

func simplifyFor(kind string) float64 {
	switch kind {
	case "country":
		return 0.01
	case "region":
		return 0.004
	default:
		return 0.0007
	}
}

// Import reads the boundaries from an .osm.pbf extract into the places table and links each
// place to its parent. Running it again updates the same rows.
func Import(ctx context.Context, pool *pgxpool.Pool, pbf string) error {
	bounds, err := ReadBoundaries(ctx, pbf, levels)
	if err != nil {
		return fmt.Errorf("read %s: %w", pbf, err)
	}
	Log(bounds)

	q := store.New(pool)
	slugs := map[string]bool{}
	saved := 0
	for _, b := range bounds {
		if b.Level == 2 && b.Tags.Find("ISO3166-1") != "UZ" {
			continue
		}
		if iso := b.Tags.Find("ISO3166-2"); iso != "" && !strings.HasPrefix(iso, "UZ-") {
			continue // a neighbour's region that came in with the shared border
		}
		uz, ru, en := b.Names()
		if uz == "" || len(b.Lines) == 0 {
			continue
		}
		kind := b.Kind()
		slug := Slug(uz)
		if kind == "country" {
			slug = "uzbekistan"
		}
		if slugs[slug] {
			slug += "-" + strconv.FormatInt(b.OSMID, 10)
		}
		uz = FixUz(slug, uz)
		if en == "" {
			en = uz
		}
		en = CleanEn(kind, uz, en)
		if ru == "" {
			ru = uz
		}
		_, err := q.UpsertPlace(ctx, store.UpsertPlaceParams{
			Kind: kind, Slug: slug, NameUz: uz, NameRu: ru, NameEn: en,
			OsmID: &b.OSMID, Geojson: b.GeoJSON(), Simplify: simplifyFor(kind),
		})
		if err != nil {
			// a boundary cut by the extract's edge has no closed ring; it is a neighbour's
			slog.Debug("place skipped", "osm", b.OSMID, "name", uz, "err", err)
			continue
		}
		slugs[slug] = true
		saved++
	}
	slog.Info("places saved", "n", saved)

	dropped, err := q.DeletePlacesOutside(ctx)
	if err != nil {
		return err
	}
	slog.Info("places outside Uzbekistan dropped", "n", dropped)
	if err := q.LinkPlaceParents(ctx); err != nil {
		return err
	}
	counts, err := q.CountPlaces(ctx)
	if err != nil {
		return err
	}
	for _, c := range counts {
		slog.Info("places", "kind", c.Kind, "n", c.N)
	}
	return nil
}
