package places

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"

	"github.com/hakim-134/api-geo-shafaq/data"
)

// BusPlace is the only place that has buses, and the area of the buses quiz.
const BusPlace = "toshkent"

// BusRoute is one of Tashkent's popular bus routes (data/buses/buses.json).
type BusRoute struct {
	Number string       `json:"number"`
	From   Text         `json:"from"`
	To     Text         `json:"to"`
	Line   [][2]float64 `json:"line"` // [lon, lat], one direction, end to end
	Stops  []BusStop    `json:"stops"`
}

type BusStop struct {
	Name Text       `json:"name"`
	At   [2]float64 `json:"at"` // [lon, lat]
}

// ID is the quiz item's id and the route's slug: bus-9t.
func (r BusRoute) ID() string { return "bus-" + strings.ToLower(r.Number) }

// Name is the number on the bus, the same in the three languages.
func (r BusRoute) Name() Text { return Text{Uz: r.Number, Ru: r.Number, En: r.Number} }

// Buses is the file's routes in its order, parsed once. A route with no line to draw is left out.
var Buses = sync.OnceValue(func() []BusRoute {
	routes, err := ParseBuses(data.Buses)
	if err != nil {
		panic("data/buses/buses.json: " + err.Error())
	}
	return routes
})

func ParseBuses(b []byte) ([]BusRoute, error) {
	var file struct {
		Routes []BusRoute `json:"routes"`
	}
	if err := json.Unmarshal(b, &file); err != nil {
		return nil, err
	}
	routes := file.Routes[:0]
	seen := map[string]bool{}
	for _, r := range file.Routes {
		if len(r.Line) < 2 {
			continue
		}
		if seen[r.ID()] {
			return nil, fmt.Errorf("route %s twice", r.Number)
		}
		seen[r.ID()] = true
		r.From, r.To = NewText(r.From.Uz, r.From.Ru, r.From.En), NewText(r.To.Uz, r.To.Ru, r.To.En)
		for i, s := range r.Stops {
			r.Stops[i].Name = NewText(s.Name.Uz, s.Name.Ru, s.Name.En)
		}
		routes = append(routes, r)
	}
	return routes, nil
}

// BusFrame is what PlaceMapShapes says about a place's frame: its origin in Web Mercator,
// the scale and the drawing's size.
type BusFrame struct{ X0, Y1, K, Width, Height float64 }

// DrawnBus is a route in the frame of the place map: the SVG path, a point halfway along the
// line, the line's bounding box, and the stops.
type DrawnBus struct {
	Route          BusRoute
	D              string
	LabelX, LabelY float64
	Box            [4]float64 // x, y, w, h
	Stops          [][2]float64
}

const mercatorR = 6378137.0

func (f BusFrame) project(p [2]float64) (x, y float64) {
	mx := mercatorR * p[0] * math.Pi / 180
	my := mercatorR * math.Log(math.Tan(math.Pi/4+p[1]*math.Pi/360))
	return (mx - f.X0) * f.K, (f.Y1 - my) * f.K
}

// DrawBuses puts the routes into the frame of /v1/places/toshkent/map. A line that leaves the
// city runs past the frame.
func DrawBuses(routes []BusRoute, f BusFrame) []DrawnBus {
	out := make([]DrawnBus, len(routes))
	for i, r := range routes {
		d := DrawnBus{Route: r}
		pts := make([][2]float64, len(r.Line))
		var b strings.Builder
		minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		total := 0.0
		for j, p := range r.Line {
			x, y := f.project(p)
			pts[j] = [2]float64{x, y}
			if j == 0 {
				fmt.Fprintf(&b, "M%.1f %.1f", x, y)
			} else {
				fmt.Fprintf(&b, " L%.1f %.1f", x, y)
				total += math.Hypot(x-pts[j-1][0], y-pts[j-1][1])
			}
			minX, maxX = math.Min(minX, x), math.Max(maxX, x)
			minY, maxY = math.Min(minY, y), math.Max(maxY, y)
		}
		d.D = b.String()
		d.Box = [4]float64{minX, minY, maxX - minX, maxY - minY}
		d.LabelX, d.LabelY = pts[0][0], pts[0][1]
		for j, walked := 1, 0.0; j < len(pts); j++ {
			seg := math.Hypot(pts[j][0]-pts[j-1][0], pts[j][1]-pts[j-1][1])
			if seg > 0 && walked+seg >= total/2 {
				t := (total/2 - walked) / seg
				d.LabelX = pts[j-1][0] + t*(pts[j][0]-pts[j-1][0])
				d.LabelY = pts[j-1][1] + t*(pts[j][1]-pts[j-1][1])
				break
			}
			walked += seg
		}
		for _, s := range r.Stops {
			x, y := f.project(s.At)
			d.Stops = append(d.Stops, [2]float64{x, y})
		}
		out[i] = d
	}
	return out
}
