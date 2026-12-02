// KADASTR: find the mavzes that Tashkent house addresses use (decision 0031).
package places

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/paulmach/osm"

	"github.com/hakim-134/api-geo-shafaq/queries/imports"
)

type mavzePoint struct {
	name     mavzeName
	lon, lat float64
}

// Resolve relations, ways and then nodes, retaining just the geometry of
// recognized addresses. Every tagged object contributes at most one vote.
func readMavzePoints(ctx context.Context, path string) ([]mavzePoint, error) {
	type address struct {
		name mavzeName
		ways []osm.WayID
	}
	var addresses []address
	ways := make(map[osm.WayID]osm.WayNodes)
	err := scan(ctx, path, func(o osm.Object) {
		r := o.(*osm.Relation)
		name, ok := normalizeMavze(r.Tags.Find("addr:place"))
		if !ok {
			return
		}
		a := address{name: name}
		for _, m := range r.Members {
			if m.Type == osm.TypeWay && (m.Role == "outer" || m.Role == "") {
				id := osm.WayID(m.Ref)
				a.ways = append(a.ways, id)
				ways[id] = nil
			}
		}
		addresses = append(addresses, a)
	}, false, false, true)
	if err != nil {
		return nil, err
	}

	type coord struct{ lon, lat float64 }
	nodes := make(map[osm.NodeID]coord)
	err = scan(ctx, path, func(o osm.Object) {
		w := o.(*osm.Way)
		name, tagged := normalizeMavze(w.Tags.Find("addr:place"))
		if tagged {
			addresses = append(addresses, address{name, []osm.WayID{w.ID}})
		}
		if _, wanted := ways[w.ID]; !wanted && !tagged {
			return
		}
		ways[w.ID] = w.Nodes
		for _, n := range w.Nodes {
			nodes[n.ID] = coord{}
		}
	}, false, true, false)
	if err != nil {
		return nil, err
	}

	var points []mavzePoint
	add := func(name mavzeName, lon, lat float64) {
		if lon >= 69.12 && lon <= 69.43 && lat >= 41.17 && lat <= 41.40 {
			points = append(points, mavzePoint{name, lon, lat})
		}
	}
	err = scan(ctx, path, func(o osm.Object) {
		n := o.(*osm.Node)
		if _, wanted := nodes[n.ID]; wanted {
			nodes[n.ID] = coord{n.Lon, n.Lat}
		}
		if name, ok := normalizeMavze(n.Tags.Find("addr:place")); ok {
			add(name, n.Lon, n.Lat)
		}
	}, true, false, false)
	if err != nil {
		return nil, err
	}
	for _, a := range addresses {
		var sum coord
		var count int
		complete := true
		for _, id := range a.ways {
			ring := ways[id]
			if len(ring) < 2 {
				complete = false
				break
			}
			if ring[0].ID == ring[len(ring)-1].ID {
				ring = ring[:len(ring)-1]
			}
			for _, node := range ring {
				pt := nodes[node.ID]
				if pt == (coord{}) {
					complete = false
					break
				}
				sum.lon += pt.lon
				sum.lat += pt.lat
				count++
			}
		}
		if complete && count > 0 {
			add(a.name, sum.lon/float64(count), sum.lat/float64(count))
		}
	}
	return points, nil
}

func ImportMavzes(ctx context.Context, pool *pgxpool.Pool, path string) error {
	if path == "" {
		return fmt.Errorf("mavzes: -pbf is required")
	}
	points, err := readMavzePoints(ctx, path)
	if err != nil {
		return fmt.Errorf("mavzes: read addresses: %w", err)
	}
	return replaceMavzes(ctx, pool, points)
}

func replaceMavzes(ctx context.Context, pool *pgxpool.Pool, points []mavzePoint) error {
	var groups, links int
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, imports.StageMavzes); err != nil {
			return err
		}
		rows := pgx.CopyFromSlice(len(points), func(i int) ([]any, error) {
			p := points[i]
			return []any{p.name.key, p.name.Uz, p.name.Ru, p.name.En, p.lon, p.lat}, nil
		})
		columns := []string{"key", "name_uz", "name_ru", "name_en", "lon", "lat"}
		_, err := tx.CopyFrom(ctx, pgx.Identifier{"pg_temp", "mavze_points"}, columns, rows)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, imports.PrepareMavzeAssignment)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, imports.AssignMavzes).Scan(&groups, &links)
	})
	if err != nil {
		return fmt.Errorf("mavzes: replace groups: %w", err)
	}
	slog.Info("mavzes imported", "mavzes", groups, "mahallas_linked", links)
	return nil
}
