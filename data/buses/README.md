# Tashkent buses: 23 lines for the O‘rganish quiz

`buses.json` holds 23 city bus routes of Tashkent, in the order the owner approved them
(`_geoshafaq_claude/research/P1111-buses.md`). For each route there is:

- one line (one direction, end to end, one piece, `[lon, lat]` with 5 decimals, simplified to about 15 m);
- its two ends;
- 5–8 main stops in route order. The first stop is `from` and the last is `to`. Each stop's point is a real
  OpenStreetMap bus stop that lies 60 m or less from the line;
- the names in Uzbek, Russian and English. We wrote the names ourselves.

Made 2026-12-03/04. The top-level `osm` field is the date of the OSM data that was read.

## Where it comes from

| Part | Source |
|---|---|
| Route lines, bus stops | OpenStreetMap through Overpass, read 2026-12-03 13:49 UTC: the 19 route relations in the table below and every bus stop in the Tashkent box |
| Roads for the parts we built | Geofabrik's Uzbekistan extract, 2026-12-01 20:58 UTC, routed with a local OSRM. The profile was the car profile with bus/psv access and `highway=busway` added, and residential and service roads made slow so that the router keeps to the streets buses use |
| Route changes since 2026-11-11 | The carrier's public Telegram (t.me/s/tshtxuz), posts up to 8637 (2026-12-03). One of them touches our routes: **11 was extended on 26 Nov** from Beltepa along Beltepa ko‘chasi to Ibn Sino-1 (post 8624) |
| Stop order and the street a route takes (looked at only) | Wikiroutes (route pages edited Oct 2026) and 2GIS (route texts and screenshots of 2026-11-11). We used them to read the stop order, which street, and where each listed stop stands, so that we could pick the right OSM stop. Nothing from them was copied: no geometry and no names |

**Licence:** OpenStreetMap data, © OpenStreetMap contributors, ODbL. The game already shows OSM credit.
Wikiroutes, 2GIS and Yandex are proprietary. We only looked at them and copied nothing.

## How each line was made

`source` takes one of three values:

- `osm`: OSM's relation as it is. We chained the member ways in order, flipped ways where needed, joined
  gaps of 100 m or less, and trimmed the line at the two end stops.
- `osm-repaired`: OSM's line with a hole or an end fixed by us.
- `built`: the route is not in OSM. We built it on OSM roads.

For built routes, each stop in Wikiroutes' stop list was matched to an OSM bus stop by name and by place
(within 130 m, on the side of the road the bus uses). The router then went through those stops. Where OSM
has no stop, a point on the nearest OSM road told the router which street to take. Stops that forced a
detour, a U-turn or the wrong side of the road were dropped.

| # | source | OSM relation (version) | how |
|---|---|---|---|
| 131 | built | – | Stop order from Wikiroutes (46 of its 47 stops are on the line). Uses route 8's own stops from Janubiy vokzal to Chilonzor. OSM has no stop at the Olimpiya hotel, so the line ends on Muxbir ko‘chasi opposite the hotel |
| 24 | osm | 1950381 (127) | as it is |
| 8 | osm | 19902170 (21) | as it is |
| 9T | osm | 19923551 (33) | as it is. OSM's `name` says "2 avtobus" and its `ref` uses a Cyrillic "Т"; we ignore both |
| 38 | osm | 19892577 (20) | one 37 m gap joined. This is the whole direction; the other direction has a 2.3 km hole |
| 116 | built | – | Stop order from Wikiroutes (39 of 39 stops on the line) |
| 14 | osm | 19964757 (21) | as it is |
| 67 | built | – | Stop order from Wikiroutes (34 of 34 stops on the line). Uses route 57's stops from Oybek to Bobur bog‘i and route 11's stops from Xalq sudi to the airport |
| 12 | osm | 19934969 (19) | as it is |
| 93 | osm-repaired | 19901536 (26) | Food City → Bektemir yo‘li rebuilt: OSM's own ways inside the market were put in order, then OSM roads (the ring road, Toshkent yo‘li) cover the 2.4 km hole. After that comes OSM's long whole piece (20.7 km) |
| 58 | osm-repaired | 20708365 (8) | starts at Darxon maydoni, as the carrier runs it (OSM starts one stop earlier); one 24 m gap joined |
| 115 | built | – | Stop order from Wikiroutes (44 of 44 stops on the line). OSM has no stops from Salar to Bog‘ishamol, so the router got a point on the right street for each Wikiroutes stop |
| 17 | osm | 1866150 (91) | ends at the first pass of Chorsu savdo markazi (OSM then loops round the block) |
| 5 | osm | 19874860 (28) | as it is |
| 40 | osm | 20507556 (11) | as it is |
| 44 | osm | 20591927 (11) | ends at the first pass of Chorsu mehmonxonasi |
| 13 | osm | 19938781 (19) | as it is |
| 11 | osm-repaired | 10996573 (81) | extended 565 m along Beltepa ko‘chasi to Ibn Sino-1 (carrier, 26 Nov 2026) |
| 23 | osm | 20219453 (14) | as it is |
| 32 | osm | 20414392 (13) | as it is |
| 51 | osm | 20619377 (7) | as it is |
| 28 | osm-repaired | 20299593 (26) | start rebuilt: from Yangiobod east along Shohsanam ko‘chasi, Ohangaron yo‘li and Shohimardon ko‘chasi to the Gastronom stop. OSM went straight north here; Wikiroutes and 2GIS both show this loop |
| 57 | osm | 20704131 (7) | as it is |

