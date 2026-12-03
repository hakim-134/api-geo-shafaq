// KADASTR: SOATO mahalla import and names for decision 0023.
package places

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

const MahallaPrefix = "mahalla-"

func MahallaName(uz, ru string) Text {
	if ru == "" {
		ru = uz
	}
	return Text{Uz: uz + " mahallasi", Ru: "махалля " + ru, En: uz + " mahalla"}
}

// cleanMahallaName drops the stray quotes, dots and spaces some SOATO names start or end
// with ("”. Charog‘on"), keeping the mark of a closing o‘ or g‘ (Gulbog‘).
func cleanMahallaName(s string) string {
	stray := func(r rune) bool {
		return r == '.' || unicode.IsSpace(r) || strings.ContainsRune("\"'`‘’“”«»„ʻʼ", r)
	}
	s = strings.TrimLeftFunc(s, stray)
	name := strings.TrimRightFunc(s, stray)
	if last, _ := utf8.DecodeLastRuneInString(name); strings.HasPrefix(s[len(name):], "‘") && strings.ContainsRune("oOgG", last) {
		name += "‘"
	}
	return name
}

func ImportMahallas(ctx context.Context, pool *pgxpool.Pool, path string) error {
	if path == "" {
		return fmt.Errorf("mahallas: supply a file with -mahallas or KADASTR_MAHALLAS")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("mahallas: %w", err)
	}
	var file struct {
		Type     string
		Features []struct {
			Geometry   json.RawMessage
			Properties struct {
				Source   string
				ID       int64    `json:"soato_mahalla_id"`
				District string   `json:"district_slug"`
				Name     string   `json:"name_uz"`
				Cyrillic string   `json:"name_cyrl"`
				Area     *float64 `json:"area_km2"`
			}
		}
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return fmt.Errorf("mahallas: decode GeoJSON: %w", err)
	}
	if file.Type != "FeatureCollection" || len(file.Features) == 0 {
		return fmt.Errorf("mahallas: expected a nonempty FeatureCollection")
	}
	source := file.Features[0].Properties.Source
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// Concurrent replacements must not leave a mixture of two files.
		if _, err := tx.Exec(ctx, "LOCK TABLE mahallas IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
		q := store.New(tx)
		if err := q.DeleteMahallaSource(ctx, source); err != nil {
			return err
		}
		for i, f := range file.Features {
			p := f.Properties
			p.Name, p.Cyrillic = cleanMahallaName(p.Name), cleanMahallaName(p.Cyrillic)
			if p.Source != source || p.ID <= 0 || p.Name == "" || p.Area == nil {
				return fmt.Errorf("mahallas: incomplete properties or mixed sources on feature %d", i+1)
			}
			n, err := q.InsertMahalla(ctx, store.InsertMahallaParams{
				Source: source, Ref: strconv.FormatInt(p.ID, 10), District: p.District,
				NameUz: p.Name, NameRu: p.Cyrillic, AreaKm2: *p.Area, Geometry: string(f.Geometry),
			})
			if err != nil {
				return fmt.Errorf("mahallas: feature %d (%s): %w", p.ID, p.District, err)
			}
			if n != 1 {
				return fmt.Errorf("mahallas: feature %d has unknown district %q or empty polygon", p.ID, p.District)
			}
		}
		return nil
	})
}
