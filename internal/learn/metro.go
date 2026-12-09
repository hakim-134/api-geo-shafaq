package learn

import (
	"fmt"
	"slices"
	"strings"

	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

// A metro race's answer (Item.Answer, the pick of a room's answer) is a station slug, a line
// slug, or several stations joined: "a>b>c" in line order (either direction), "a+b" in any
// order (all of them), "a|b" (any one of them). Right judges it.

// Right says whether pick answers target. A target with ">" wants its stations in order or
// exactly reversed; "+" the same set of stations, none twice; "|" any one of them; anything
// else the target itself. An empty pick is never right.
func Right(target, pick string) bool {
	if pick == "" || target == "" {
		return false
	}
	switch {
	case strings.Contains(target, ">"):
		want, got := strings.Split(target, ">"), strings.Split(pick, ">")
		return slices.Equal(want, got) || slices.Equal(slices.Clone(want), reversed(got))
	case strings.Contains(target, "+"):
		want, got := strings.Split(target, "+"), strings.Split(pick, "+")
		if len(want) != len(got) {
			return false
		}
		slices.Sort(want)
		slices.Sort(got)
		return slices.Equal(want, got) && len(slices.Compact(got)) == len(got)
	case strings.Contains(target, "|"):
		return slices.Contains(strings.Split(target, "|"), pick)
	}
	return pick == target
}

func reversed(s []string) []string {
	s = slices.Clone(s)
	slices.Reverse(s)
	return s
}

func metroQuizzes(m *places.MetroNetwork, rows []store.LearnPlacesRow) []definition {
	if m == nil || len(m.Order) == 0 || !slices.ContainsFunc(rows, func(r store.LearnPlacesRow) bool { return r.Slug == places.MetroPlace }) {
		return nil
	}
	names := make(map[string]places.Text, len(m.Order))
	lineOf := make(map[string]*places.MetroLine, len(m.Order))
	neighbours := make(map[string][]string, len(m.Order))
	for i := range m.Lines {
		line := &m.Lines[i]
		for j, station := range line.Stations {
			names[station.Slug] = station.Name
			lineOf[station.Slug] = line
			if j > 0 {
				neighbours[station.Slug] = append(neighbours[station.Slug], line.Stations[j-1].Slug)
			}
			if j+1 < len(line.Stations) {
				neighbours[station.Slug] = append(neighbours[station.Slug], line.Stations[j+1].Slug)
			}
		}
	}
	lineItems := make([]Item, len(m.Order))
	stationItems := make([]Item, len(m.Order))
	sideItems := make([]Item, len(m.Order))
	nameItems := make([]Item, len(m.Order))
	for i, slug := range m.Order {
		name := names[slug]
		suffix := strings.TrimPrefix(slug, "metro-")
		next := slices.Clone(neighbours[slug])
		slices.Sort(next)
		lineItems[i] = Item{ID: "metroline-" + suffix, Place: slug, Name: name, Answer: lineOf[slug].Slug}
		stationItems[i] = Item{ID: slug, Name: name}
		sideItems[i] = Item{ID: "metroside-" + suffix, Place: slug, Name: name, Answer: strings.Join(next, "+")}
		nameItems[i] = Item{ID: "metroname-" + suffix, Place: slug, Name: name}
	}
	const area = places.MetroPlace
	return []definition{
		define(TopicMetroLines+"-"+area, TopicMetroLines, area, 1, lineItems),
		define(TopicMetroStations+"-"+area, TopicMetroStations, area, 1, stationItems),
		define(TopicMetroMeetings+"-"+area, TopicMetroMeetings, area, 1, metroMeetingItems(m, names, lineOf)),
		define(TopicMetroNeighbours+"-"+area, TopicMetroNeighbours, area, 1, sideItems),
		define(TopicMetroOrder+"-"+area, TopicMetroOrder, area, 1, metroOrderItems(m)),
		define(TopicMetroNames+"-"+area, TopicMetroNames, area, 1, nameItems),
	}
}

// metroMeetingItems: every meeting once, the two ways of asking taking turns ("where do these two
// lines meet?", "X joins which station?"), then every meeting the other way: a level of 5 asks
// five meetings. A meeting's two questions are one group: never asked one after the other.
func metroMeetingItems(m *places.MetroNetwork, names map[string]places.Text, lineOf map[string]*places.MetroLine) []Item {
	var first, then []Item
	for k, pair := range m.Meetings {
		a, b := pair[0], pair[1]
		la, lb := lineOf[a], lineOf[b]
		group := "meeting-" + strings.TrimPrefix(a, "metro-")
		ways := [2]Item{
			{ID: "metromeet-" + la.Slug + "-" + lb.Slug, Name: joinText(la.Name, " ↔ ", lb.Name), Answer: a + "|" + b, Group: group},
			{ID: "metropair-" + strings.TrimPrefix(a, "metro-"), Place: a, Name: names[a], Answer: b, Group: group},
		}
		first, then = append(first, ways[k%2]), append(then, ways[1-k%2])
	}
	return append(first, then...)
}

// metroOrderItems: the stretches of five stations per line, taking turns line by line, then
// the whole lines, shortest first.
func metroOrderItems(m *places.MetroNetwork) []Item {
	const size = 5
	var rounds [][]Item // rounds[k]: every line's k-th stretch
	var whole []Item
	for _, line := range m.Lines {
		n := len(line.Stations)
		var starts []int // 0-based
		for i := 0; i+size <= n; i += size {
			starts = append(starts, i)
		}
		if len(starts) > 0 && starts[len(starts)-1]+size < n || len(starts) == 0 {
			starts = append(starts, max(n-size, 0))
		}
		for k, from := range starts {
			to := min(from+size, n) // exclusive
			if k >= len(rounds) {
				rounds = append(rounds, nil)
			}
			slugs := make([]string, 0, to-from)
			for _, st := range line.Stations[from:to] {
				slugs = append(slugs, st.Slug)
			}
			first, last := line.Stations[from].Name, line.Stations[to-1].Name
			name := places.Text{
				Uz: fmt.Sprintf("%s: %s – %s", line.Name.Uz, first.Uz, last.Uz),
				Ru: fmt.Sprintf("%s: %s – %s", line.Name.Ru, first.Ru, last.Ru),
				En: fmt.Sprintf("%s: %s – %s", line.Name.En, first.En, last.En),
			}
			rounds[k] = append(rounds[k], Item{ID: fmt.Sprintf("metroorder-%s-%d-%d", line.Slug, from+1, to), Name: name, Answer: strings.Join(slugs, ">")})
		}
		all := make([]string, n)
		for i, st := range line.Stations {
			all[i] = st.Slug
		}
		whole = append(whole, Item{ID: "metroorder-" + line.Slug, Name: line.Name, Answer: strings.Join(all, ">")})
	}
	var items []Item
	for _, round := range rounds {
		items = append(items, round...)
	}
	slices.SortStableFunc(whole, func(a, b Item) int {
		return strings.Count(a.Answer, ">") - strings.Count(b.Answer, ">")
	})
	return append(items, whole...)
}

func joinText(a places.Text, sep string, b places.Text) places.Text {
	return places.Text{Uz: a.Uz + sep + b.Uz, Ru: a.Ru + sep + b.Ru, En: a.En + sep + b.En}
}
