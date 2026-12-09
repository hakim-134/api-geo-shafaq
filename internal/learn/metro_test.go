package learn

import (
	"slices"
	"strings"
	"testing"

	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

func TestMetroQuizzes(t *testing.T) {
	m := places.Metro()
	city := []store.LearnPlacesRow{{Slug: "toshkent"}}
	if metroQuizzes(nil, city) != nil || metroQuizzes(&places.MetroNetwork{}, city) != nil || metroQuizzes(m, []store.LearnPlacesRow{{Slug: "buxoro"}}) != nil {
		t.Fatal("metro quizzes need a network and Tashkent")
	}
	defs := metroQuizzes(m, city)
	if len(defs) != 3 {
		t.Fatalf("got %d metro quizzes", len(defs))
	}
	names := map[string]places.Text{}
	for _, line := range m.Lines {
		for _, station := range line.Stations {
			names[station.Slug] = station.Name
		}
	}
	for i, topic := range []string{"metro-lines", "metro-stations", "metro-names"} {
		d := defs[i]
		c := d.card
		if c.ID != topic+"-toshkent" || c.Topic != topic || c.Area != "toshkent" || c.Steps != 1 || c.Count != 50 || !slices.Equal(c.Levels, []int{5, 10, 20, 50}) {
			t.Fatalf("unexpected card %+v", c)
		}
		for j, slug := range m.Order {
			id, place := slug, ""
			suffix := strings.TrimPrefix(slug, "metro-")
			switch topic {
			case "metro-lines":
				id, place = "metroline-"+suffix, slug
			case "metro-names":
				id, place = "metroname-"+suffix, slug
			}
			item := d.items[j]
			if item.ID != id || item.Place != place || item.Name != names[slug] {
				t.Fatalf("%s item %d: %+v", topic, j, item)
			}
		}
	}
	// Learning one station on one card must only change that card's count.
	for _, d := range defs {
		id := d.items[0].ID
		p := progress{known: map[string]bool{id: true}}
		for _, other := range defs {
			same := d.card.ID == other.card.ID
			if (p.card(other).Known == 1) != same || (other.validate([]Answer{{Item: id, Right: true}}, nil) == nil) != same {
				t.Fatalf("%s progress or answers counted incorrectly for %s", id, other.card.ID)
			}
		}
	}
}
