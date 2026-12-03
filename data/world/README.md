# The world's countries (P1111 3.4)

The data behind O‘rganish's world quizzes: countries on the map, flags, capitals. Checked and
drafted in P1111 0.4 (2026-11-11); the reasoning is in the knowledge base,
`_geoshafaq_claude/research/P1111-world.md`. Loaded into Postgres by `shafaq-tools world`.

| File | What | Source | Licence |
|---|---|---|---|
| `world.topojson` | All land at 1:50m, lon/lat, one feature per asked country (`kind: q`, `id` = ISO alpha-2, upper case) and plain land (`kind: land`: dependencies, Western Sahara, Siachen, Antarctica …), redrawn to the UN's own map | Natural Earth 5.1.1 `ne_50m_admin_0_countries` + `ne_50m_admin_0_breakaway_disputed_areas` | public domain ("Made with Natural Earth") |
| `countries.json` | The 195 asked countries (193 UN members, Holy See, Palestine): `a2` (lower case), `a3`, `continent` (slug), `name` and `capital` in uz/ru/en; `capital` is null for Israel and Palestine (never asked) | names: Unicode CLDR 49; capitals: Wikidata (P36), fixed by hand | CLDR: Unicode License v3; Wikidata: CC0 |

## The UN's map

Crimea is Ukraine's, the Golan Syria's; Western Sahara is drawn and never asked; Kosovo,
Taiwan, Northern Cyprus, Somaliland, Hong Kong, Macao and Åland are merged into Serbia, China,
Cyprus, Somalia, China and Finland; Kashmir's lines are kept and the area never asked.
Antarctica is not drawn.

## Continents

As a school atlas in Uzbekistan groups them. Russia is in Europe; Türkiye, Kazakhstan, Cyprus
and the Caucasus in Asia; Egypt in Africa; Central America and the Caribbean in North America.

| Slug | uz | ru | en | Countries |
|---|---|---|---|---|
| `osiyo` | Osiyo | Азия | Asia | 48 |
| `yevropa` | Yevropa | Европа | Europe | 44 |
| `afrika` | Afrika | Африка | Africa | 54 |
| `shimoliy-amerika` | Shimoliy Amerika | Северная Америка | North America | 23 |
| `janubiy-amerika` | Janubiy Amerika | Южная Америка | South America | 12 |
| `okeaniya` | Okeaniya | Океания | Oceania | 14 |
| `dunyo` (the world) | Dunyo | Мир | World | 195 |

## Frames

Each drawing: projected in PostGIS, the longer side 1000, y down, `ST_CoverageSimplify`
1.5 frame units for the world and 2 for a continent, island specks under 2 units² dropped
(each country keeps its largest piece), `ST_AsSVG` precision 1. A continent's own countries
are clipped to its box below; the other land is clipped to the extent of those countries,
widened by 3 %. Label point: the centre of the largest circle inside the country (unsimplified).

| Drawing | Projection | Box (lon0, lat0, lon1, lat1) |
|---|---|---|
| `dunyo` | `+proj=eqearth +lon_0=0 +datum=WGS84 +units=m +no_defs` | −180, −58, 180, 84 |
| `yevropa` | `+proj=laea +lat_0=52 +lon_0=15 +datum=WGS84 +units=m +no_defs` | −25, 34, 50, 71.5 |
| `osiyo` | `+proj=laea +lat_0=30 +lon_0=90 +datum=WGS84 +units=m +no_defs` | 25, −12, 150, 56 |
| `afrika` | `+proj=laea +lat_0=2 +lon_0=17 +datum=WGS84 +units=m +no_defs` | −26, −36, 64, 38 |
| `shimoliy-amerika` | `+proj=laea +lat_0=40 +lon_0=-100 +datum=WGS84 +units=m +no_defs` | −170, 7, −50, 84 |
| `janubiy-amerika` | `+proj=laea +lat_0=-20 +lon_0=-60 +datum=WGS84 +units=m +no_defs` | −92, −56, −30, 13 |
| `okeaniya` | `+proj=laea +lat_0=-15 +lon_0=160 +datum=WGS84 +units=m +no_defs` | 110, −48, 200, 20 (crosses 180°: `ST_WrapX(geom, -30, 360)` first) |

Measured with these: the world 65 KB as SVG paths (22 KB gzipped), a continent 21–55 KB.
