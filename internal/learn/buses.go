package learn

import (
	"slices"

	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

// TopicBuses is the bus quiz's topic: a room races at it only by name.
const TopicBuses = "buses"

const (
	TopicMetroLines      = "metro-lines"
	TopicMetroStations   = "metro-stations"
	TopicMetroMeetings   = "metro-meetings"
	TopicMetroNeighbours = "metro-neighbours"
	TopicMetroOrder      = "metro-order"
	TopicMetroNames      = "metro-names"
)

// busQuizzes is Tashkent's buses (P1111 3.5): the file's routes in its order, the busiest first.
// With no routes, or no Tashkent among the places, there is no quiz.
func busQuizzes(routes []places.BusRoute, rows []store.LearnPlacesRow) []definition {
	if len(routes) == 0 || !slices.ContainsFunc(rows, func(r store.LearnPlacesRow) bool { return r.Slug == places.BusPlace }) {
		return nil
	}
	items := make([]Item, len(routes))
	for i, r := range routes {
		items[i] = Item{ID: r.ID(), Name: r.Name()}
	}
	return []definition{define("buses-"+places.BusPlace, TopicBuses, places.BusPlace, 1, items)}
}
