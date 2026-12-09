package places

import (
	"math"
	"strings"
	"testing"
)

func TestParseBuses(t *testing.T) {
	routes, err := ParseBuses([]byte(`{"routes":[
		{"number":"9T","from":{"uz":"A"},"to":{"uz":"B","ru":"Б"},"line":[[69,41],[69.1,41.1]],"stops":[{"name":{"uz":"S"},"at":[69,41]}]},
		{"number":"7","line":[[69,41]]},
		{"number":"131","line":[[69,41],[69.2,41]]}]}`))
	if err != nil || len(routes) != 2 {
		t.Fatal(routes, err)
	}
	if routes[0].ID() != "bus-9t" || routes[0].Name() != (Text{"9T", "9T", "9T"}) || routes[0].From.Ru != "A" || routes[0].To.Ru != "Б" || routes[0].Stops[0].Name.En != "S" {
		t.Fatal(routes[0])
	}
	if _, err := ParseBuses([]byte(`{"routes":[{"number":"1","line":[[0,0],[1,1]]},{"number":"1","line":[[0,0],[1,1]]}]}`)); err == nil {
		t.Fatal("a route twice was accepted")
	}
	Buses() // the embedded file parses
}

func TestDrawBuses(t *testing.T) {
	// The frame puts Web Mercator (-1 000 000, 1 000 000) at the top left, 1 unit per km.
	f := CityFrame{X0: -1e6, Y1: 1e6, K: 0.001, Width: 2000, Height: 2000}
	r := BusRoute{Number: "1", Line: [][2]float64{{0, 0}, {0.01, 0}, {0.04, 0}}, Stops: []BusStop{{At: [2]float64{0, 0}}}}
	d := DrawBuses([]BusRoute{r}, f)[0]
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.01 }
	// Longitude 0, latitude 0 is Mercator's origin: 1 000 000 m right of and below the corner.
	if !near(d.Stops[0][0], 1000) || !near(d.Stops[0][1], 1000) {
		t.Fatal(d.Stops)
	}
	mx := func(lon float64) float64 { return (mercatorR*lon*math.Pi/180 + 1e6) * 0.001 }
	if !near(d.LabelX, mx(0.02)) || !near(d.LabelY, 1000) {
		t.Fatalf("label %v %v, want %v", d.LabelX, d.LabelY, mx(0.02))
	}
	if !near(d.Box[0], 1000) || !near(d.Box[1], 1000) || !near(d.Box[2], mx(0.04)-1000) || d.Box[3] != 0 {
		t.Fatal(d.Box)
	}
	if !strings.HasPrefix(d.D, "M1000.0 1000.0 L") || strings.Count(d.D, "L") != 2 {
		t.Fatal(d.D)
	}
	// North is up: a point north of the origin has a smaller y.
	n := DrawBuses([]BusRoute{{Number: "2", Line: [][2]float64{{0, 1}, {0, 2}}}}, f)[0]
	if n.Box[1] >= 1000 {
		t.Fatal(n.Box)
	}
}
