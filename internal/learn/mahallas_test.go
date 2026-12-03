// KADASTR: synthetic catalogue rows for decision 0023.
package learn

import (
	"fmt"
	"slices"
	"testing"

	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

func TestMahallaQuizzes(t *testing.T) {
	base := catalogue(nil)
	if got := append(slices.Clone(base), mahallaQuizzes(nil, nil)...); !slices.EqualFunc(base, got, func(a, b definition) bool { return a.card.ID == b.card.ID }) {
		t.Fatal("empty import changed the catalogue")
	}
	rows := []store.LearnMahallasRow{{District: "first", Ref: "100", NameUz: "Oybek"}}
	// Input is in the query's area order. Salar's mahallas are some of Qibray's.
	for i, name := range []string{"Oybek", "Farovon", "Ma’rifat", "Bobur", "Other", "Bunyodkor", "Ahillik", "Fayzobod", "O‘nqo‘rg‘on", "Navruz"} {
		rows = append(rows, store.LearnMahallasRow{District: "qibray-tumani", Ref: fmt.Sprint(i + 1), NameUz: name, MavzeUz: "Salar", MavzeRu: "Салар", MavzeEn: "Salar"})
	}
	rows = append(rows, store.LearnMahallasRow{District: "last", Ref: "101", NameUz: "Navruz"})
	var mavzes []store.LearnMavzesRow
	for _, key := range []string{"salar", "dormon", "tuyabogiz"} {
		mavzes = append(mavzes, store.LearnMavzesRow{District: "qibray-tumani", Key: key, NameUz: key, MembersUz: []string{"A"}, MembersRu: []string{"А"}})
	}
	defs := append(slices.Clone(base), mahallaQuizzes(rows, mavzes)...)
	var ids []string
	for _, d := range defs {
		ids = append(ids, d.card.ID)
	}
	// Qibray is a district like the city's: no quiz of Salar's own.
	if !slices.Equal(ids, []string{"uz-regions", "uz-districts", "mahallas-first", "mahallas-qibray-tumani", "mavzes-qibray-tumani", "mahallas-last"}) {
		t.Fatal(ids)
	}
	q, v := defs[3], defs[4]
	if q.card.Area != "qibray-tumani" || len(q.items) != 10 || !slices.Equal(q.card.Levels, []int{5, 10}) {
		t.Fatal(q)
	}
	if q.items[0].Name != (places.Text{Uz: "Oybek mahallasi", Ru: "махалля Oybek", En: "Oybek mahalla"}) || q.items[0].Hint == nil || q.items[0].Hint.Ru != "Салар" {
		t.Fatal(q.items[0])
	}
	if v.card.Topic != "mavzes" || v.card.Area != "qibray-tumani" || len(v.items) != 3 || v.items[0].ID != "mavze-salar" {
		t.Fatal(v)
	}
}

func TestMavzeQuizThresholdAndHints(t *testing.T) {
	rows := []store.LearnMahallasRow{
		{District: "a", Ref: "1", NameUz: "Oybek", MavzeUz: "A-1", MavzeRu: "А-1", MavzeEn: "A-1"},
		{District: "a", Ref: "3", NameUz: "Katta a-1", MavzeUz: "A-1"},
		{District: "b", Ref: "2"},
	}
	var groups []store.LearnMavzesRow
	for _, district := range []string{"b", "b", "b", "a", "a"} {
		key := fmt.Sprintf("%s-%d", district, len(groups))
		groups = append(groups, store.LearnMavzesRow{District: district, Key: key, NameUz: key, MembersUz: []string{"A", "B"}, MembersRu: []string{"А", "Б"}})
	}
	defs := mahallaQuizzes(rows, groups)
	if len(defs) != 3 || defs[0].card.ID != "mahallas-a" || defs[1].card.ID != "mahallas-b" {
		t.Fatal(defs)
	}
	mavzes := defs[2]
	if mavzes.card.ID != "mavzes-b" || mavzes.card.Topic != "mavzes" || mavzes.card.Area != "b" || !slices.Equal(mavzes.card.Levels, []int{3}) {
		t.Fatal(mavzes.card)
	}
	if defs[0].items[0].Hint == nil || defs[0].items[0].Hint.Ru != "А-1" || defs[0].items[1].Hint != nil || defs[1].items[0].Hint != nil {
		t.Fatal("mahalla hints")
	}
	for i, item := range mavzes.items {
		if item.ID != "mavze-"+groups[i].Key || item.Hint == nil || item.Hint.Uz != "A va B mahallalari" {
			t.Fatal(item)
		}
	}
}
