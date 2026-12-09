package places

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/hakim-134/api-geo-shafaq/data"
)

func TestParseMetro(t *testing.T) {
	m := Metro()
	if len(m.Lines) != 4 || len(m.Meetings) != 5 || len(m.Order) != 50 {
		t.Fatalf("got %d lines, %d meetings and %d stations", len(m.Lines), len(m.Meetings), len(m.Order))
	}
	for _, tc := range []struct {
		name string
		edit func(*MetroNetwork)
	}{
		{"line slug not in the contract", func(m *MetroNetwork) { m.Lines[0].Slug = "chilonzorr" }},
		{"short track", func(m *MetroNetwork) { m.Lines[0].Track = m.Lines[0].Track[:1] }},
		{"one station", func(m *MetroNetwork) { m.Lines[0].Stations = m.Lines[0].Stations[:1] }},
		{"duplicate station across lines", func(m *MetroNetwork) { m.Lines[0].Stations[0].Slug = m.Lines[1].Stations[0].Slug }},
		{"third station in meeting", func(m *MetroNetwork) { m.Meetings[0] = append(m.Meetings[0], m.Order[0]) }},
		{"unknown transfer", func(m *MetroNetwork) { m.Meetings[0][1] = "metro-missing" }},
		{"same line transfer", func(m *MetroNetwork) {
			m.Meetings[0] = []string{m.Lines[0].Stations[0].Slug, m.Lines[0].Stations[1].Slug}
		}},
		{"missing quiz station", func(m *MetroNetwork) { m.Order = m.Order[:49] }},
		{"repeated quiz station", func(m *MetroNetwork) { m.Order[0] = m.Order[1] }},
		{"unknown quiz station", func(m *MetroNetwork) { m.Order[0] = "metro-missing" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var changed MetroNetwork
			if err := json.Unmarshal(data.Metro, &changed); err != nil {
				t.Fatal(err)
			}
			tc.edit(&changed)
			b, err := json.Marshal(changed)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ParseMetro(b); err == nil {
				t.Fatal("accepted invalid metro data")
			}
		})
	}
}

func TestDrawMetro(t *testing.T) {
	// One drawing unit per km. The middle of the track is west of both stations.
	f := CityFrame{X0: -100000, Y1: 200000, K: 0.001}
	first, last := [2]float64{0.01, 0}, [2]float64{0.03, 1}
	line := MetroLine{Track: [][2]float64{first, {-0.02, 0.5}, last}, Stations: []MetroStation{{At: first}, {At: last}}}
	d := DrawMetro(&MetroNetwork{Lines: []MetroLine{line}}, f)[0]
	if d.D != "M101.1 200.0 L97.8 144.3 L103.3 88.7" {
		t.Fatal(d.D)
	}
	for i, want := range [4]float64{97.774, 88.675, 5.566, 111.325} {
		if math.Abs(d.Box[i]-want) > 0.001 {
			t.Fatalf("track box %v", d.Box)
		}
	}
	for i, want := range [][2]float64{{101.113, 200}, {103.340, 88.675}} {
		if math.Abs(d.Stations[i][0]-want[0]) > 0.001 || math.Abs(d.Stations[i][1]-want[1]) > 0.001 {
			t.Fatalf("station %d at %v", i, d.Stations[i])
		}
	}
}
