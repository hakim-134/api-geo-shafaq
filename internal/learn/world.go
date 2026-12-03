package learn

import (
	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

// Rows arrive in descending geodesic area, ties by country code.
func worldQuizzes(rows []store.WorldCountriesRow) []definition {
	if len(rows) == 0 {
		return nil
	}
	frames := places.WorldFrames()
	var continents []string
	for _, f := range frames[1:] {
		continents = append(continents, f.Slug)
	}

	topics := []string{"countries", "flags", "capitals"}
	byTopic := make(map[string]map[string][]Item)
	for _, topic := range topics {
		byTopic[topic] = make(map[string][]Item)
	}
	for _, r := range rows {
		shape := "country-" + r.ID
		item := Item{ID: shape, Flag: r.ID, Name: places.NewText(r.NameUz, r.NameRu, r.NameEn)}
		if r.CapitalUz != "" {
			capital := places.NewText(r.CapitalUz, r.CapitalRu, r.CapitalEn)
			item.Capital = &capital
		}
		c := r.Continent
		byTopic["countries"][c] = append(byTopic["countries"][c], item)
		item.Place, item.ID = shape, "flag-"+r.ID
		byTopic["flags"][c] = append(byTopic["flags"][c], item)
		if item.Capital != nil {
			item.ID = "capital-" + r.ID
			byTopic["capitals"][c] = append(byTopic["capitals"][c], item)
		}
	}

	var defs []definition
	for _, frame := range frames {
		for _, topic := range topics {
			steps := 1
			items := byTopic[topic][frame.Slug]
			if frame.Slug == places.WorldSlug {
				items = interleave(continents, byTopic[topic])
				steps = 2
			}
			defs = append(defs, define(topic+"-"+frame.Slug, topic, frame.Slug, steps, items))
		}
	}
	return defs
}
