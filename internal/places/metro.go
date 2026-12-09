package places

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"

	"github.com/hakim-134/api-geo-shafaq/data"
)

const MetroPlace = "toshkent"

type MetroNetwork struct {
	Lines    []MetroLine `json:"lines"`
	Meetings [][]string  `json:"meetings"`
	Order    []string    `json:"order"` // station slugs, easiest first
}

type MetroLine struct {
	Slug     string         `json:"slug"`
	Name     Text           `json:"name"`
	Colour   string         `json:"colour"`
	Track    [][2]float64   `json:"line"`
	Stations []MetroStation `json:"stations"` // in track order
}

type MetroStation struct {
	Slug string     `json:"slug"`
	Name Text       `json:"name"`
	At   [2]float64 `json:"at"` // [lon, lat]
}

var Metro = sync.OnceValue(func() *MetroNetwork {
	metro, err := ParseMetro(data.Metro)
	if err != nil {
		panic("data/metro/metro.json: " + err.Error())
	}
	return metro
})

// metroLineSlugs are the line slugs the API contract allows (MetroLine.slug in api/openapi.yaml).
var metroLineSlugs = map[string]bool{"chilonzor": true, "ozbekiston": true, "yunusobod": true, "halqa": true}

func ParseMetro(b []byte) (*MetroNetwork, error) {
	var m MetroNetwork
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	lines := make(map[string]bool)
	stationLine := make(map[string]string)
	for i := range m.Lines {
		line := &m.Lines[i]
		if !metroLineSlugs[line.Slug] || lines[line.Slug] {
			return nil, fmt.Errorf("unknown or duplicate line slug %q", line.Slug)
		}
		lines[line.Slug] = true
		if len(line.Track) < 2 || len(line.Stations) < 2 {
			return nil, fmt.Errorf("line %s needs at least two track points and two stations", line.Slug)
		}
		line.Name = NewText(line.Name.Uz, line.Name.Ru, line.Name.En)
		for j := range line.Stations {
			st := &line.Stations[j]
			if !strings.HasPrefix(st.Slug, "metro-") || st.Slug == "metro-" || stationLine[st.Slug] != "" {
				return nil, fmt.Errorf("invalid or duplicate station slug %q on %s", st.Slug, line.Slug)
			}
			stationLine[st.Slug] = line.Slug
			st.Name = NewText(st.Name.Uz, st.Name.Ru, st.Name.En)
		}
	}
	for _, pair := range m.Meetings {
		if len(pair) != 2 {
			return nil, fmt.Errorf("meeting needs two stations: %v", pair)
		}
		a, b := stationLine[pair[0]], stationLine[pair[1]]
		if a == "" || b == "" || a == b {
			return nil, fmt.Errorf("meeting must join stations on different lines: %v", pair)
		}
	}
	if len(m.Order) != 50 || len(stationLine) != len(m.Order) {
		return nil, fmt.Errorf("want 50 stations in quiz order, got %d stations and %d entries", len(stationLine), len(m.Order))
	}
	for _, slug := range m.Order {
		if stationLine[slug] == "" {
			return nil, fmt.Errorf("unknown or repeated station %q in quiz order", slug)
		}
		delete(stationLine, slug)
	}
	return &m, nil
}

// DrawnMetroLine holds the track and station dots in the city's map frame.
type DrawnMetroLine struct {
	Line     MetroLine
	D        string
	Box      [4]float64 // x, y, w, h
	Stations [][2]float64
}

func DrawMetro(m *MetroNetwork, f CityFrame) []DrawnMetroLine {
	out := make([]DrawnMetroLine, len(m.Lines))
	for i, line := range m.Lines {
		var path strings.Builder
		x, y := f.project(line.Track[0])
		fmt.Fprintf(&path, "M%.1f %.1f", x, y)
		minX, minY, maxX, maxY := x, y, x, y
		for _, p := range line.Track[1:] {
			x, y := f.project(p)
			fmt.Fprintf(&path, " L%.1f %.1f", x, y)
			minX, maxX = math.Min(minX, x), math.Max(maxX, x)
			minY, maxY = math.Min(minY, y), math.Max(maxY, y)
		}
		d := DrawnMetroLine{
			Line: line, D: path.String(),
			Box:      [4]float64{minX, minY, maxX - minX, maxY - minY},
			Stations: make([][2]float64, len(line.Stations)),
		}
		for j, st := range line.Stations {
			d.Stations[j][0], d.Stations[j][1] = f.project(st.At)
		}
		out[i] = d
	}
	return out
}
