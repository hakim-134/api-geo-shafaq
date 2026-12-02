// KADASTR: OSM address spellings and the localized learning bridge (decision 0031).
package places

import "testing"

func TestNormalizeMavze(t *testing.T) {
	tests := []struct{ address, key, uz, ru string }{
		{"Chilonzor 9 kvartal", "chilonzor-9", "Chilonzor-9", "Чиланзар-9"},
		{"Чиланзар-20А квартал", "chilonzor-20a", "Chilonzor-20A", "Чиланзар-20А"},
		{"Кора-Камыш 2/4 дахаси", "qoraqamish-2-4", "Qoraqamish-2/4", "Каракамыш-2/4"},
		{"Қорақамиш 2/1 даҳаси", "qoraqamish-2-1", "Qoraqamish-2/1", "Каракамыш-2/1"},
		{"Юнусабад 11 квартал", "yunusobod-11", "Yunusobod-11", "Юнусабад-11"},
		{"Sirg'ali 7 daxasi", "sergeli-7", "Sergeli-7", "Сергели-7"},
		{"Sirg’ali-5a", "sergeli-5a", "Sergeli-5A", "Сергели-5А"},
		{"Киёт (Ц-5) массив", "kiyot-c-5", "Kiyot (C-5)", "Кият (Ц-5)"},
		{"Minor (ts-6) massivi", "minor-c-6", "Minor (C-6)", "Минор (Ц-6)"},
		{"Bogʻko’cha (c-27)", "bogkocha-c-27", "Bog‘ko‘cha (C-27)", "Богкуча (Ц-27)"},
		{"Buyuk Ipak Yo'li (C-1) daxasi", "buyuk-ipak-yoli-c-1", "Buyuk Ipak yo‘li (C-1)", "Буюк Ипак Йули (Ц-1)"},
		{"Жангох (Ц-15) массив", "janggoh-c-15", "Janggoh (C-15)", "Джангох (Ц-15)"},
		{"Кашгар (Ц-4) массив", "qashqar-c-4", "Qashqar (C-4)", "Кашгар (Ц-4)"},
		{"Yangi joy (C-88)", "yangi-joy-c-88", "Yangi Joy (C-88)", "Yangi Joy (Ц-88)"},
		{`Chilonzor 24 mavzesi "Vatan"`, "chilonzor-24", "Chilonzor-24", "Чиланзар-24"},
		{"Куйлюк 3 мкр", "qoyliq-3", "Qo‘yliq-3", "Куйлюк-3"},
		{"Yo‘ldosh (Sputnik) 1 daxasi", "yoldosh-1", "Yo‘ldosh-1", "Спутник-1"},
		{"Карасу 2 массив", "qorasuv-2", "Qorasuv-2", "Карасу-2"},
		{"ТТЗ 4 массив", "ttz-4", "TTZ-4", "ТТЗ-4"},
		{"Chilonzor G 9A mavzesi", "", "", ""},
		{"Pilla 1-o'tish ko'chasi", "", "", ""},
		{"Chilonzor 2/4/5", "", "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.address, func(t *testing.T) {
			got, ok := normalizeMavze(tc.address)
			if ok != (tc.key != "") || got.key != tc.key || got.Text != (Text{Uz: tc.uz, Ru: tc.ru, En: tc.uz}) {
				t.Fatalf("got %+v, matched %v", got, ok)
			}
		})
	}
}

func TestMavzeMemberHint(t *testing.T) {
	uz := []string{"Qatortol", "Cho‘ponota", "Shuhrat"}
	ru := []string{"Катортол", "Чупонота", "Шухрат"}
	for i, want := range []Text{
		{"Qatortol mahallasi", "махалля Катортол", "Qatortol mahalla"},
		{"Qatortol va Cho‘ponota mahallalari", "махалли Катортол и Чупонота", "Qatortol and Cho‘ponota mahallas"},
		{"Qatortol, Cho‘ponota va Shuhrat mahallalari", "махалли Катортол, Чупонота и Шухрат", "Qatortol, Cho‘ponota and Shuhrat mahallas"},
	} {
		if got := MavzeMemberHint(uz[:i+1], ru[:i+1]); *got != want {
			t.Errorf("got %+v, want %+v", got, want)
		}
	}
}
