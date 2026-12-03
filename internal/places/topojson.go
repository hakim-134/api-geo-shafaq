package places

import (
	"encoding/json"
	"fmt"
	"slices"
)

type worldFeature struct {
	ID, Kind, Name string
	Coordinates    [][][][2]float64 // MultiPolygon, including interior rings
}

// decodeWorldTopology expands the quantized arcs once. A negative reference i
// traverses arc ^i backwards. Adjacent arcs share their joining coordinate.
func decodeWorldTopology(src []byte) ([]worldFeature, error) {
	var topo struct {
		Type      string
		Transform struct{ Scale, Translate [2]float64 }
		Arcs      [][][2]int
		Objects   map[string]struct {
			Type       string
			Geometries []struct {
				Type       string
				Properties struct{ ID, Kind, Name string }
				Arcs       json.RawMessage
			}
		}
	}
	if err := json.Unmarshal(src, &topo); err != nil {
		return nil, err
	}
	if topo.Type != "Topology" || topo.Transform.Scale[0] == 0 || topo.Transform.Scale[1] == 0 {
		return nil, fmt.Errorf("expected a quantized Topology")
	}
	arcs := make([][][2]float64, len(topo.Arcs))
	for i, deltas := range topo.Arcs {
		var x, y int
		for _, delta := range deltas {
			x += delta[0]
			y += delta[1]
			arcs[i] = append(arcs[i], [2]float64{
				float64(x)*topo.Transform.Scale[0] + topo.Transform.Translate[0],
				float64(y)*topo.Transform.Scale[1] + topo.Transform.Translate[1],
			})
		}
	}
	var features []worldFeature
	for _, obj := range topo.Objects {
		if obj.Type != "GeometryCollection" {
			return nil, fmt.Errorf("unexpected object %q", obj.Type)
		}
		for _, g := range obj.Geometries {
			var polys [][][]int
			switch g.Type {
			case "Polygon":
				polys = make([][][]int, 1)
				if err := json.Unmarshal(g.Arcs, &polys[0]); err != nil {
					return nil, err
				}
			case "MultiPolygon":
				if err := json.Unmarshal(g.Arcs, &polys); err != nil {
					return nil, err
				}
			default:
				return nil, fmt.Errorf("unsupported geometry %q", g.Type)
			}
			f := worldFeature{ID: g.Properties.ID, Kind: g.Properties.Kind, Name: g.Properties.Name}
			for _, poly := range polys {
				var rings [][][2]float64
				for _, refs := range poly {
					ring, err := topologyRing(arcs, refs)
					if err != nil {
						return nil, fmt.Errorf("%s: %w", f.ID, err)
					}
					rings = append(rings, ring)
				}
				f.Coordinates = append(f.Coordinates, rings)
			}
			features = append(features, f)
		}
	}
	return features, nil
}

func topologyRing(arcs [][][2]float64, refs []int) ([][2]float64, error) {
	var ring [][2]float64
	for _, ref := range refs {
		i := ref
		if i < 0 {
			i = ^i
		}
		if i >= len(arcs) || len(arcs[i]) < 2 {
			return nil, fmt.Errorf("invalid arc %d", ref)
		}
		arc := arcs[i]
		if ref < 0 {
			arc = slices.Clone(arc)
			slices.Reverse(arc)
		}
		if len(ring) > 0 {
			if ring[len(ring)-1] != arc[0] {
				return nil, fmt.Errorf("disconnected arc %d", ref)
			}
			arc = arc[1:]
		}
		ring = append(ring, arc...)
	}
	if len(ring) < 4 || ring[0] != ring[len(ring)-1] {
		return nil, fmt.Errorf("invalid ring")
	}
	return ring, nil
}
