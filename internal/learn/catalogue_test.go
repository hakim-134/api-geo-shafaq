package learn

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

func TestLadder(t *testing.T) {
	for count, want := range map[int][]int{
		4: {4}, 5: {5}, 10: {5, 10}, 13: {5, 10, 13}, 14: {5, 10, 14}, 203: {5, 10, 20, 50, 100, 203},
	} {
		if got := ladder(count); !slices.Equal(got, want) {
			t.Errorf("ladder(%d) = %v, want %v", count, got, want)
		}
	}
}

func TestCatalogue(t *testing.T) {
	defs := catalogue([]store.LearnPlacesRow{
		{Slug: "z", NameUz: "Z", Parent: country}, {Slug: "a", NameUz: "A", Parent: country},
		{Slug: "z1", Parent: "z"}, {Slug: "a1", Parent: "a"}, {Slug: "a2", Parent: "a"},
		{Slug: "z2", Parent: "z"}, {Slug: "z3", Parent: "z"},
	})
	var ids []string
	for _, d := range defs {
		ids = append(ids, d.card.ID)
	}
	if !slices.Equal(ids, []string{"uz-regions", "uz-districts", "uz-a", "uz-z"}) {
		t.Fatal(ids)
	}
	var order []string
	for _, item := range defs[1].items {
		order = append(order, item.Part+"/"+item.ID)
	}
	if !slices.Equal(order, []string{"z/z1", "a/a1", "z/z2", "a/a2", "z/z3"}) {
		t.Fatal(order)
	}
	if defs[0].items[0].ID != "z" || defs[2].items[0].Part != "" {
		t.Fatal("one-step items changed", defs)
	}
}

func TestLevel(t *testing.T) {
	items := make([]Item, 13)
	for i := range items {
		items[i].ID = fmt.Sprint(i)
	}
	d := define("uz-regions", "regions", country, 1, items)
	p := progress{known: map[string]bool{}}
	// Knowing the final item early must not unlock a level.
	p.known[items[12].ID] = true
	for n := 0; n <= 12; n++ {
		got := p.card(d)
		want := 0
		if n >= 10 {
			want = 2
		} else if n >= 5 {
			want = 1
		}
		if got.Level != want || got.Known != n+1 {
			t.Fatalf("%d leading known: got %+v", n, got)
		}
		p.known[items[n].ID] = true
	}
	if c := (progress{}).card(d); c.Level != 0 || c.Known != 0 {
		t.Fatal(c)
	}
}

func TestValidate(t *testing.T) {
	d := define("uz-regions", "regions", country, 1, []Item{{ID: "a"}, {ID: "b"}})
	batch := slices.Repeat([]Answer{{Item: "a", Right: true}}, 51)
	for _, tc := range []struct {
		name  string
		batch []Answer
		test  *Test
		valid bool
	}{
		{"empty", []Answer{}, nil, true},
		{"required", nil, nil, false},
		{"50 repeats", batch[:50], nil, true},
		{"over limit", batch, nil, false},
		{"foreign item", []Answer{{Item: "c"}}, nil, false},
		{"zero right", []Answer{}, &Test{2, 0, 1}, true},
		{"all right", []Answer{}, &Test{2, 2, 1}, true},
		{"size", []Answer{}, &Test{1, 1, 1}, false},
		{"negative rights", []Answer{}, &Test{2, -1, 1}, false},
		{"too many rights", []Answer{}, &Test{2, 3, 1}, false},
		{"zero time", []Answer{}, &Test{2, 1, 0}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := d.validate(tc.batch, tc.test)
			if tc.valid && err != nil || !tc.valid && !errors.Is(err, ErrBadInput) {
				t.Fatalf("got %v, valid=%v", err, tc.valid)
			}
		})
	}
}
