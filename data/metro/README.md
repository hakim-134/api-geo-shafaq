# Tashkent's metro: four lines and 50 stations for O‘rganish

`metro.json` holds Tashkent's metro as it runs on 2026-12-09 (P1209 1.1,
`_geoshafaq_claude/plans/P1209.md`):

- `lines`: the four lines in the game's order: Chilonzor, O‘zbekiston, Yunusobod and the Circle
  line (Halqa yo‘li). Each has its names in Uzbek, Russian and English, its colour, the OSM
  relation it came from, its stations in order along the line, and its track (`line`, `[lon, lat]`
  with 5 decimals, from the first station to the last, simplified to about 8 m);
- each station: `slug` (`metro-<name>`, the quiz items' place), its names, `at` (the OSM
  stop position on the track) and `osm` (that node's id);
- `meetings`: the five places where two lines meet, as the two stations a rider changes between;
- `order`: the 50 stations in the quizzes' order, easy first (the ladder's 5, 10, 20, all): the
  stations most people know first, the lines taking turns at the start, the Circle line last.

Made 2026-12-09. The top-level `osm` field is the date of the OSM data that was read.

## Where it comes from

| Part | Source |
|---|---|
| Tracks, station points, order | OpenStreetMap through Overpass, read 2026-12-09 13:59 UTC: route relations 2456703 (Chilonzor, 17 stops), 2460690 (O‘zbekiston, 11), 2458136 (Yunusobod, 8), 11649100 (Circle, 14); their `stop` members (stop positions) are the stations, in the relation's order. Each track is the relation's own ways chained; all four chain whole, with no gap |
| Names | Written by us, as the stations' own signs spell them (below) |
| Colours | Yandex's map and OSM (below) |
| Meetings | Wikipedia's list of stations (four transfers) and the news on Chinor and Qipchoq (below) |

**Licence:** OpenStreetMap data, © OpenStreetMap contributors, ODbL. The game already shows OSM credit.
Yandex, Wikipedia and the news sites were only read; nothing was copied from Yandex.

## How it was made

1. The four relations were read with their member ways' geometry (`out geom`) and their stop nodes'
   tags (the OSM API).
2. Each line's ways were chained end to end (the ways meet exactly; no gap to join), trimmed at the
   first and last stop, simplified (Douglas–Peucker, 8 m). Every stop lies on its track (0 m off).
3. The O‘zbekiston line runs Do‘stlik → Beruniy in OSM; ours runs Beruniy → Do‘stlik, as the plan
   names it, so it was turned round. The others keep OSM's direction.
4. Names, colours and meetings were set by hand (`names.py`), then everything checked over Yandex's
   map.

## The names

Uzbek, as the stations' signs and Yandex's map spell them; Russian as Yandex's map gives them
(the names Russian-speaking riders use, often not a transliteration: Пушкинская, Дружба народов,
Национальный парк, Машиностроителей, Строителей); English the same as Uzbek, as the signs show.
Sources: Yandex's map in Uzbek and in Russian (2026-12-09), a scheme of the metro dated January
2026 (tashtrans.uz), the government's naming decision No. 349 of 9 August 2023 (as reported by
UzDaily and Spot.uz), Wikipedia, OSM. The choices where they disagree:

