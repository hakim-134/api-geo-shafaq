package learn

import (
	"slices"
	"testing"

	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

func TestBusQuiz(t *testing.T) {
	routes := []places.BusRoute{{Number: "131"}, {Number: "9T"}, {Number: "2"}}
	city := []store.LearnPlacesRow{{Slug: "toshkent", Parent: country}}
	defs := busQuizzes(routes, city)
	if len(defs) != 1 {
		t.Fatal(defs)
	}
	d := defs[0]
	if d.card.ID != "buses-toshkent" || d.card.Topic != "buses" || d.card.Area != "toshkent" || d.card.Steps != 1 || d.card.Count != 3 || !slices.Equal(d.card.Levels, []int{3}) {
		t.Fatal(d.card)
	}
	if d.items[1].ID != "bus-9t" || d.items[1].Name != (places.Text{Uz: "9T", Ru: "9T", En: "9T"}) || d.items[0].ID != "bus-131" {
		t.Fatal(d.items)
	}
	if got := busQuizzes(make([]places.BusRoute, 25), city)[0].card.Levels; !slices.Equal(got, []int{5, 10, 20, 25}) {
		t.Fatal(got)
	}
	if busQuizzes(nil, city) != nil || busQuizzes(routes, nil) != nil || busQuizzes(routes, []store.LearnPlacesRow{{Slug: "other"}}) != nil {
		t.Fatal("a bus quiz without routes or without Tashkent")
	}
	// Answers on bus items are accepted for this quiz and refused for another.
	if err := d.validate([]Answer{{Item: "bus-9t", Right: true}}, nil); err != nil {
		t.Fatal(err)
	}
	other := define("uz-regions", "regions", country, 1, []Item{{ID: "a"}})
	if other.validate([]Answer{{Item: "bus-9t"}}, nil) != ErrBadInput || d.validate([]Answer{{Item: "a"}}, nil) != ErrBadInput {
		t.Fatal("answers crossed quizzes")
	}
}
