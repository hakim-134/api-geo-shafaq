// KADASTR: names in OSM addresses and the hints linking mavzes to mahallas (decision 0031).
package places

import (
	"regexp"
	"strings"
)

const MavzePrefix = "mavze-"

type mavzeName struct {
	key string
	Text
}

type bilingual struct{ uz, ru string }

var numberedBases = map[string]bilingual{
	"chilonzor": {"Chilonzor", "Чиланзар"}, "chilanzar": {"Chilonzor", "Чиланзар"},
	"yunusobod": {"Yunusobod", "Юнусабад"}, "yunusabad": {"Yunusobod", "Юнусабад"},
	"qoraqamish": {"Qoraqamish", "Каракамыш"}, "korakamish": {"Qoraqamish", "Каракамыш"}, "kora-kamish": {"Qoraqamish", "Каракамыш"},
	"sirg'ali": {"Sergeli", "Сергели"}, "sirgali": {"Sergeli", "Сергели"}, "sergeli": {"Sergeli", "Сергели"},
	"aviasozlar": {"Aviasozlar", "Авиасозлар"}, "feruza": {"Feruza", "Феруза"}, "tuzel": {"Tuzel", "Тузель"},
	"qorasuv": {"Qorasuv", "Карасу"}, "karasu": {"Qorasuv", "Карасу"}, "ttz": {"TTZ", "ТТЗ"},
	"qo'yliq": {"Qo‘yliq", "Куйлюк"}, "qoyliq": {"Qo‘yliq", "Куйлюк"}, "kuyluk": {"Qo‘yliq", "Куйлюк"}, "kuylyuk": {"Qo‘yliq", "Куйлюк"},
	"yo'ldosh": {"Yo‘ldosh", "Спутник"}, "sputnik": {"Yo‘ldosh", "Спутник"}, "yo'ldosh (sputnik)": {"Yo‘ldosh", "Спутник"},
}

var centralBases = map[string]bilingual{
	"bog'ko'cha": {"Bog‘ko‘cha", "Богкуча"}, "buyuk ipak yo'li": {"Buyuk Ipak yo‘li", "Буюк Ипак Йули"},
	"gulobod": {"Gulobod", "Гулабад"}, "jangox": {"Janggoh", "Джангох"}, "jangoh": {"Janggoh", "Джангох"},
	"kashgar": {"Qashqar", "Кашгар"}, "qashg'ar": {"Qashqar", "Кашгар"}, "kiyot": {"Kiyot", "Кият"},
	"labzak": {"Labzak", "Лабзак"}, "minor": {"Minor", "Минор"}, "oloy": {"Oloy", "Алай"}, "xadra": {"Xadra", "Хадра"},
}

var (
	quotedPlace   = regexp.MustCompile(`"[^"]*"|«[^»]*»|“[^”]*”`)
	placeWords    = regexp.MustCompile(`\b(mavzesi|mavze|kvartali|kvartal|daxasi|dahasi|daha|massivi|massiv|turar-joy|kv|mkr)\b\.?`)
	numberedPlace = regexp.MustCompile(`^(.+?)[ -]+([0-9]+(?:[a-z]|/[0-9]+)?)$`)
	centralPlace  = regexp.MustCompile(`^([a-z][a-z' -]*)\s*\(\s*(?:c|ts)\s*-\s*([0-9]+)\s*\)$`)
)

func normalizeMavze(value string) (mavzeName, bool) {
	if value == "" {
		return mavzeName{}, false
	}
	var latin strings.Builder
	for _, r := range strings.ToLower(quotedPlace.ReplaceAllString(value, " ")) {
		switch r {
		case '‘', '’', 'ʻ', 'ʼ':
			latin.WriteByte('\'')
		case 'ь', 'ъ':
		default:
			if s, ok := translit[r]; ok {
				latin.WriteString(s)
			} else {
				latin.WriteRune(r)
			}
		}
	}
	value = strings.Trim(strings.Join(strings.Fields(placeWords.ReplaceAllString(latin.String(), " ")), " "), "- ")
	var uz, ru string
	if m := numberedPlace.FindStringSubmatch(value); m != nil {
		names, ok := numberedBases[m[1]]
		if !ok {
			return mavzeName{}, false
		}
		number := strings.ToUpper(m[2])
		uz = names.uz + "-" + number
		ru = names.ru + "-" + number
		if suffix, ok := russianSuffix[number[len(number)-1]]; ok {
			ru = names.ru + "-" + number[:len(number)-1] + suffix
		}
	} else if m := centralPlace.FindStringSubmatch(value); m != nil {
		base := strings.TrimSpace(m[1])
		names, ok := centralBases[base]
		if !ok {
			words := strings.Fields(base)
			for i, w := range words {
				words[i] = strings.ToUpper(w[:1]) + w[1:]
			}
			name := CleanUz(strings.Join(words, " "))
			names = bilingual{name, name}
		}
		uz = names.uz + " (C-" + m[2] + ")"
		ru = names.ru + " (Ц-" + m[2] + ")"
	} else {
		return mavzeName{}, false
	}
	return mavzeName{Slug(uz), NewText(uz, ru, uz)}, true
}

// The optional letter is a single Latin character after normalization.
var russianSuffix = map[byte]string{
	'A': "А", 'B': "Б", 'C': "С", 'D': "Д", 'E': "Е", 'F': "Ф", 'G': "Г",
	'H': "Х", 'I': "И", 'J': "Дж", 'K': "К", 'L': "Л", 'M': "М", 'N': "Н",
	'O': "О", 'P': "П", 'Q': "К", 'R': "Р", 'S': "С", 'T': "Т", 'U': "У",
	'V': "В", 'W': "В", 'X': "Х", 'Y': "Й", 'Z': "З",
}

func MavzeNameHint(mahallaUz, uz, ru, en string) *Text {
	if uz == "" || strings.Contains(strings.ToLower(mahallaUz), strings.ToLower(uz)) {
		return nil
	}
	t := NewText(uz, ru, en)
	return &t
}

func MavzeMemberHint(uz, ru []string) *Text {
	if len(uz) == 1 {
		t := MahallaName(uz[0], ru[0])
		return &t
	}
	join := func(names []string, and string) string {
		return strings.Join(names[:len(names)-1], ", ") + and + names[len(names)-1]
	}
	return &Text{Uz: join(uz, " va ") + " mahallalari", Ru: "махалли " + join(ru, " и "), En: join(uz, " and ") + " mahallas"}
}
