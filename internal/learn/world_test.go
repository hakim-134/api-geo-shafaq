package learn

import (
	"slices"
	"strings"
	"testing"

	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

func TestWorldCatalogue(t *testing.T) {
	if len(worldQuizzes(nil)) != 0 {
		t.Fatal("empty atlas contributed quizzes")
	}
	// As returned by WorldCountries, descending by area. IL and PS have no capital.
	rows := []store.WorldCountriesRow{
		{ID: "ru", Continent: "yevropa"}, {ID: "cn", Continent: "osiyo"},
		{ID: "br", Continent: "janubiy-amerika"}, {ID: "fr", Continent: "yevropa"},
		{ID: "il", Continent: "osiyo"}, {ID: "ps", Continent: "osiyo"}, {ID: "bn", Continent: "osiyo"},
	}
	for i := range rows {
		r := &rows[i]
		r.NameUz, r.NameRu, r.NameEn = "uz "+r.ID, "ru "+r.ID, "en "+r.ID
		if r.ID != "il" && r.ID != "ps" {
			r.CapitalUz, r.CapitalRu, r.CapitalEn = "cuz "+r.ID, "cru "+r.ID, "cen "+r.ID
		}
	}
	defs := worldQuizzes(rows)
	if len(defs) != 21 {
		t.Fatalf("got %d quizzes", len(defs))
	}
	areas := []string{"dunyo", "osiyo", "yevropa", "afrika", "shimoliy-amerika", "janubiy-amerika", "okeaniya"}
	for i, d := range defs {
		area, topic := areas[i/3], []string{"countries", "flags", "capitals"}[i%3]
		steps := 1
		if area == "dunyo" {
			steps = 2
		}
		if d.card.ID != topic+"-"+area || d.card.Area != area || d.card.Topic != topic || d.card.Steps != steps {
			t.Fatal(d.card)
		}
		var got []string
		for _, item := range d.items {
			flag := item.Flag
			got = append(got, flag)
			if flag == "" || item.Name.Uz != "uz "+flag || item.Name.Ru != "ru "+flag || item.Name.En != "en "+flag {
				t.Fatal(item)
			}
			noCapital := flag == "il" || flag == "ps"
			if noCapital != (item.Capital == nil) || (topic == "capitals" && noCapital) {
				t.Fatal(item)
			}
			if !noCapital && (item.Capital.Uz != "cuz "+flag || item.Capital.Ru != "cru "+flag || item.Capital.En != "cen "+flag) {
				t.Fatal(item)
			}
			place := "country-" + flag
			if topic == "countries" {
				if item.ID != place || item.Place != "" {
					t.Fatal(item)
				}
			} else if item.Place != place || item.ID != strings.TrimSuffix(topic, "s")+"-"+flag {
				t.Fatal(item)
			}
			part := ""
			if steps == 2 {
				for _, r := range rows {
					if r.ID == flag {
						part = r.Continent
					}
				}
			}
			if item.Part != part {
				t.Fatal(item)
			}
		}
		var want []string
		switch area {
		case "dunyo":
			want = []string{"cn", "ru", "br", "il", "fr", "ps", "bn"}
			if topic == "capitals" {
				want = []string{"cn", "ru", "br", "bn", "fr"}
			}
		case "osiyo":
			want = []string{"cn", "il", "ps", "bn"}
			if topic == "capitals" {
				want = []string{"cn", "bn"}
			}
		case "yevropa":
			want = []string{"ru", "fr"}
		case "janubiy-amerika":
			want = []string{"br"}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%s: got %v want %v", d.card.ID, got, want)
		}
	}
}
