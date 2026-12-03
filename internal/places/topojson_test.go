package places

import (
	"reflect"
	"testing"

	"github.com/hakim-134/api-geo-shafaq/data"
)

func TestDecodeWorldTopology(t *testing.T) {
	// Split the outer ring across two arcs meeting at (2,1). Both features
	// reuse them, in opposite directions. The second polygon has a hole.
	src := []byte(`{"type":"Topology","transform":{"scale":[2,3],"translate":[10,-3]},
		"arcs":[[[1,1],[1,0]],[[1,1],[0,1],[1,-1]],[[3,3],[4,0],[0,4],[-4,0],[0,-4]],[[4,4],[0,1],[1,0],[0,-1],[-1,0]]],
		"objects":{"atlas":{"type":"GeometryCollection","geometries":[
			{"type":"Polygon","properties":{"id":"A","kind":"q"},"arcs":[[0,-2]]},
			{"type":"MultiPolygon","properties":{"id":"B","kind":"land"},"arcs":[[[1,-1]],[[2],[3]]]}
		]}}}`)
	features, err := decodeWorldTopology(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(features) != 2 || features[0].ID != "A" || features[1].Kind != "land" {
		t.Fatal(features)
	}
	forward := [][2]float64{{12, 0}, {14, 0}, {12, 3}, {12, 0}}
	backward := [][2]float64{{12, 0}, {12, 3}, {14, 0}, {12, 0}}
	outer := [][2]float64{{16, 6}, {24, 6}, {24, 18}, {16, 18}, {16, 6}}
	hole := [][2]float64{{18, 9}, {18, 12}, {20, 12}, {20, 9}, {18, 9}}
	want := [][][][2]float64{{backward}, {outer, hole}}
	if !reflect.DeepEqual(features[0].Coordinates, [][][][2]float64{{forward}}) ||
		!reflect.DeepEqual(features[1].Coordinates, want) {
		t.Fatal(features)
	}
}

func TestEmbeddedWorldTopology(t *testing.T) {
	src, err := data.World.ReadFile("world/world.topojson")
	if err != nil {
		t.Fatal(err)
	}
	features, err := decodeWorldTopology(src)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, f := range features {
		kinds[f.Kind]++
	}
	if kinds["q"] != 195 || kinds["land"] != 40 {
		t.Fatal(kinds)
	}
}
