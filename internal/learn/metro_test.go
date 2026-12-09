package learn

import (
	"fmt"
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
	if len(defs) != 6 {
		t.Fatalf("got %d metro quizzes", len(defs))
	}
	names := map[string]places.Text{}
	for _, line := range m.Lines {
		for _, station := range line.Stations {
			names[station.Slug] = station.Name
		}
	}
	topics := []string{"metro-lines", "metro-stations", "metro-meetings", "metro-neighbours", "metro-order", "metro-names"}
	counts := []int{50, 50, 10, 50, 16, 50}
	ladders := [][]int{{5, 10, 20, 50}, {5, 10, 20, 50}, {5, 10}, {5, 10, 20, 50}, {5, 10, 16}, {5, 10, 20, 50}}
	for i, topic := range topics {
		c := defs[i].card
		if c.ID != topic+"-toshkent" || c.Topic != topic || c.Area != "toshkent" || c.Steps != 1 || c.Count != counts[i] || len(defs[i].items) != counts[i] || !slices.Equal(c.Levels, ladders[i]) {
			t.Fatalf("unexpected card %+v", c)
		}
	}
	line := map[string]string{}
	for _, l := range m.Lines {
		for _, st := range l.Stations {
			line[st.Slug] = l.Slug
		}
	}
	neighbours := map[string]string{}
	for _, l := range m.Lines {
		for j, st := range l.Stations {
			var next []string
			if j > 0 {
				next = append(next, l.Stations[j-1].Slug)
			}
			if j+1 < len(l.Stations) {
				next = append(next, l.Stations[j+1].Slug)
			}
			slices.Sort(next)
			neighbours[st.Slug] = strings.Join(next, "+")
		}
	}
	for j, slug := range m.Order {
		suffix := strings.TrimPrefix(slug, "metro-")
		want := []Item{
			{ID: "metroline-" + suffix, Place: slug, Name: names[slug], Answer: line[slug]},
			{ID: slug, Name: names[slug]},
			{ID: "metroside-" + suffix, Place: slug, Name: names[slug], Answer: neighbours[slug]},
			{ID: "metroname-" + suffix, Place: slug, Name: names[slug]},
		}
		for k, i := range []int{0, 1, 3, 5} {
			if got := defs[i].items[j]; got != want[k] {
				t.Fatalf("%s item %d: %+v, want %+v", topics[i], j, got, want[k])
			}
		}
	}
	if got := defs[3].items[slices.Index(m.Order, "metro-buyuk-ipak-yoli")].Answer; got != "metro-pushkin" {
		t.Fatalf("a line's end has one neighbour: %q", got)
	}
	// meetings: each once, the two ways taking turns, then each the other way; one group a meeting
	n := len(m.Meetings)
	for k, pair := range m.Meetings {
		a, b := pair[0], pair[1]
		la, lb := line[a], line[b]
		meet, pr := defs[2].items[k], defs[2].items[n+k]
		if k%2 == 1 {
			meet, pr = pr, meet
		}
		group := "meeting-" + strings.TrimPrefix(a, "metro-")
		if meet.ID != "metromeet-"+la+"-"+lb || meet.Place != "" || meet.Answer != a+"|"+b || meet.Group != group || !strings.Contains(meet.Name.Uz, " ↔ ") {
			t.Fatalf("meeting %d: %+v", k, meet)
		}
		if pr != (Item{ID: "metropair-" + strings.TrimPrefix(a, "metro-"), Place: a, Name: names[a], Answer: b, Group: group}) {
			t.Fatalf("pair %d: %+v", k, pr)
		}
	}
	firstFive := map[string]bool{}
	for _, it := range defs[2].items[:5] {
		firstFive[it.Group] = true
	}
	if len(firstFive) != 5 || !strings.HasPrefix(defs[2].items[0].ID, "metromeet-") || !strings.HasPrefix(defs[2].items[1].ID, "metropair-") {
		t.Fatalf("a level of 5 asks five meetings, both ways: %+v", defs[2].items[:5])
	}
	if got := defs[2].items[0].Name.Uz; got != "Chilonzor yo‘li ↔ O‘zbekiston yo‘li" {
		t.Fatalf("meeting name %q", got)
	}
	// order: stretches taking turns, then the whole lines, shortest first
	wantIDs := []string{
		"metroorder-chilonzor-1-5", "metroorder-ozbekiston-1-5", "metroorder-yunusobod-1-5", "metroorder-halqa-1-5",
		"metroorder-chilonzor-6-10", "metroorder-ozbekiston-6-10", "metroorder-yunusobod-4-8", "metroorder-halqa-6-10",
		"metroorder-chilonzor-11-15", "metroorder-ozbekiston-7-11", "metroorder-halqa-10-14",
		"metroorder-chilonzor-13-17",
		"metroorder-yunusobod", "metroorder-ozbekiston", "metroorder-halqa", "metroorder-chilonzor",
	}
	var gotIDs []string
	stations := map[string][]string{}
	for _, l := range m.Lines {
		for _, st := range l.Stations {
			stations[l.Slug] = append(stations[l.Slug], st.Slug)
		}
	}
	for _, it := range defs[4].items {
		gotIDs = append(gotIDs, it.ID)
		var ln string
		var from, to int
		if n, _ := fmt.Sscanf(strings.Replace(it.ID, "-", " ", -1), "metroorder %s %d %d", &ln, &from, &to); n == 3 {
			if it.Answer != strings.Join(stations[ln][from-1:to], ">") {
				t.Fatalf("%s answer %q", it.ID, it.Answer)
			}
			first := names[stations[ln][from-1]].En
			if !strings.Contains(it.Name.En, ": "+first+" – "+names[stations[ln][to-1]].En) {
				t.Fatalf("%s name %q", it.ID, it.Name.En)
			}
		} else if it.Answer != strings.Join(stations[strings.TrimPrefix(it.ID, "metroorder-")], ">") {
			t.Fatalf("%s answer %q", it.ID, it.Answer)
		}
	}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("order items:\n%v\nwant\n%v", gotIDs, wantIDs)
	}
	seen := map[string]bool{}
	for _, d := range defs {
		for _, it := range d.items {
			if seen[it.ID] && d.card.Topic != "metro-stations" && !strings.HasPrefix(it.ID, "metro-") {
				t.Fatalf("duplicate id %s", it.ID)
			}
			seen[it.ID] = true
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

func TestRight(t *testing.T) {
	const seq = "metro-a>metro-b>metro-c"
	for _, c := range []struct {
		target, pick string
		want         bool
	}{
		{"metro-a", "metro-a", true},
		{"metro-a", "metro-b", false},
		{"chilonzor", "chilonzor", true},
		{"metro-a", "", false},
		{"", "", false},
		{seq, seq, true},
		{seq, "metro-c>metro-b>metro-a", true},
		{seq, "metro-a>metro-b", false}, // half
		{seq, "metro-a>metro-c>metro-b", false},
		{seq, "metro-a>metro-b>metro-c>metro-c", false},
		{seq, "metro-a>metro-a>metro-a", false},
		{seq, "metro-b>metro-a>metro-c", false},
		{seq, "", false},
		{"metro-a+metro-b", "metro-a+metro-b", true},
		{"metro-a+metro-b", "metro-b+metro-a", true},
		{"metro-a+metro-b", "metro-a+metro-x", false}, // a wrong last tap
		{"metro-a+metro-b", "metro-a+metro-a", false}, // a repeat
		{"metro-a+metro-b", "metro-a", false},
		{"metro-a+metro-b", "metro-a+metro-b+metro-c", false},
		{"metro-a+metro-b", "metro-a>metro-b", false},
		{"metro-a|metro-b", "metro-a", true},
		{"metro-a|metro-b", "metro-b", true},
		{"metro-a|metro-b", "metro-c", false},
		{"metro-a|metro-b", "metro-a|metro-b", false},
	} {
		if got := Right(c.target, c.pick); got != c.want {
			t.Errorf("Right(%q, %q) = %v, want %v", c.target, c.pick, got, c.want)
		}
	}
}
