// Package learn defines the geography quizzes and keeps each player's learning progress.
package learn

import (
	"cmp"
	"slices"

	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

const country = "uzbekistan"

type Item struct {
	ID, Part, Place, Flag string
	Capital               *places.Text
	Name                  places.Text
	Hint                  *places.Text // KADASTR: mavze or member mahallas (decision 0031).
	Answer                string       // a room race's target where the place or id is not it (the metro); never sent
	Group                 string       // a race never asks two of one group one after the other (a meeting both ways); never sent
	Known                 bool
}

type Test struct{ Size, Rights, Ms int }

type Card struct {
	ID, Topic, Area            string
	Steps, Count, Known, Level int
	Levels                     []int
	Bests                      []Test
}

type Quiz struct {
	Card  Card
	Items []Item
}

type definition struct {
	card  Card
	items []Item
}

func define(id, topic, area string, steps int, items []Item) definition {
	return definition{
		card:  Card{ID: id, Topic: topic, Area: area, Steps: steps, Count: len(items), Levels: ladder(len(items))},
		items: items,
	}
}

func ladder(count int) []int {
	var sizes []int
	for _, n := range []int{5, 10, 20, 50, 100} {
		if n >= count {
			break
		}
		sizes = append(sizes, n)
	}
	return append(sizes, count)
}

// The query supplies siblings biggest first, with slug breaking ties.
func catalogue(rows []store.LearnPlacesRow) []definition {
	children := make(map[string][]Item)
	for _, r := range rows {
		children[r.Parent] = append(children[r.Parent], Item{ID: r.Slug, Name: places.NewText(r.NameUz, r.NameRu, r.NameEn)})
	}
	parts := children[country]
	regions := define("uz-regions", "regions", country, 1, parts)
	partIDs := make([]string, len(parts))
	for i, part := range parts {
		partIDs[i] = part.ID
	}
	districts := interleave(partIDs, children)
	out := []definition{regions, define("uz-districts", "all-districts", country, 2, districts)}
	alphabetical := slices.Clone(parts)
	slices.SortFunc(alphabetical, func(a, b Item) int {
		return cmp.Or(cmp.Compare(a.Name.Uz, b.Name.Uz), cmp.Compare(a.ID, b.ID))
	})
	for _, part := range alphabetical {
		out = append(out, define("uz-"+part.ID, "districts", part.ID, 1, children[part.ID]))
	}
	return out
}

func interleave(parts []string, children map[string][]Item) []Item {
	var all []Item
	for i := 0; ; i++ {
		before := len(all)
		for _, part := range parts {
			items := children[part]
			if i < len(items) {
				item := items[i]
				item.Part = part
				all = append(all, item)
			}
		}
		if len(all) == before {
			break
		}
	}
	return all
}
