// KADASTR: the mavzes of data/mavzes/mavzes.tsv grouping whole mahallas, and the hints
// linking the two (decision 0031).
package places

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hakim-134/api-geo-shafaq/data"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

const MavzePrefix = "mavze-"

const mavzeHeader = "district\tmahalla\tmavze_uz\tmavze_ru\tkind\tsource"

var mavzeKinds = []string{"kvartal", "mavze", "massiv", "daha", "area", "shaharcha", "qishloq"}

// A mavze groups a district's mahallas under one name, in file order.
type mavze struct {
	district, key, uz, ru, kind string
	rows                        []mavzeRow
}

type mavzeRow struct {
	line    int
	mahalla string
}

// mahallaKey finds a district's mahalla by name, whichever marks its o‘ and g‘ are written
// with, and whether or not its stray SOATO marks are cleaned yet.
type mahallaKey struct{ district, name string }

func mahallaKeyOf(district, name string) mahallaKey {
	return mahallaKey{district, CleanUz(cleanMahallaName(name))}
}

// parseMavzes reads one row per mahalla. Within a district, rows for a name slug must
// agree on spelling and kind. An empty mavze_ru takes another group member's, else the Uzbek name.
func parseMavzes(file string) ([]*mavze, error) {
	var out []*mavze
	type mavzeGroup struct{ district, slug string }
	groups := make(map[mavzeGroup]*mavze)
	districtCount := make(map[string]int)
	seen := make(map[mahallaKey]int)
	header := false
	for i, line := range strings.Split(file, "\n") {
		n := i + 1
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !header {
			if line != mavzeHeader {
				return nil, fmt.Errorf("line %d: header %q, want %q", n, line, mavzeHeader)
			}
			header = true
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 6 {
			return nil, fmt.Errorf("line %d: %d columns, want 6", n, len(f))
		}
		for j := range f {
			f[j] = strings.TrimSpace(f[j])
		}
		district, mahalla, uz, ru, kind := f[0], f[1], f[2], f[3], f[4]
		key := Slug(uz)
		if district == "" || mahalla == "" || key == "" {
			return nil, fmt.Errorf("line %d: district, mahalla and mavze_uz are required", n)
		}
		if !slices.Contains(mavzeKinds, kind) {
			return nil, fmt.Errorf("line %d: kind %q is not one of %s", n, kind, strings.Join(mavzeKinds, ", "))
		}
		if first, ok := seen[mahallaKeyOf(district, mahalla)]; ok {
			return nil, fmt.Errorf("line %d: %s in %s already has its mavze on line %d", n, mahalla, district, first)
		}
		seen[mahallaKeyOf(district, mahalla)] = n
		group := mavzeGroup{district, key}
		m := groups[group]
		if m == nil {
			m = &mavze{district: district, key: key, uz: uz, kind: kind}
			groups[group] = m
			districtCount[key]++
			out = append(out, m)
		}
		if uz != m.uz || kind != m.kind || ru != "" && m.ru != "" && ru != m.ru {
			return nil, fmt.Errorf("line %d: %q %q %s differs from line %d's %q %q %s, the same mavze",
				n, uz, ru, kind, m.rows[0].line, m.uz, m.ru, m.kind)
		}
		m.ru = cmp.Or(m.ru, ru)
		m.rows = append(m.rows, mavzeRow{n, mahalla})
	}
	if !header {
		return nil, fmt.Errorf("no header line %q", mavzeHeader)
	}
	for _, m := range out {
		if districtCount[m.key] > 1 {
			m.key += "-" + strings.TrimSuffix(m.district, "-tumani")
		}
		m.ru = cmp.Or(m.ru, m.uz)
	}
	return out, nil
}

type linkedMavze struct {
	*mavze
	districtID int64
	mahallas   []store.MahallaNamesRow
}

// linkMavzes finds each mahalla in its mavze's district. Unmatched or ambiguous rows are
// skipped with a warning. A mavze with no matched mahallas is left out.
func linkMavzes(mavzes []*mavze, mahallas []store.MahallaNamesRow) (out []linkedMavze, skipped int) {
	byName := make(map[mahallaKey][]store.MahallaNamesRow)
	for _, m := range mahallas {
		k := mahallaKeyOf(m.District, m.NameUz)
		byName[k] = append(byName[k], m)
	}
	for _, v := range mavzes {
		l := linkedMavze{mavze: v}
		for _, r := range v.rows {
			found := byName[mahallaKeyOf(v.district, r.mahalla)]
			if len(found) != 1 {
				slog.Warn("mavzes: row skipped, no single mahalla of that name",
					"line", r.line, "district", v.district, "mahalla", r.mahalla, "mavze", v.uz, "matches", len(found))
				skipped++
				continue
			}
			l.mahallas = append(l.mahallas, found[0])
		}
		if len(l.mahallas) > 0 {
			l.districtID = l.mahallas[0].DistrictID
			out = append(out, l)
		}
	}
	return out, skipped
}

// ImportMavzes replaces every mavze and link with those of data/mavzes/mavzes.tsv.
func ImportMavzes(ctx context.Context, pool *pgxpool.Pool) error {
	return importMavzes(ctx, pool, data.Mavzes)
}

func importMavzes(ctx context.Context, pool *pgxpool.Pool, file string) error {
	mavzes, err := parseMavzes(file)
	if err != nil {
		return fmt.Errorf("mavzes.tsv: %w", err)
	}
	var linked []linkedMavze
	var links, skipped int
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// The mahallas stay as they are while named, and two imports never mix.
		_, err := tx.Exec(ctx, "LOCK TABLE mahallas IN SHARE MODE; LOCK TABLE mavzes IN SHARE ROW EXCLUSIVE MODE")
		if err != nil {
			return err
		}
		q := store.New(tx)
		if err := q.DeleteMavzes(ctx); err != nil {
			return err
		}
		mahallas, err := q.MahallaNames(ctx)
		if err != nil {
			return err
		}
		linked, skipped = linkMavzes(mavzes, mahallas)
		for _, v := range linked {
			err := q.InsertMavze(ctx, store.InsertMavzeParams{
				Key: v.key, DistrictID: v.districtID, NameUz: v.uz, NameRu: v.ru, NameEn: v.uz, Kind: v.kind,
			})
			if err != nil {
				return fmt.Errorf("%s: %w", v.uz, err)
			}
			for _, m := range v.mahallas {
				err := q.InsertMavzeMahalla(ctx, store.InsertMavzeMahallaParams{MavzeKey: v.key, Source: m.Source, Ref: m.Ref})
				if err != nil {
					return fmt.Errorf("%s, %s: %w", v.uz, m.NameUz, err)
				}
				links++
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("mavzes: %w", err)
	}
	slog.Info("mavzes imported", "mavzes", len(linked), "mahallas_linked", links, "rows_skipped", skipped)
	return nil
}

func MavzeNameHint(mahallaUz, uz, ru, en string) *Text {
	if uz == "" || strings.Contains(strings.ToLower(mahallaUz), strings.ToLower(uz)) {
		return nil
	}
	t := NewText(uz, ru, en)
	return &t
}

func MavzeMemberHint(uz, ru []string) *Text {
	if len(uz) == 1 {
		t := MahallaName(uz[0], ru[0])
		return &t
	}
	join := func(names []string, and string) string {
		return strings.Join(names[:len(names)-1], ", ") + and + names[len(names)-1]
	}
	return &Text{Uz: join(uz, " va ") + " mahallalari", Ru: "махалли " + join(ru, " и "), En: join(uz, " and ") + " mahallas"}
}