Where a bus cannot turn left, OSM's line runs on, turns back and returns along the same street. On the
quiz's map such a spur reads as a mistake, so the tips are cut (`despike.py`: any vertex where the line
turns back by more than 140°, until none is left; the ends never move): 9T and 32 at To‘qimachilik
instituti, 12 at Qo‘yliq, 13 and 23 near Pedagogika texnikumi, 40 and 93, about 4.6 km in all, plus two by
hand after the Yandex check (below). Every main stop
stays within 36 m of its line. Lines that leave the city border: 24 (Do‘rmon) and 115 (Salar), at their
outer ends.

## How it was checked

- Every line was compared with Wikiroutes' stop places. On all 23 routes, 0–1 Wikiroutes stops are
  more than 80 m from our line, apart from the known ends: 11's old Beltepa terminal, 17's loop at
  Chorsu, and 38's last stop (Oriyat, 240 m off the line, where 2GIS says "Sergeli 10"). The stop order
  matches. 13 differs for about 300 m at Qovunchi ko‘chasi.
- 2GIS route texts: the ends agree.
- **Yandex Maps, 2026-12-04, all 23** (`checked`): each route opened on yandex.uz/maps in the owner's
  Chrome, our line drawn over Yandex's own at the same scale (a page overlay, nothing saved from
  Yandex), the whole route at zoom 12 and any doubtful stretch at zoom 14. All 23 have the same two
  ends, the same main streets in the same order and no hole. Notes: 58's last 1.5 km at Do‘stlik-2
  runs one block from Yandex's, through the same neighbourhood to the same last stop; 38, 23, 28 and
  57 are loops on Yandex (out and back), and our line is the one direction; some ends carry another
  nearby name on Yandex (67 "Beg‘ubor mahallasi", 44 "Jar sport kompleksi", 32 "Choshtepa
  mahallasi", 28 "Onkologiya markazi"). Two spurs that Yandex doesn't have were cut by hand
  (`despike.py`'s `BY_HAND`: 32 at Erkin, 28 north of Shohimardon).

## Refreshing

The working scripts are outside git, in `tmp/P1111/buses/build/` (see its `NOTES.md`):

- `fetch.sh`: the Overpass reads;
- `lines_osm.py`: the OSM lines;
- `run_built.py`, `repair93.py`, `repair28.py`: the built and repaired parts. They need OSRM in Docker
  (`ghcr.io/project-osrm/osrm-backend`) with a bus profile: OSRM's `car.lua` with `bus` and `psv`
  access allowed and `highway=busway` added at 60 km/h, residential roads slowed to 12, unclassified
  to 18 and service to 6, which keeps the router off side streets (the profile file itself was not
  kept);
- `assemble.py`: names, stops and `buses.json`;
- `despike.py`: cuts the out-and-back spurs, in place; `finish.py`: English names, ends cut at the end stops;
- `compare_ref.py`: the Wikiroutes check;
- `check_png.py`: the pictures.

Re-read the relations; any route whose `version` has changed needs checking again. Also read the
carrier's Telegram for changes since the last read.
