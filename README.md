# api-geo-shafaq

The server of [geo-shafaq](https://github.com/hakim-134/geo-shafaq), a street-level geography
game for Uzbekistan. It picks every round's panorama, keeps the clock and scores the guesses;
the game only shows what it is sent. It serves no pages.

Based on [BeloGuessr](https://github.com/NotiLo-A/BeloGuessr) by NotiLo-A. The first version
(the live-rooms server) is kept in `_v0/` and as the git tag `v0`.

## Run locally

Go 1.26+, Docker, and a Postgres (16 or newer, with PostGIS) and a Redis (or Valkey). On the
owner's laptop those are the machine's shared `postgres` and `redis` containers (Docker network
`infra`); the API gets the database `shafaq_lcl` and Redis database 1.

```bash
cp .envrc.example .envrc && direnv allow    # PGPASSWORD: the Postgres password
make up        # the database shafaq_lcl with PostGIS, in the `postgres` container
make setup     # downloads the OSM extract, then places, the world atlas, the panorama library and the maps
make run       # the API on :8131
make smoke     # plays a whole demo game against it
```

Or the server in Docker, rebuilt from this tree: `make lcl` (`docker-compose.lcl.yml`: one
container, migrations at start, then the worker and the API on :8131).

`make test` runs the unit tests, and the integration tests too when `TEST_DATABASE_URL` is set
(each test gets its own throwaway database).

## The contract

`api/openapi.yaml` is the one source of truth between the two repos. Change it first, then
`make gen` here (server types) and `npm run gen` in geo-shafaq (client types). SQL lives in
`queries/` and `migrations/`; `make gen` also runs sqlc.

## Layout

| Where | What |
|---|---|
| `cmd/api` | the HTTP API |
| `cmd/worker` | background jobs (River, in Postgres): Yandex usage warning, cleanup; the players' Telegram bot |
| `cmd/roomsim` | plays a live room with many players against a running API (`go run ./cmd/roomsim`); redeploy meanwhile and the room should just finish |
| `cmd/matchsim` | plays rated demo duels and a lone queue check against a running local API with `STRANGERS` on (`DATABASE_URL` names its database; `go run ./cmd/matchsim -players 4`) |
| `cmd/tools` | `migrate`, `places`, `world`, `border`, `mahallas`, `mavzes`, `v0`, `demo`, `maps`, `tag`, `stats`, `google`, `setup`; `reports`, `suspects` (rated-duel flags over 30 days), `ban`, `unban`, `photo-off`, `photo-on` (moderation) |
| `internal/game` | solo games: round picking, the clock, hints, scoring; challenges (`challenge.go`): fixed panoramas, one try each, a leaderboard |
| `internal/card` | draws a challenge's picture for link previews (`card.png`), in the game's fonts |
| `internal/room` | live rooms: the room in memory, saved to Valkey after every change; each player's rounds saved as their own game |
| `internal/maps` | maps: the official four, every place's own map (`place-<slug>`, made the first time someone picks the place), and mixes (`mix-<hash>`, `POST /v1/maps/mix`: several maps as one, each round from the parts in turn, scored by its part's own size, kept in `rounds.size_km`); the round picker |
| `internal/provider` | the panorama providers behind one interface: `yandex`, `google`, `demo`. `PROVIDERS` are what players get (and what the menu counts); `TEST_PROVIDERS` play only in games that name them; `DAILY_CAPS` are each one's daily budget |
| `internal/platform` | logging, and error tracking: Error lines also go to GlitchTip when `GLITCHTIP_DSN` is set |
| `deploy/` | the server: Caddy, Prometheus, Loki/Alloy, Grafana (dashboard), the db image with pgBackRest, `deploy.sh`, `env.example` |
| `internal/places` | the place tree from OSM, "where is this point"; panoramas per place and the player's progress there |
| `internal/score`, `internal/rules` | the score formula and the one rule set |
| `internal/players` | guests (🦉 "Ukki 42": the avatar's word and a number), accounts, sessions, merging, the name filter, photos |
| `internal/learn` | O‘rganish's quizzes, progress and bests (below) |
| `internal/match`, `internal/rating` | duels with strangers: the waiting queue in memory; Elo after a rated duel (below) |
| `internal/auth` | checks Telegram's and Google's sign-in proofs (Mini App `initData`, Google ID tokens) |
| `internal/httpapi` | handlers for the generated routes, CORS, the write check, metrics |
| `internal/store` | sqlc output; never edit by hand |
| `data/v0` | v0's panorama pools, the seed of the library |
| `data/buses` | Tashkent's popular bus routes (`buses.json`: line, ends and main stops), from OpenStreetMap; how it was made is in `data/buses/README.md` |
| `data/metro` | Tashkent's metro (`metro.json`: four lines, their tracks and 50 stations in order, the five meetings, the quizzes' order), from OpenStreetMap, names ours; how it was made and checked is in `data/metro/README.md`. Also the source of a round's nearest metro station and of a panorama's hardness |
| `data/mavzes` | KADASTR: `mavzes.tsv`, the mavze of each Tashkent and Qibray mahalla, researched by hand (decision 0031) |

KADASTR: `shafaq-tools border -mahallas <path>` redraws the Mirzo Ulug‘bek / Yashnobod border from the cadastre’s mahallas (decision 0023) and re-tags every panorama. `setup` uses the file named by `KADASTR_MAHALLAS` when present.
To restore OpenStreetMap’s line, run `shafaq-tools places -pbf <extract>`, then `shafaq-tools tag`. Unset `KADASTR_MAHALLAS` to keep that line on future setup runs.

## Players and accounts

Everyone plays from the first visit as a guest (`POST /v1/session`). Signing in only adds a
way back from another device; nothing is lost:

- **Telegram, through the bot.** The game asks for a one-time code (`/v1/auth/telegram/start`)
  and opens `t.me/<bot>?start=login_<code>` (a link on a phone, a QR code on a laptop). The
  player presses Start; the worker's bot confirms the code; the game, asking every few seconds
  (`/v1/auth/telegram/check`), is signed in. Works on any address, `localhost` included.
- **Telegram Mini App.** Opened inside Telegram, the page has Telegram's signed `initData` and
  signs in by itself (`/v1/auth/telegram/webapp`).
- **Google.** Google's own button gives an ID token, checked against Google's keys
  (`/v1/auth/google`). Off until `GOOGLE_CLIENT_ID` is set; free, no Maps billing.

What a sign-in does: a new identity is added to the current player (a guest becomes an
account). An identity that already has an account: a guest moves into it with its games and
this device's session; an account gets a merge offer that the player confirms
(`/v1/auth/merge`), after which everything of the other account (games, identities, its
devices' sessions) belongs to this one. The last identity cannot be unlinked.

Preferences (`/v1/me/prefs`, the compass style for now) are kept on the player, in
`users.prefs`, so every device gets them; they come back with `/v1/me`.

Names: 2–24 characters, checked by the name filter (`internal/players/names.go`: rude words in
Uzbek, Russian and English in either script or with digits for letters, and staff-like names).
A player can report another one from their page; `shafaq-tools reports` lists the reports,
`shafaq-tools ban <id|name> [reason]` stops that player from starting games (the ban follows
merges), `unban` lifts it.

Signed-in players can upload a JPEG, PNG or WebP of up to 1 MiB, with each side from 64 to 4096 pixels and at most 16 million pixels in total. The server crops the centre and keeps one 256 × 256 JPEG per player in Postgres, with the original metadata stripped. `shafaq-tools photo-off <id|name>` removes it, closes open photo reports and blocks uploads until `photo-on <id|name>`.

The bot (`TELEGRAM_BOT_TOKEN`, by default the alert bot) also greets players who write to it
and answers `/id` with the chat's IDs, which is how the owner finds `TELEGRAM_ALERT_CHAT`. Only
one program may read a bot's messages: the laptop and the server must not share a bot token.

## How a round works

1. `POST /v1/games/{id}/rounds`: the server picks a panorama from the map's places, first among
   the rules' `difficulty`, a slice of this map's places by `panoramas.hardness` (a street or
   district first, weighted, so small places still come up; no repeats; not too close to an
   earlier round) and sends only what the viewer needs. Yandex gets a point to search near; our
   own and demo panoramas get an opaque image URL with no position.
2. `.../shown`: the panorama is on screen and the clock starts (at the latest a minute after
   step 1). For Yandex the browser reports the panorama it actually opened; it must be within
   the map's snap distance, and the round is scored against it.
3. `.../hint`: hints start where the rules say (`hints.kind`) and narrow down: the region, then
   the district (each named, its outline shown on the map), then a circle that holds the place,
   each next one half the last. A name that tells nothing on this map is skipped.
4. `.../guess`: scored here, `5000 · e^(−10·d / (D·scale))`, D = the map's size. A guess more
   than 3 s after the deadline scores 0. The result carries `crowd` (`km`, `n`): other players'
   average on that panorama, rooms too, guessed and not late, when three or more played it.

A game with `rounds: 0` is endless: it goes on until the player calls `/finish` (after any
round); endless games stay out of the best score. `movement: move` plays as `nomove` where the
game's panoramas cannot walk.

A viewer that cannot open a panorama calls `.../fail`; the round gets another one, and a
panorama that fails three times is retired.

## Live rooms

Friends on one map, the same panorama at the same time, with the same rules as solo games.
`POST /v1/rooms` opens one (a 5-letter code, the caller hosts); every player's page keeps
`/v1/rooms/{code}/live` open, a WebSocket that joins the room with the session (no per-room
token) and brings its state after every change. Actions are plain requests that answer with
the state too: `shown`, `fail`, `hint`, `pin`, `guess` per round; `answers` in a race;
`start`, `next`, `hold`, `rules`, `quiz`, `kick`, `host` for the host; `leave`.

- **A round** ends when every present player answered, or at its deadline (the clock starts
  when the first viewer opens the panorama; after the first answer the others get 45 s).
  Whoever did not press Guess is scored by their last pin. A player whose page is gone (a
  reload, a deploy) is waited for 20 s; a host gone that long hands the room on.
- **A result** goes on by itself: 3 s for the reveal, then a 10 s ring (`nextMs` in the
  state; the deadline is in the snapshot, so it survives a deploy), then the next round, or the
  table after the last. The host's `next` goes at once ("Hozir"), `hold` stops the ring until
  their `next`. A room with nobody there doesn't go on.
- **The next game** (the host's `start` after the table, "Yana o‘ynash") brings new streets:
  its rounds keep away from the places the last game showed (`prev` in the snapshot), as long
  as the map has others.
- **A hint's cost:** every result (`RoundResult`, `RoomScore`) carries `base`, the score before
  hints, when they took points; the room table and history carry the hints taken in a game
  whose hints cost something. The formula stays in `internal/score`.
- **Surviving a deploy:** the room lives in the API's memory and is saved to Valkey
  (`room:<CODE>`) before anyone hears of a change. On SIGTERM the API closes the sockets with
  1012; the pages reconnect, and the next process loads the room on its first request, the
  clock going on from its deadline. One API process at a time.
- **History:** each finished round is written to Postgres into every player's own game
  (`games.mode = 'room'`, tied by `room_game`), so history, profiles, progress per place and
  merging count room games too; `GET /v1/games/{id}` adds the room's table.
- **A race** (P1111 3.6, "Do‘stlar bilan"): the host sets one of O‘rganish's quizzes (`quiz`,
  or `quiz` in `POST /v1/rooms`): a size from its levels, asked by `find` or `name` (a bus
  quiz always by `name`). The room keeps its street map and rules even at the daily panorama
  cap. After a 3 s countdown, everyone gets the quiz's first `size` items in the same shuffled
  order. Each racer answers at their own pace. Answers name the race and question, so a delayed
  answer cannot count toward a rematch. The server judges the shape and records the time.
  The race ends when all racers have left, when someone has finished and every present racer
  is done, or at its deadline (each question’s clock plus 3 s, plus 5 s for the race).
  Unanswered questions count as wrong. More right answers win, then less time. The podium shows
  each pick and time until the next game or lobby. Races award no Barg and create no games rows.
- **A saved race:** when a race ends it is written once to Postgres (`races`, and a
  `race_players` row per racer, those who left too: place, a tie in rights and time sharing
  it, rights, ms, and every answer's pick and time), so friends can go over it afterwards. Each
  racer's previous race at the same quiz and size is read first and shown on the podium
  (`previous`). If Postgres is away, finished races wait in the room snapshot across rematches
  and settings changes. The room retries every 5 s, with an immediate attempt on close and
  a limit of 20 failed attempts per race. Closed rooms with pending writes resume after a restart.
  Anyone with the link can read `GET /v1/races/{id}`. A player’s own races appear newest first at
  `GET /v1/me/races`. A guest’s saved races move with their account.
- **A duel** (P1111 5.1, GeoGuessr's way, `internal/room/duel.go`): the host's `rules` with
  `duel: true`. It takes exactly two: turning it on with more, or `start` with fewer, is 409
  `duel_two`; a third is `room_full` (`maxPlayers` 2). A duel plays streets: it drops the quiz,
  and a quiz turns it off. Both start with 6 000 health; after each round the lower score loses
  (higher − lower) × the higher scorer's own multiplier, rounded, at most what it has left; a
  tie hurts nobody. A round won adds 0.5 to the winner's multiplier (×1 at first), a tie to
  both. No clock until the first guess (the rules' time limit still caps a round), then the
  other has 15 s and their pin counts at the deadline. `rules.rounds` does not apply: it ends
  when a health is gone; after round 30, or when the map has no panorama left, by health (equal:
  a draw); when a player leaves, at once, the other winning (a kick ends it by health, so it
  never wins it). The deciding round's result already says `over` and `winner`; the ring or the
  host's `next` brings the table (`finish` does not end a duel). The state's `duel` has both
  sides' health and multipliers (in the lobby too), every result its round's hit; they live in
  the snapshot, not in Postgres. Each player's rounds are saved like any room game's, with
  `rounds: 0` in the rules (a duel's length isn't fixed: it stays out of the best score).
- **Strangers** (P1111 5.2–5.4, decision 0040): all behind `STRANGERS` (off by default, on in
  `docker-compose.lcl.yml`; `AppConfig.strangers` tells the game; off, `/v1/match` is 403
  `strangers_off`). The page calls `POST /v1/match` every 2 s; the queue lives in this process
  (`internal/match`), keyed by test providers, and forgets a caller silent for
  6 s. One queue, rated (accounts only, all of Uzbekistan): the closest ratings, anyone once
  the older has waited 10 s. `others` is the real count; no
  bots. A match opens a duel room nobody hosts (`RoomState.stranger`, `internal/room/stranger.go`),
  with the default rules, started when both pages are in (nobody in 20 s closes it). A
  duel's end moves both ratings once (`internal/rating`: Elo from 1 000, K 32, a draw ½, leaving
  loses; `rated_duels`); `GET /v1/ratings` is the top 50 and the caller's row. A rated guess within
  0.1 km in under 8 s of its panorama showing goes to `fair_flags` (`shafaq-tools suspects`).
- **Limits:** 12 players, 2 000 rooms per process, 4 pages per player and room, rate limits
  per player; a room nobody has open for 15 minutes closes.

## Places

KADASTR: Under decision 0023, `mahallas` holds source IDs, names and polygons separately from the place tree. Run `shafaq-tools mahallas -mahallas <path>` to replace one source atomically. With `KADASTR_MAHALLAS` set, `setup` imports the file just after the border redraw.
KADASTR: Decision 0023 adds `GET /v1/places/{district}/mahallas`. Its `at` rectangle places the drawing in the parent’s frame. A face at `/v1/places/mahalla-<ref>/face` uses that same district drawing. Both responses cache for a day.

`GET /v1/places/{slug}/map` draws a place's children for the place map (decisions 0015 and
0016 in the brief): one frame, Web Mercator with the longer side 1000 and y down, an SVG path and a point for
the name per child, simplified together (`ST_CoverageSimplify`) so neighbours share one border;
`?mark=a,b` adds other places as points. The same for everyone, so
it caches.

`GET /v1/places/{slug}/face` is a place's face, its picture wherever it is named (P1111 §5):
the same drawing of its parent's parts, and which one is the place. A region in Uzbekistan, a
district or town in its region, Tashkent city in Toshkent viloyati (a city under the country
that a region surrounds is drawn into the hole the region leaves for it), Uzbekistan alone
(`whole`). Drawn once per place and kept in memory; browsers keep it a day. Every map names its
face too (`face` on `MapSummary` and `MapRef`: the smallest place holding its places), and so
does every street a player has been on (`MyStreet.face`, and a street's `WalletEntry.face`): not
the city the street belongs to but the district they met it in, the one of their closest round
there (with no round of theirs, the district most of its panoramas are in).

`GET /v1/places/{slug}` (start at `uzbekistan`) is the place picker: the place, where it is,
and the places inside it, each with its panoramas on the players' providers and the player's
progress. Progress counts what the place is about: named streets (Tashkent and its districts),
districts (a region), regions (the country) or single spots. Seen = played a round there;
learned = a street or spot guessed within 500 m, a district or region with the pin inside it.
Maps of one place carry the same progress, and the place around it (`parent`) for "go wider".

## Learn

`internal/learn` builds the O‘rganish quizzes from the place tree on first use. The game runs
each session. The server supplies the level order, remembers the places each player knows
across quizzes, and keeps their best Sinov score and time for each quiz size. Guest progress
moves with the account on sign-in. Quizzes earn no Barg.

KADASTR: Decision 0023 adds a one-step quiz for each imported district, Qibray’s included. `shafaq-tools mahallas` strips the stray quotes and dots some SOATO names start with. Restart the API after importing or removing mahallas to refresh its in-memory drawings and quiz catalogue.
KADASTR: Decision 0031 groups whole mahallas into mavzes: any name people use between tuman and mahalla (a kvartal, a massiv, a daha, an old part of the city, in Qibray a shaharcha or village such as Salar). The list is `data/mavzes/mavzes.tsv`, in git because it holds names only, no borders: `#` comments, then the tab-separated header `district mahalla mavze_uz mavze_ru kind source`, one row per mahalla (`mahalla` is its `name_uz`, an empty `mavze_ru` is the Uzbek name, `kind` is kvartal, mavze, massiv, daha, area, shaharcha or qishloq, `source` is a note). `shafaq-tools mavzes` replaces every mavze with the file’s in one transaction, run after importing mahallas (`setup` does both together). Each district groups its own mahallas by mavze name. The key is the name slug (`salar`) unless the name slug occurs in several districts, in which case each key adds the district slug with its trailing `-tumani` removed (`chorsu-olmazor`, `chorsu-shayhontohur`). A row whose mahalla isn’t found in its district is logged and skipped. The district’s `/mavzes` drawing and each `mavze-<key>` face use its mahalla frame. Districts with at least three mavzes also get a quiz. Restart the API to refresh drawings and quizzes.
KADASTR: To remove mavzes, delete all rows in `mavze_mahallas` and `mavzes`, then delete `learned` rows where `item LIKE 'mavze-%'`, `learn_bests` rows where `quiz LIKE 'mavzes-%'` and `races` rows where `quiz LIKE 'mavzes-%'`; remove `data/mavzes/`.
KADASTR: To remove decision 0023, unset `KADASTR_MAHALLAS`, delete `mahallas` rows where `source = 'soato'`, `learned` rows where `item LIKE 'mahalla-%'`, `learn_bests` rows where `quiz LIKE 'mahallas-%'`, and `races` rows where `quiz LIKE 'mahallas-%'`. Restore the OSM border with the places and tag commands above, remove the code marked `KADASTR:`, regenerate and restart.

### Tashkent's buses

`buses-toshkent` (topic `buses`, one step) quizzes the routes of `data/buses/buses.json` in the file's order, the busiest first; its items are `bus-<number>` in lower case (`bus-9t`), named by the number. It exists only when the file has routes and the place `toshkent` exists. The file is built into the binary: rebuild after changing it (restart after importing places). `GET /v1/places/toshkent/buses` draws every route in the frame of `/v1/places/toshkent/map` (the file's WGS 84 points go through Web Mercator and the map's `x0`, `y1`, `k`): the path, a `label` halfway along the line, its `box`, and the main stops. Any other place, or no routes, is a 404. Drawn once per process; browsers keep it a day.


### Tashkent's metro

Six quizzes (P1209, decision 0044), the steps of the metro card in this order, each with its own items so each keeps its own progress; all area `toshkent`, one step, only when the file parses and `toshkent` exists: `metro-lines` (`metroline-<x>`, 50: a station lit, pick its line), `metro-stations` (`metro-<x>`, 50: tap the named station's dot), `metro-meetings` (10: each meeting asked two ways, `metromeet-<lineA>-<lineB>`, two lines named, and `metropair-<a>`, a station named, its pair on the other line; every meeting once with the two ways taking turns, then every meeting the other way, so a level of 5 asks five meetings; a race never asks one meeting's two questions one after the other, `learn.Item.Group`), `metro-neighbours` (`metroside-<x>`, 50: pick the named and lit station's neighbours by name among six keys), `metro-order` (16: `metroorder-<line>-<i>-<j>`, stretches of five stations from the first end with the last five closing the line, taking turns line by line, then each whole line `metroorder-<line>`, shortest first: tap the names in order) and `metro-names` (`metroname-<x>`, 50: name the lit dot); levels follow the count (5, 10, 20, 50; meetings 5, 10; order 5, 10, 16). `internal/places/metro.go` parses and checks the file once (line slugs as the contract names them, unique stations, meetings across two lines, `order` exactly the 50). `GET /v1/places/toshkent/metro` draws the tracks and stations in the frame of `/v1/places/toshkent/map` (`internal/places/city_frame.go`, shared with the buses); any other place is a 404; drawn once per process, cached a day. Every metro quiz can be raced in a room: the server forces the kind (`name` for lines, neighbours, order and names; `find` for stations and meetings) and the clock per question (10 s lines and names, 15 s stations and meetings, 20 s neighbours, 60 s order). The race target of an item is its `learn.Item.Answer` (never sent to clients), else its place, else its id, and `learn.Right` judges a pick of up to 1024 characters against it: a plain slug must be equal; `a>b>c` (a stretch or line) wants exactly those stations in order or reversed; `a+b` (neighbours) the same set, none twice; `a|b` (a meeting) either station. The nearest metro after a round (`places.Lookup`, within 3 km) and a panorama's hardness (`RateHardness`) read the same 50 stations; migration 00029 removed the old 49-station rows from `pois`.

### World atlas

`shafaq-tools world` replaces the countries and plain land from `data/world/` in one
transaction. `setup` runs it just after `places`. Restart the API after replacing an existing atlas to refresh
the in-memory drawings and quiz catalogue. The atlas is for learning only.

At `GET /v1/places/{slug}/map`, `dunyo` draws the six continents. Each continent
(`osiyo`, `yevropa`, `afrika`, `shimoliy-amerika`, `janubiy-amerika`, `okeaniya`)
draws its countries, with neighbouring land as plain ground. The shapes have names in
Uzbek, Russian and English, and even the smallest countries have a label point.
At `/v1/places/{slug}/face`, `country-uz` and the other `country-<a2>` slugs show
the country in its continent, a continent shows its place in the world, and `dunyo`
shows the whole world. Drawings cache for a day. On `dunyo` a continent is its countries'
pieces inside its frame (and each country's largest piece, so Russia's mainland is Europe's);
far pieces such as French Guiana are plain ground. The API draws all seven at start
(`WarmWorld`), so no player waits the seconds the first drawing takes.

Importing the atlas adds 21 quizzes after the Uzbekistan quizzes. Each continent has
`countries-<area>`, `flags-<area>` and `capitals-<area>`, ordered by country area.
The three `dunyo` quizzes take continents in turn and ask in two steps, continent then
country. Country and flag quizzes cover 195 countries. Capital quizzes cover 193,
omitting Israel and Palestine. An answer counts across quizzes asking the same item ID.

## Streets I miss

Each player's private `miss-<id>` map. `POST /v1/games` on it rewrites its sources to the streets been on
and not yet guessed within 500 m (`SyncMissed`), and `Pick.Frame` plays it on the street map's box and
size, so the box can't give the last street away. `GET /v1/me/missed` is the list. Its games set no record.

## Barg and the shop

`internal/barg`: `barg_ledger` is append-only (a trigger refuses edits and deletes; only a merge moves rows), a
balance is its sum, and a unique key makes every entry happen once. `internal/game/earn.go` says what earns: a
street learned, a district learned, a challenge won (a few a day). The shop's items and fixed prices are
`barg.Shop`; what a player owns is `shop_owned`, what they wear is in `users.prefs`. [Decision 0021](https://github.com/hakim-134/_geoshafaq_claude/blob/main/decisions/0021-barg.md).

## Yandex usage

The free key allows about 100 panorama views a day and no paid products; going over again and
again gets the key blocked for good. Two counts, one warning a day at 80% (in the log, and on
Telegram if `TELEGRAM_ALERT_TOKEN`/`_CHAT` are set; to find the chat ID, write to the bot
while the worker runs and send `/id`, in a private chat or a group, and it answers with the ID):

- **Ours**: every round handed out (`provider_usage`, the `shafaq_panorama_views_today` metric).
- **Yandex's own**, which is the one that decides a block (free terms §4.3): the worker reads it
  every 10 minutes from the Developer's Account API when `YANDEX_CABINET_KEY` is set
  (developer.tech.yandex.ru → Connect API → Developer's Account API; metric
  `shafaq_yandex_requests_today`). It is higher than ours: the browser also calls `locate`,
  and every step in a Move round loads a panorama.

Days run by Moscow time, as Yandex resets its limits. Buy the commercial license before launch.

## Daily caps and the guess map

Every provider can have a daily budget in rounds, `DAILY_CAPS` (`google=160,yandex=900`; the
default `google=160` keeps Google inside its free 5 000 panoramas a month). At its cap a provider
gets no new rounds until midnight, Moscow time:

- a round goes to another provider the game allows, if there is one;
- a game that already started still finishes on its provider (a few rounds over, never a game
  cut in half);
- a new game that only has capped providers is refused with `daily_cap`, and the game says
  "today's panoramas are used up, come back tomorrow".

The worker tells the owner at 80% of a cap and when it is reached (log and Telegram), once a
day each. The cap counts rounds handed out, as `provider_usage` does: for Yandex that is less
than Yandex's own count (see above), so a Yandex cap meant to stay under the free limit should
sit well below 100.

Each round also says which map it must be guessed on, `guessMap`, when the provider's terms
tie its panoramas to its own map: `yandex` (free terms §6.1.1), `google` (Maps terms
§3.2.3(e)). The web guesses on Yandex's map today; on Google day it switches by this field.

## The server

`docker-compose.yml` is the whole server: Caddy (HTTPS) in front of the game's files and the
API; `migrate`, `api`, `worker`; Postgres 17 + PostGIS with pgBackRest, and Valkey; Prometheus,
Loki with Alloy, Grafana and GlitchTip. Its settings and secrets are in `.env` next to it on the
server (`deploy/env.example`). Deploys are by hand, there is no CI: `deploy/deploy.sh` on the
server pulls `main`, rebuilds, migrates and restarts.

- **Metrics:** each binary serves Prometheus metrics on `METRICS_ADDR` (never public); Grafana's
  "Shafaq Geo" dashboard is provisioned from `deploy/grafana/`.
- **Logs:** JSON on stderr (`LOG_FORMAT=json`); Alloy ships every container's lines to Loki.
- **Errors:** every Error log line (a panic, a 5xx, a failed job) goes to GlitchTip when
  `GLITCHTIP_DSN` is set (`internal/platform/errors.go`).
- **Backups:** `deploy/postgres/`: WAL archived continuously, full backup on Sundays,
  differential on other nights, encrypted, to S3-compatible storage (`BACKUP_*`); every Sunday
  `restore-test.sh` restores the backup beside the live database and compares them. By hand:
  `docker compose exec -u postgres db restore-test.sh`.
- Health: `/v1/health`; readiness (database and Valkey): `/v1/ready`.

Data: places, streets, metro and bus lines © OpenStreetMap contributors (ODbL).
