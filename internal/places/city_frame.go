package places

import "math"

// CityFrame is what PlaceMapShapes says about a place's frame: its origin in Web Mercator,
// the scale and the drawing's size.
type CityFrame struct{ X0, Y1, K, Width, Height float64 }

const mercatorR = 6378137.0

func (f CityFrame) project(p [2]float64) (x, y float64) {
	mx := mercatorR * p[0] * math.Pi / 180
	my := mercatorR * math.Log(math.Tan(math.Pi/4+p[1]*math.Pi/360))
	return (mx - f.X0) * f.K, (f.Y1 - my) * f.K
}
