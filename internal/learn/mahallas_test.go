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
	// Input is in the query's area order. One Qibray row is outside Salar.
	for i, name := range []string{"Oybek", "Farovon", "Ma’rifat", "Bobur", "Other", "Bunyodkor", "Ahillik", "Fayzobod", "O‘nqo‘rg‘on", "Navruz"} {
		rows = append(rows, store.LearnMahallasRow{District: "qibray-tumani", Ref: fmt.Sprint(i + 1), NameUz: name})
	}
	rows = append(rows, store.LearnMahallasRow{District: "last", Ref: "101", NameUz: "Navruz"})
	defs := append(slices.Clone(base), mahallaQuizzes(rows, nil)...)
	var ids []string
	for _, d := range defs {
		ids = append(ids, d.card.ID)
	}
	if !slices.Equal(ids, []string{"uz-regions", "uz-districts", "mahallas-first", "mahallas-qibray-tumani", "mahallas-salar", "mahallas-last"}) {
		t.Fatal(ids)
	}
	q, salar := defs[3], defs[4]
	if q.card.Name != nil || q.card.Area != "qibray-tumani" || len(q.items) != 10 || !slices.Equal(q.card.Levels, []int{5, 10}) {
		t.Fatal(q)
	}
	if salar.card.Topic != "mahallas" || salar.card.Steps != 1 || salar.card.Area != q.card.Area || salar.card.Name == nil || *salar.card.Name != places.NewText("Salar", "Салар", "Salar") || !slices.Equal(salar.card.Levels, []int{5, 9}) {
		t.Fatal(salar.card)
	}
	var items []string
	for _, item := range salar.items {
		items = append(items, item.ID)
	}
	if !slices.Equal(items, []string{"mahalla-1", "mahalla-2", "mahalla-3", "mahalla-4", "mahalla-6", "mahalla-7", "mahalla-8", "mahalla-9", "mahalla-10"}) {
		t.Fatal(items)
	}
	if salar.items[0].Name != (places.Text{Uz: "Oybek mahallasi", Ru: "махалля Oybek", En: "Oybek mahalla"}) {
		t.Fatal(salar.items[0])
	}
	if salar.validate([]Answer{{Item: "mahalla-1", Right: true}}, &Test{Size: 9, Rights: 9, Ms: 100}) != nil || salar.validate([]Answer{{Item: "mahalla-5"}}, nil) == nil {
		t.Fatal("answer validation did not respect Salar membership")
	}
	// The same name in another district cannot fill the missing Qibray row.
	rows[1].NameUz = "Replacement"
	for _, d := range mahallaQuizzes(rows, nil) {
		if d.card.ID == "mahallas-salar" {
			t.Fatal("incomplete Salar quiz", d)
		}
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
