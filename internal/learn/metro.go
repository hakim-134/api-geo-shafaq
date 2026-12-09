package learn

import (
	"slices"
	"strings"

	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

func metroQuizzes(m *places.MetroNetwork, rows []store.LearnPlacesRow) []definition {
	if m == nil || len(m.Order) == 0 || !slices.ContainsFunc(rows, func(r store.LearnPlacesRow) bool { return r.Slug == places.MetroPlace }) {
		return nil
	}
	names := make(map[string]places.Text, len(m.Order))
	for _, line := range m.Lines {
		for _, station := range line.Stations {
			names[station.Slug] = station.Name
		}
	}
	lineItems := make([]Item, len(m.Order))
	stationItems := make([]Item, len(m.Order))
	nameItems := make([]Item, len(m.Order))
	for i, slug := range m.Order {
		name := names[slug]
		suffix := strings.TrimPrefix(slug, "metro-")
		lineItems[i] = Item{ID: "metroline-" + suffix, Place: slug, Name: name}
		stationItems[i] = Item{ID: slug, Name: name}
		nameItems[i] = Item{ID: "metroname-" + suffix, Place: slug, Name: name}
	}
	const area = places.MetroPlace
	return []definition{
		define(TopicMetroLines+"-"+area, TopicMetroLines, area, 1, lineItems),
		define(TopicMetroStations+"-"+area, TopicMetroStations, area, 1, stationItems),
		define(TopicMetroNames+"-"+area, TopicMetroNames, area, 1, nameItems),
	}
}
