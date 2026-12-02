// KADASTR: district mahalla, Salar and mavze quizzes (decisions 0023 and 0031).
package learn

import (
	"log/slog"
	"slices"

	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

// LearnMahallas returns contiguous districts in Uzbek name order, each biggest first.
func mahallaQuizzes(rows []store.LearnMahallasRow, mavzes []store.LearnMavzesRow) []definition {
	byDistrict := make(map[string][]Item)
	for _, v := range mavzes {
		byDistrict[v.District] = append(byDistrict[v.District], Item{
			ID: places.MavzePrefix + v.Key, Name: places.NewText(v.NameUz, v.NameRu, v.NameEn),
			Hint: places.MavzeMemberHint(v.MembersUz, v.MembersRu),
		})
	}
	var defs []definition
	for len(rows) > 0 {
		district := rows[0].District
		var items []Item
		n := 0
		for n < len(rows) && rows[n].District == district {
			r := rows[n]
			items = append(items, Item{
				ID: places.MahallaPrefix + r.Ref, Name: places.MahallaName(r.NameUz, r.NameRu),
				Hint: places.MavzeNameHint(r.NameUz, r.MavzeUz, r.MavzeRu, r.MavzeEn),
			})
			n++
		}
		defs = append(defs, define("mahallas-"+district, "mahallas", district, 1, items))
		if district == "qibray-tumani" {
			if salar, ok := salarQuiz(rows[:n], items); ok {
				defs = append(defs, salar)
			}
		}
		if group := byDistrict[district]; len(group) >= 3 {
			defs = append(defs, define("mavzes-"+district, "mavzes", district, 1, group))
		}
		rows = rows[n:]
	}
	return defs
}

func salarQuiz(qibray []store.LearnMahallasRow, items []Item) (definition, bool) {
	names := []string{"Ahillik", "Bobur", "Bunyodkor", "Farovon", "Fayzobod", "Ma’rifat", "Navruz", "O‘nqo‘rg‘on", "Oybek"}
	var salar []Item
	found := make(map[string]int)
	for i, row := range qibray {
		if slices.Contains(names, row.NameUz) {
			found[row.NameUz]++
			salar = append(salar, items[i])
		}
	}
	for _, name := range names {
		if found[name] != 1 {
			slog.Warn("omitting Salar quiz", "mahalla", name, "matches_in_qibray", found[name])
			return definition{}, false
		}
	}
	d := define("mahallas-salar", "mahallas", "qibray-tumani", 1, salar)
	name := places.NewText("Salar", "Салар", "Salar")
	d.card.Name = &name
	return d, true
}
