// KADASTR: district mahalla and mavze quizzes (decisions 0023 and 0031).
package learn

import (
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
		if group := byDistrict[district]; len(group) >= 3 {
			defs = append(defs, define("mavzes-"+district, "mavzes", district, 1, group))
		}
		rows = rows[n:]
	}
	return defs
}