| We write | Others | Why |
|---|---|---|
| Sergeli | Sirg‘ali (en Wikipedia; a second label on Yandex) | the 2023 decision named it Sergeli (UzDaily, Spot.uz); Yandex's station label and the 2026 scheme say Sergeli; the district is Sergeli |
| Mingo‘rik | Ming O‘rik (the 2026 scheme, Yandex's transfer icon, en Wikipedia) | Yandex's own label on the Yunusobod line, uz Wikipedia and OSM write it as one word, as Uzbek writes such names; the planned line is "Mingo‘rik – Janubiy vokzal" |
| Olmazor | Almazor (OSM's `name:uz`), Алмазар | the Uzbek name; Алмазар in Russian |
| Olmos | Алмас (OSM's `name`) | Yandex and the scheme |
| Qipchoq | Qipchok (OSM) | Yandex and the scheme |
| Tolariq | Tolarik (OSM) | Yandex and the scheme |
| Buyuk Ipak Yo‘li, Amir Temur Xiyoboni, Mustaqillik Maydoni, Xalqlar Do‘stligi, Milliy Bog‘ | lower-case second words (Uzbek spelling rules) | the signs, the scheme and Yandex capitalise each word |

Lines: Chilonzor yo‘li, O‘zbekiston yo‘li, Yunusobod yo‘li and Halqa yo‘li (the Circle line; its
full name is "O‘zbekiston mustaqilligining 30 yilligi yo‘li", the "Yer usti halqa yo‘li").
`o‘` and `g‘` are written with ‘ (U+2018), as everywhere in the game.

## The colours

Red, blue and green for the first three lines, as every source has them. **The Circle line is
purple** (`#8e44d9`): Yandex's map draws it purple and OSM tags it `#9933FF`. A January 2026 scheme
(tashtrans.uz, an information portal's, not the operator's) draws it amber; no scheme of the
operator's own was found (its sites were down or refused a secure connection on 2026-12-09). Amber
would also be the game's own gold, which means "known", so purple stands apart from everything
in light and dark. Change it here if the operator's scheme says otherwise.

## The meetings

| Line | Station | Station | Line |
|---|---|---|---|
| Chilonzor | Paxtakor | Alisher Navoiy | O‘zbekiston |
| Chilonzor | Amir Temur Xiyoboni | Yunus Rajabiy | Yunusobod |
| O‘zbekiston | Oybek | Mingo‘rik | Yunusobod |
| O‘zbekiston | Do‘stlik | Texnopark | Circle |
| Chilonzor | Chinor | Qipchoq | Circle |

Each pair stands 180–210 m apart. **Chinor and Qipchoq** were joined by a passage when Turon and
Qipchoq opened (March 2024), and Chinor's rebuild (closed in June, reopened 29 July 2026) made it
direct; unlike the other four the change is paid (podrobno.uz; spot.uz, 2026-07-28; anhor.uz on
the reopening). It is where a rider goes from the Chilonzor line to the Circle line, so the game
teaches it as a meeting.

## How it was checked

**Yandex Maps, 2026-12-09, all four lines**: our tracks and dots drawn over Yandex's own map
through its JS API (a page of ours, in headless Chrome, at zoom 12, 14 and the centre at 15, in
Uzbek and in Russian; the screenshots stay outside git). Every one of the 50 stations has Yandex's metro
icon within about 30 m of our dot; each line has the same two ends and the same stations in the
same order; neither has a station the other lacks. The tracks follow Yandex's lines; two small
differences on the Chilonzor line (a 100–150 m bend between Xalqlar Do‘stligi and Paxtakor, a
corner between Mustaqillik Maydoni and Amir Temur Xiyoboni) are OSM's real alignment against
Yandex's smoother drawing, kept. Yandex draws a faint unnamed line on past Do‘stlik (a service track, by the look of it);
it carries no passengers and is left out. The working pictures are in `tmp/P1209/metro/check/`.

## Refreshing

The working scripts are outside git, in `tmp/P1209/metro/build/`:

- `lines.py`: chains, trims and simplifies the four relations (reads `osm/routes.json`, the
  Overpass answer to `relation(id:2456703,2460690,2458136,11649100);out geom;`, and `osm/stops.json`,
  the OSM API's `nodes.json?nodes=…` for the stop members);
- `names.py`: the names, colours, meetings and the quiz order;
- `assemble.py`: writes `metro.json`.

Re-read the relations when a station opens (none is dated for 2027; the Mingo‘rik – Janubiy
vokzal line is planned). A new station needs its names in `names.py` and a place in `order`.
