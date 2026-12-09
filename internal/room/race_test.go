package room

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hakim-134/api-geo-shafaq/internal/game"
	"github.com/hakim-134/api-geo-shafaq/internal/learn"
	"github.com/hakim-134/api-geo-shafaq/internal/provider"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

// fakeQuizzes is the learn service for tests.
type fakeQuizzes map[string]learn.RaceQuiz

func (f fakeQuizzes) RaceQuiz(_ context.Context, id string) (learn.RaceQuiz, error) {
	q, ok := f[id]
	if !ok {
		return q, learn.ErrNotFound
	}
	return q, nil
}

func raceItems(prefix, target string, n int) []learn.RaceItem {
	items := make([]learn.RaceItem, n)
	for i := range items {
		items[i] = learn.RaceItem{ID: fmt.Sprintf("%s%02d", prefix, i), Target: fmt.Sprintf("%s%02d", target, i)}
	}
	return items
}

var testQuizzes = fakeQuizzes{
	"uz-regions":     {Topic: "regions", Area: "uzbekistan", Steps: 1, Levels: []int{5, 10, 14}, Items: raceItems("r", "r", 14)},
	"flags-world":    {Topic: "flags", Area: "dunyo", Steps: 2, Levels: []int{5, 10}, Items: raceItems("flag-", "country-", 10)},
	"buses-toshkent": {Topic: learn.TopicBuses, Area: "toshkent", Steps: 1, Levels: []int{5, 7}, Items: raceItems("bus-", "bus-", 7)},
}

// fakeRaces is Postgres for races: it keeps what is saved, and may be away.
type fakeRaces struct {
	saved []RaceRecord
	away  bool
	prev  map[uuid.UUID]Previous
}

func (f *fakeRaces) SaveRace(_ context.Context, rec RaceRecord) (map[uuid.UUID]Previous, error) {
	if f.away {
		return nil, errors.New("postgres is away")
	}
	f.saved = append(f.saved, rec)
	return f.prev, nil
}

type raceFixture struct {
	t     *testing.T
	clock time.Time
	hub   *Hub
	races *fakeRaces
	rm    *Room
	ids   []uuid.UUID
	pages []*page
}

// newRace is a room in its lobby with players' pages joined, the first one hosting; no
// Postgres (races are saved to fakeRaces).
func newRace(t *testing.T, players int) *raceFixture {
	t.Helper()
	f := &raceFixture{t: t, clock: time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC), races: &fakeRaces{}}
	f.hub = &Hub{
		Store: &memStore{m: map[string][]byte{}}, Games: &game.Service{Reg: &provider.Registry{}},
		Quizzes: testQuizzes, Races: f.races, Now: func() time.Time { return f.clock }, rooms: map[string]*Room{},
	}
	f.rm = &Room{hub: f.hub, st: state{Code: "RACES", Phase: Lobby, GameRows: map[uuid.UUID]uuid.UUID{}}, conns: map[Conn]uuid.UUID{}}
	f.hub.rooms[f.rm.st.Code] = f.rm
	for range players {
		f.join()
	}
	return f
}

func (f *raceFixture) join() uuid.UUID {
	f.t.Helper()
	who := Who{ID: uuid.New(), Name: fmt.Sprintf("🐼_%02d", len(f.ids))}
	p := &page{}
	must(f.t, f.rm.Join(context.Background(), p, who))
	f.ids = append(f.ids, who.ID)
	f.pages = append(f.pages, p)
	return who.ID
}

func (f *raceFixture) tick(d time.Duration) {
	f.clock = f.clock.Add(d)
	f.hub.Tick(context.Background())
}

// race sets the quiz and starts it, then waits out the countdown.
func (f *raceFixture) race(q Quiz) {
	f.t.Helper()
	ctx := context.Background()
	must(f.t, f.rm.SetQuiz(ctx, f.ids[0], &q))
	must(f.t, f.rm.Start(ctx, f.ids[0]))
	f.tick(raceCountdown)
}

// answer is a racer's answer to question n: right or wrong.
func (f *raceFixture) answer(id uuid.UUID, n int, right bool) error {
	pick := "nowhere"
	if right {
		pick = f.rm.st.Race.Targets[n-1]
	}
	return f.rm.Answer(context.Background(), id, f.rm.st.Race.ID, n, pick)
}

func (f *raceFixture) after(d time.Duration) { f.clock = f.clock.Add(d) }

func runsOf(v *View) []Run {
	if v.Race == nil {
		return nil
	}
	return v.Race.Runs
}

func TestARaceStartsFromTheLobby(t *testing.T) {
	f := newRace(t, 2)
	ctx := context.Background()
	a, b := f.ids[0], f.ids[1]
	q := Quiz{ID: "uz-regions", Size: 5, Kind: QuizFind}
	if err := f.rm.SetQuiz(ctx, b, &q); !errors.Is(err, ErrNotHost) {
		t.Fatalf("only the host sets the quiz: %v", err)
	}
	must(t, f.rm.SetQuiz(ctx, a, &q))
	if v := f.rm.View(b); v.Phase != Lobby || v.Quiz == nil || *v.Quiz != q || v.Race != nil || v.Max != 5 {
		t.Fatalf("the lobby should show the quiz: %+v", v)
	}
	if err := f.rm.Start(ctx, b); !errors.Is(err, ErrNotHost) {
		t.Fatalf("only the host starts: %v", err)
	}
	must(t, f.rm.Start(ctx, a))
	v := f.rm.View(b)
	if v.Phase != Playing || v.Games != 1 || v.Round != nil || len(v.Results) != 0 || v.Race == nil || v.Max != 5 {
		t.Fatalf("a race should be on, with no round: %+v", v)
	}
	first := []string{"r00", "r01", "r02", "r03", "r04"}
	if got := slices.Sorted(slices.Values(v.Race.Questions)); !slices.Equal(got, first) {
		t.Fatalf("the questions should be the quiz's first 5: %v", v.Race.Questions)
	}
	if v.Race.StartsIn == nil || *v.Race.StartsIn != raceCountdown || v.Race.Remaining != nil || len(v.Race.Runs) != 2 {
		t.Fatalf("a 3 s countdown, a run per player: %+v", v.Race)
	}
	if err := f.answer(a, 1, true); !errors.Is(err, game.ErrWrongPhase) {
		t.Fatalf("an answer during the countdown: %v", err)
	}
	if err := f.rm.SetQuiz(ctx, a, nil); !errors.Is(err, game.ErrWrongPhase) {
		t.Fatalf("the quiz changed during a race: %v", err)
	}
	f.tick(raceCountdown)
	v = f.rm.View(a)
	if v.Race.StartsIn != nil || v.Race.Remaining == nil || *v.Race.Remaining != 5*(15*time.Second+racePause)+raceSlack {
		t.Fatalf("5 questions to find: 5 × (15 s + 3 s) + 5 s: %+v", v.Race)
	}
}

func TestARaceIsJudgedByTheServer(t *testing.T) {
	f := newRace(t, 3)
	ctx := context.Background()
	a, b, c := f.ids[0], f.ids[1], f.ids[2]
	f.race(Quiz{ID: "uz-regions", Size: 5, Kind: QuizName})

	late := f.join() // joins during the race: watches it
	if err := f.answer(late, 1, true); !errors.Is(err, ErrNotInRoom) {
		t.Fatalf("a player who joined during the race answered: %v", err)
	}
	if err := f.answer(a, 2, true); !errors.Is(err, game.ErrBadInput) {
		t.Fatalf("a skipped question: %v", err)
	}
	if err := f.answer(a, 0, false); !errors.Is(err, game.ErrBadInput) {
		t.Fatalf("question 0: %v", err)
	}

	// a: all right in 4 s; b: one wrong, in 3 s; c: all right in 6 s
	f.after(time.Second)
	must(t, f.answer(b, 1, false))
	must(t, f.answer(b, 1, true)) // a retry changes nothing
	must(t, f.rm.Answer(ctx, c, f.rm.st.Race.ID, 1, ""))
	if run := f.rm.st.Race.run(b); run.Answered != 1 || run.Rights != 0 || run.Ms != 1000 {
		t.Fatalf("b's first answer, wrong at 1 s: %+v", run)
	}
	if run := f.rm.st.Race.run(c); run.Answered != 1 || run.Rights != 0 {
		t.Fatalf("an empty pick (the clock ran out) is wrong: %+v", run)
	}
	for n := 2; n <= 5; n++ {
		must(t, f.answer(b, n, true))
	}
	f.after(time.Second)
	for n := 1; n <= 5; n++ {
		must(t, f.answer(a, n, true))
	}
	if v := f.rm.View(c); v.Phase != Playing || v.Players[0].Total != 5 || v.Players[1].Total != 4 {
		t.Fatalf("c still racing, totals are the rights: %+v", v)
	}
	f.tick(time.Second) // c is there: the race waits for them
	if f.rm.st.Phase != Playing {
		t.Fatal("the race ended before c finished")
	}
	f.after(2 * time.Second)
	must(t, f.rm.Answer(ctx, c, f.rm.st.Race.ID, 2, f.rm.st.Race.Targets[1]))
	for n := 3; n <= 5; n++ {
		must(t, f.answer(c, n, true))
	}
	v := f.rm.View(late)
	if v.Phase != Final || v.Race == nil || v.Race.Remaining != nil || v.Max != 5 {
		t.Fatalf("everyone done: the podium: %+v", v)
	}
	got := runsOf(v)
	if got[0].Player != a || got[0].Rights != 5 || got[0].Ms != 2000 {
		t.Fatalf("a first, all right: %+v", got)
	}
	// b and c both have 4 rights: b was faster
	if got[1].Player != b || got[1].Ms != 1000 || got[2].Player != c || got[2].Rights != 4 || got[2].Ms != 5000 {
		t.Fatalf("best first: more rights, then less time: %+v", got)
	}
	if err := f.answer(a, 5, true); err != nil {
		t.Fatalf("a retry after the end: %v", err)
	}
	if err := f.answer(late, 1, true); !errors.Is(err, ErrNotInRoom) {
		t.Fatalf("a watcher on the podium: %v", err)
	}
}

func TestARaceEndsAtItsDeadline(t *testing.T) {
	f := newRace(t, 2)
	a, b := f.ids[0], f.ids[1]
	f.race(Quiz{ID: "flags-world", Size: 5, Kind: QuizFind})
	length := 5*(25*time.Second+racePause) + raceSlack // two steps: 25 s a question
	if r := f.rm.View(a).Race.Remaining; r == nil || *r != length {
		t.Fatalf("5 flags to find in two steps: %v", r)
	}
	// judged by the shape: the flag's country, not the flag
	must(t, f.rm.Answer(context.Background(), a, f.rm.st.Race.ID, 1, f.rm.st.Race.Questions[0]))
	f.after(10 * time.Second)
	must(t, f.answer(a, 2, true))
	f.tick(length - 10*time.Second)
	if f.rm.st.Phase != Playing {
		t.Fatal("the race ended before its deadline")
	}
	if err := f.answer(a, 3, true); err != nil {
		t.Fatalf("an answer right at the deadline still counts: %v", err)
	}
	f.tick(guessGrace + time.Second)
	v := f.rm.View(b)
	if v.Phase != Final {
		t.Fatalf("the race should end at its deadline: %s", v.Phase)
	}
	ms := int(length / time.Millisecond)
	runs := runsOf(v)
	if runs[0].Player != a || runs[0].Answered != 3 || runs[0].Rights != 2 || runs[0].Ms != ms || runs[0].Done {
		t.Fatalf("a: 3 answered, 2 right, the race's length: %+v", runs[0])
	}
	if runs[1].Player != b || runs[1].Answered != 0 || runs[1].Rights != 0 || runs[1].Ms != ms {
		t.Fatalf("b: nothing, the race's length: %+v", runs[1])
	}
	if err := f.answer(a, 4, true); !errors.Is(err, game.ErrWrongPhase) {
		t.Fatalf("an answer after the race: %v", err)
	}
}

func TestARaceDoesNotWaitForSomeoneGone(t *testing.T) {
	f := newRace(t, 2)
	a := f.ids[0]
	f.race(Quiz{ID: "uz-regions", Size: 5, Kind: QuizFind})
	f.rm.Drop(context.Background(), f.pages[1]) // b's phone locks
	for n := 1; n <= 5; n++ {
		must(t, f.answer(a, n, true))
	}
	if f.rm.st.Phase != Playing {
		t.Fatal("b is waited for awayGrace")
	}
	f.tick(awayGrace)
	if f.rm.st.Phase != Final {
		t.Fatal("the race should end without b, away longer than awayGrace")
	}
	if run := f.rm.st.Race.run(f.ids[1]); run.Done || run.Ms != int(awayGrace/time.Millisecond) {
		t.Fatalf("b gets the race's length: %+v", run)
	}
}

func TestSetQuizChecksTheQuiz(t *testing.T) {
	f := newRace(t, 1)
	ctx := context.Background()
	a := f.ids[0]
	for _, q := range []Quiz{
		{ID: "nowhere", Size: 5, Kind: QuizFind},
		{ID: "uz-regions", Size: 7, Kind: QuizFind},
		{ID: "uz-regions", Size: 5, Kind: "type"},
	} {
		if err := f.rm.SetQuiz(ctx, a, &q); !errors.Is(err, game.ErrBadInput) {
			t.Fatalf("%+v: %v", q, err)
		}
	}
	must(t, f.rm.SetQuiz(ctx, a, &Quiz{ID: "buses-toshkent", Size: 7, Kind: QuizFind}))
	if q := f.rm.View(a).Quiz; q == nil || q.Kind != QuizName {
		t.Fatalf("a bus quiz is asked by name: %+v", q)
	}
}

func metroFake(topic string, targets ...string) fakeQuizzes {
	items := make([]learn.RaceItem, len(targets))
	for i, t := range targets {
		items[i] = learn.RaceItem{ID: fmt.Sprintf("item-%d", i), Target: t}
	}
	return fakeQuizzes{topic + "-toshkent": {Topic: topic, Area: "toshkent", Steps: 1, Levels: []int{len(items)}, Items: items}}
}

func TestMetroQuizzesRaceWithTheirOwnKindAndClock(t *testing.T) {
	for _, c := range []struct {
		topic, kind string
		clock       time.Duration
	}{
		{learn.TopicMetroLines, QuizName, 10 * time.Second},
		{learn.TopicMetroStations, QuizFind, 15 * time.Second},
		{learn.TopicMetroMeetings, QuizFind, 15 * time.Second},
		{learn.TopicMetroNeighbours, QuizFind, 20 * time.Second},
		{learn.TopicMetroOrder, QuizName, 60 * time.Second},
		{learn.TopicMetroNames, QuizName, 10 * time.Second},
	} {
		for _, asked := range []string{QuizFind, QuizName} {
			f := newRace(t, 1)
			id := c.topic + "-toshkent"
			f.hub.Quizzes = metroFake(c.topic, "metro-a", "metro-b", "metro-c", "metro-d", "metro-e")
			q := Quiz{ID: id, Size: 5, Kind: asked}
			must(t, f.rm.SetQuiz(t.Context(), f.ids[0], &q))
			if got := f.rm.View(f.ids[0]).Quiz; got == nil || got.Kind != c.kind {
				t.Fatalf("%s asked as %s: %+v", c.topic, asked, got)
			}
			must(t, f.rm.Start(t.Context(), f.ids[0]))
			race := f.rm.st.Race
			if want := race.StartAt.Add(5*(c.clock+racePause) + raceSlack); !race.Deadline.Equal(want) {
				t.Fatalf("%s: deadline %v, want %v", c.topic, race.Deadline, want)
			}
		}
		f := newRace(t, 1)
		f.hub.Quizzes = metroFake(c.topic, "metro-a", "metro-b", "metro-c", "metro-d", "metro-e")
		q := Quiz{ID: c.topic + "-toshkent", Size: 5, Kind: QuizFind}
		// Create checks a quiz with the same hub.quiz (its map rules need a catalogue).
		if checked, _, err := f.hub.quiz(t.Context(), q); err != nil || checked.Kind != c.kind {
			t.Fatalf("create with %+v: %+v, %v", q, checked, err)
		}
	}
}

func TestAMetroPickIsJudgedByTheTargetsShape(t *testing.T) {
	f := newRace(t, 1)
	a := f.ids[0]
	long := strings.Repeat("é", 1024)
	f.hub.Quizzes = metroFake(learn.TopicMetroOrder, "metro-a>metro-b>metro-c", "metro-a>metro-b>metro-c", "metro-a+metro-b", "metro-a|metro-b", "metro-a")
	f.race(Quiz{ID: "metro-order-toshkent", Size: 5, Kind: QuizName})
	race := f.rm.st.Race
	// answer each in its asked order: the right shape, but half a sequence for the first long one
	right := map[string]string{"metro-a>metro-b>metro-c": "metro-c>metro-b>metro-a", "metro-a+metro-b": "metro-b+metro-a", "metro-a|metro-b": "metro-b", "metro-a": "metro-a"}
	for n, target := range race.Targets {
		pick := right[target]
		if n == slices.Index(race.Targets, "metro-a>metro-b>metro-c") {
			pick = "metro-a>metro-b" // half the stations: wrong
		}
		must(t, f.rm.Answer(t.Context(), a, race.ID, n+1, pick))
	}
	if got := race.run(a).Rights; got != 4 {
		t.Fatalf("rights %d, want 4 of 5", got)
	}
	// the length of a pick
	f = newRace(t, 1)
	f.hub.Quizzes = metroFake(learn.TopicMetroNames, "metro-a", "metro-a", "metro-a", "metro-a", "metro-a")
	f.race(Quiz{ID: "metro-names-toshkent", Size: 5, Kind: QuizName})
	race = f.rm.st.Race
	must(t, f.rm.Answer(t.Context(), f.ids[0], race.ID, 1, long))
	if err := f.rm.Answer(t.Context(), f.ids[0], race.ID, 2, long+"é"); !errors.Is(err, game.ErrBadInput) {
		t.Fatalf("1025 runes: %v", err)
	}
	if err := f.rm.Answer(t.Context(), f.ids[0], race.ID, 2, "metro-a\n"); !errors.Is(err, game.ErrBadInput) {
		t.Fatalf("a control character: %v", err)
	}
}

// Kesishmalar asks each meeting both ways: a race never asks them one after the other.
func TestAMeetingIsNeverAskedTwiceInARow(t *testing.T) {
	var items []learn.RaceItem
	for _, m := range []string{"a", "b", "c", "d", "e"} {
		items = append(items,
			learn.RaceItem{ID: "metromeet-" + m, Target: "metro-" + m + "|metro-x", Group: "meeting-" + m},
			learn.RaceItem{ID: "metropair-" + m, Target: "metro-x", Group: "meeting-" + m})
	}
	for range 300 {
		f := newRace(t, 1)
		f.hub.Quizzes = fakeQuizzes{"metro-meetings-toshkent": {Topic: learn.TopicMetroMeetings, Area: "toshkent", Steps: 1, Levels: []int{5, 10}, Items: items}}
		f.race(Quiz{ID: "metro-meetings-toshkent", Size: 10, Kind: QuizFind})
		race := f.rm.st.Race
		if len(race.Questions) != 10 || len(slices.Compact(slices.Sorted(slices.Values(race.Questions)))) != 10 {
			t.Fatalf("every question once: %v", race.Questions)
		}
		for i := 1; i < len(race.Questions); i++ {
			if a, b := race.Questions[i-1], race.Questions[i]; a[len(a)-1] == b[len(b)-1] {
				t.Fatalf("one meeting twice in a row: %v", race.Questions)
			}
		}
		for i, id := range race.Questions {
			if want := items[slices.IndexFunc(items, func(it learn.RaceItem) bool { return it.ID == id })].Target; race.Targets[i] != want {
				t.Fatalf("question %s has target %s, want %s", id, race.Targets[i], want)
			}
		}
	}
}

func TestApart(t *testing.T) {
	item := func(id, group string) learn.RaceItem { return learn.RaceItem{ID: id, Group: group} }
	ids := func(items []learn.RaceItem) string {
		var out []string
		for _, it := range items {
			out = append(out, it.ID)
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct {
		in   []learn.RaceItem
		want string
	}{
		{[]learn.RaceItem{item("a1", "a"), item("a2", "a"), item("b1", "b")}, "a1 b1 a2"},                     // later
		{[]learn.RaceItem{item("b1", "b"), item("a1", "a"), item("a2", "a")}, "a2 b1 a1"},                     // nowhere later: earlier
		{[]learn.RaceItem{item("x", ""), item("y", ""), item("z", "")}, "x y z"},                              // no groups: as shuffled
		{[]learn.RaceItem{item("a1", "a"), item("a2", "a")}, "a1 a2"},                                         // nowhere apart
		{[]learn.RaceItem{item("a1", "a"), item("a2", "a"), item("b1", "b"), item("b2", "b")}, "a1 b1 a2 b2"}, // two at once
	} {
		if got := ids(apart(c.in)); got != c.want {
			t.Errorf("apart(%s) = %s, want %s", ids(c.in), got, c.want)
		}
	}
}

func TestBackToStreetsClearsTheRace(t *testing.T) {
	f := newRace(t, 1)
	ctx := context.Background()
	a := f.ids[0]
	f.race(Quiz{ID: "uz-regions", Size: 14, Kind: QuizFind})
	first := slices.Clone(f.rm.st.Race.Questions)
	f.tick(time.Hour) // the deadline ends it
	if f.rm.st.Phase != Final || f.rm.View(a).Race == nil {
		t.Fatal("the podium keeps the race")
	}
	if f.rm.pending() {
		t.Fatal("a race has no games rows for Postgres")
	}
	// a rematch: a fresh order
	must(t, f.rm.Start(ctx, a))
	if v := f.rm.View(a); v.Games != 2 || slices.Equal(v.Race.Questions, first) {
		t.Fatalf("a new race, in a new order: %+v", v.Race)
	}
	f.tick(time.Hour)
	must(t, f.rm.SetQuiz(ctx, a, nil))
	if v := f.rm.View(a); v.Phase != Lobby || v.Quiz != nil || v.Race != nil || f.rm.st.Race != nil {
		t.Fatalf("back to streets: the lobby, no quiz, no race: %+v", v)
	}
}

func TestARaceSurvivesARestart(t *testing.T) {
	f := newRace(t, 2)
	a := f.ids[0]
	f.race(Quiz{ID: "uz-regions", Size: 5, Kind: QuizFind})
	f.after(time.Second)
	must(t, f.answer(a, 1, true))

	data, err := f.hub.Store.Load(context.Background(), f.rm.st.Code)
	must(t, err)
	loaded := &Room{hub: f.hub, conns: map[Conn]uuid.UUID{}}
	must(t, json.Unmarshal(data, &loaded.st))
	before, _ := json.Marshal(f.rm.st.Race)
	after, _ := json.Marshal(loaded.st.Race)
	if string(before) != string(after) || loaded.st.Quiz == nil || *loaded.st.Quiz != *f.rm.st.Quiz {
		t.Fatalf("the snapshot lost the race:\n%s\n%s", before, after)
	}
	f.rm = loaded
	f.after(time.Second)
	must(t, f.answer(a, 2, true))
	if run := loaded.st.Race.run(a); run.Answered != 2 || run.Rights != 2 || run.Ms != 2000 {
		t.Fatalf("the race goes on after a restart: %+v", run)
	}

	// a snapshot from before races loads without one
	var old state
	must(t, json.Unmarshal([]byte(`{"code":"OLDER","phase":"lobby","players":[],"done":[]}`), &old))
	if old.Quiz != nil || old.Race != nil {
		t.Fatalf("an old snapshot: %+v", old)
	}
}

func sum(times []int) int {
	n := 0
	for _, ms := range times {
		n += ms
	}
	return n
}

func TestARaceKeepsEveryAnswer(t *testing.T) {
	f := newRace(t, 2)
	ctx := context.Background()
	a, b := f.ids[0], f.ids[1]
	f.race(Quiz{ID: "uz-regions", Size: 5, Kind: QuizFind})
	targets := f.rm.st.Race.Targets

	f.after(1200 * time.Millisecond)
	must(t, f.answer(a, 1, true))
	must(t, f.answer(a, 1, false)) // a retry adds nothing
	f.after(800 * time.Millisecond)
	must(t, f.rm.Answer(ctx, a, f.rm.st.Race.ID, 2, "")) // its clock ran out
	f.after(3 * time.Second)
	must(t, f.answer(a, 3, false))
	run := f.rm.st.Race.run(a)
	if want := []string{targets[0], "", "nowhere"}; !slices.Equal(run.Picks, want) || !slices.Equal(run.Times, []int{1200, 800, 3000}) {
		t.Fatalf("a's picks and times, in order: %q %v", run.Picks, run.Times)
	}
	if sum(run.Times) != run.Ms {
		t.Fatalf("the times add up to the run's ms: %v, %d", run.Times, run.Ms)
	}
	v := f.rm.View(b)
	if v.Race.ID == uuid.Nil || v.Race.ID != f.rm.st.Race.ID {
		t.Fatalf("the view carries the race's id: %v", v.Race.ID)
	}
	if got := v.Race.Runs[0]; got.Player != a || got.Picks != nil || got.Times != nil {
		t.Fatalf("the live view includes answer details: %+v", got)
	}

	f.after(2 * time.Second)
	for n := 1; n <= 5; n++ {
		must(t, f.answer(b, n, n%2 == 1))
	}
	f.after(500 * time.Millisecond)
	must(t, f.answer(a, 4, true))
	must(t, f.answer(a, 5, true))
	if f.rm.st.Phase != Final {
		t.Fatal("everyone is done")
	}
	for _, run := range f.rm.View(a).Race.Runs {
		kept := f.rm.st.Race.run(run.Player)
		if !slices.Equal(kept.Picks, run.Picks) || !slices.Equal(kept.Times, run.Times) {
			t.Fatalf("podium details differ from run: %+v", run)
		}
		if len(run.Picks) != 5 || len(run.Times) != 5 || sum(run.Times) != run.Ms {
			t.Fatalf("a finished run: 5 picks and times adding up to its ms: %+v", run)
		}
	}
	if b := f.rm.st.Race.run(b); !slices.Equal(b.Times, []int{7000, 0, 0, 0, 0}) {
		t.Fatalf("b answered all at once at 7 s: %v", b.Times)
	}
}

func TestARaceIsSavedOnceWhenItEnds(t *testing.T) {
	f := newRace(t, 3)
	ctx := context.Background()
	a, b, c := f.ids[0], f.ids[1], f.ids[2]
	f.races.away = true
	f.races.prev = map[uuid.UUID]Previous{b: {Rights: 2, Ms: 9000}}
	f.race(Quiz{ID: "uz-regions", Size: 5, Kind: QuizName})
	id := f.rm.st.Race.ID

	// c: 4 right at 1 s, then leaves; a and b: all right at 5 s, a tie
	f.after(time.Second)
	for n := 1; n <= 5; n++ {
		must(t, f.answer(c, n, n > 1))
	}
	must(t, f.rm.Quit(ctx, c))
	f.after(4 * time.Second)
	for n := 1; n <= 5; n++ {
		must(t, f.answer(a, n, true))
		must(t, f.answer(b, n, true))
	}
	if f.rm.st.Phase != Final || len(f.races.saved) != 0 || f.rm.st.Race.Saved || f.rm.st.Race.Tries != 1 {
		t.Fatalf("Postgres is away: the podium, nothing saved yet: %+v", f.rm.st.Race)
	}
	f.tick(time.Second)
	if f.rm.st.Race.Tries != 1 {
		t.Fatal("tried again before persistEvery")
	}
	f.races.away = false
	f.tick(persistEvery)
	if len(f.races.saved) != 1 || !f.rm.st.Race.Saved {
		t.Fatalf("the tick saves it once Postgres is back: %d saved", len(f.races.saved))
	}
	rec := f.races.saved[0]
	if rec.ID != id || rec.Room != "RACES" || rec.Quiz != *f.rm.st.Quiz || rec.Topic != "regions" || rec.Area != "uzbekistan" ||
		len(rec.Questions) != 5 || !rec.StartedAt.Equal(f.rm.st.Race.StartAt) || rec.EndedAt.Sub(rec.StartedAt) != 5*time.Second {
		t.Fatalf("the race as saved: %+v", rec)
	}
	places := map[uuid.UUID]int{}
	for _, rc := range rec.Racers {
		places[rc.Player] = rc.Place
	}
	if len(rec.Racers) != 3 || places[a] != 1 || places[b] != 1 || places[c] != 3 || rec.Racers[2].Player != c {
		t.Fatalf("a and b tie for 1st, c (who left) 3rd: %+v", rec.Racers)
	}
	if rc := rec.Racers[2]; rc.Rights != 4 || rc.Ms != 1000 || !rc.Done || len(rc.Picks) != 5 || rc.Picks[0] != "nowhere" {
		t.Fatalf("c's run: %+v", rc)
	}
	for i, id := range f.ids {
		for _, rc := range rec.Racers {
			if rc.Player == id && rc.Seat != i {
				t.Fatalf("seat is the room's order, not the place: %v is %d, saved %d", id, i, rc.Seat)
			}
		}
	}
	runs := runsOf(f.rm.View(a))
	for _, run := range runs {
		if (run.Player == b) != (run.Previous != nil) {
			t.Fatalf("only b raced this quiz before: %+v", run)
		}
	}
	if p := f.rm.st.Race.run(b).Previous; *p != (Previous{Rights: 2, Ms: 9000}) {
		t.Fatalf("b's previous race: %+v", p)
	}

	f.tick(persistEvery)
	f.tick(persistEvery)
	must(t, f.rm.Start(ctx, a)) // a rematch
	if len(f.races.saved) != 1 {
		t.Fatalf("saved twice: %d", len(f.races.saved))
	}
	if f.rm.st.Race.ID == id || f.rm.st.Race.Saved {
		t.Fatal("a rematch is a new race")
	}
}

func TestARaceLostToPostgresIsGivenUp(t *testing.T) {
	f := newRace(t, 1)
	a := f.ids[0]
	f.races.away = true
	f.race(Quiz{ID: "uz-regions", Size: 5, Kind: QuizFind})
	for n := 1; n <= 5; n++ {
		must(t, f.answer(a, n, true))
	}
	for range persistTries {
		f.tick(persistEvery)
	}
	if race := f.rm.st.Race; !race.Saved || race.Tries != persistTries || len(f.races.saved) != 0 {
		t.Fatalf("given up after persistTries: %+v", race)
	}
}

func TestARaceEndsWhenItsRoomCloses(t *testing.T) {
	f := newRace(t, 2)
	a := f.ids[0]
	f.race(Quiz{ID: "flags-world", Size: 10, Kind: QuizFind})
	must(t, f.answer(a, 1, true))
	f.rm.mu.Lock()
	f.rm.close(context.Background())
	f.rm.mu.Unlock()
	if len(f.races.saved) != 1 || f.races.saved[0].Racers[0].Player != a || f.races.saved[0].Racers[0].Done {
		t.Fatalf("a room that closes mid-race saves it: %+v", f.races.saved)
	}
}

func TestAnOldRaceSnapshotLoads(t *testing.T) {
	f := newRace(t, 1)
	a := f.ids[0]
	f.race(Quiz{ID: "uz-regions", Size: 5, Kind: QuizFind})
	f.after(time.Second)
	must(t, f.answer(a, 1, true))
	// as an older version saved it: no id, no picks, no times
	f.rm.st.Race.ID, f.rm.st.Race.Topic, f.rm.st.Race.Area = uuid.Nil, "", ""
	for _, run := range f.rm.st.Race.Runs {
		run.Picks, run.Times = nil, nil
	}
	f.rm.save(context.Background())
	data, err := f.hub.Store.Load(context.Background(), f.rm.st.Code)
	must(t, err)
	loaded := &Room{hub: f.hub, conns: map[Conn]uuid.UUID{}}
	must(t, json.Unmarshal(data, &loaded.st))
	loaded.raceLoaded()
	f.rm = loaded
	if race := loaded.st.Race; race.ID == uuid.Nil || !race.Saved {
		t.Fatalf("an old race gets an id and is not saved: %+v", race)
	}
	f.after(time.Second)
	must(t, f.answer(a, 2, false))
	if run := loaded.st.Race.run(a); !slices.Equal(run.Picks, []string{"", "nowhere"}) || !slices.Equal(run.Times, []int{0, 1000}) {
		t.Fatalf("the answers it kept none of, empty: %q %v", run.Picks, run.Times)
	}
}

// Integration (Postgres): a room made with a quiz, then a street game after a race plays and is
// saved as before; the race wrote no games.
func TestAStreetGameAfterARace(t *testing.T) {
	f := setup(t, 2)
	ctx := context.Background()
	f.hub.Quizzes = testQuizzes
	a, b := f.users[0].ID, f.users[1].ID
	if _, err := f.hub.Create(ctx, f.users[0], "city", roomRules(1, 0), &Quiz{ID: "nowhere", Size: 5, Kind: QuizFind}); !errors.Is(err, game.ErrBadInput) {
		t.Fatalf("a room with an unknown quiz: %v", err)
	}
	rm, err := f.hub.Create(ctx, f.users[0], "city", roomRules(1, 0), &Quiz{ID: "uz-regions", Size: 5, Kind: QuizFind})
	must(t, err)
	for _, u := range f.users {
		must(t, rm.Join(ctx, &page{}, u))
	}
	if v := rm.View(b); v.Quiz == nil || v.Quiz.ID != "uz-regions" {
		t.Fatalf("the room should race at its quiz: %+v", v.Quiz)
	}
	must(t, rm.Start(ctx, a))
	f.tick(raceCountdown)
	for _, id := range []uuid.UUID{a, b} {
		for n := 1; n <= 5; n++ {
			must(t, rm.Answer(ctx, id, rm.st.Race.ID, n, rm.st.Race.Targets[n-1]))
		}
	}
	if rm.View(a).Phase != Final {
		t.Fatal("the race should be over")
	}
	f.tick(persistEvery) // the ticks find nothing to write
	q := store.New(f.pool)
	for _, id := range []uuid.UUID{a, b} {
		hist, err := q.ListUserGames(ctx, store.ListUserGamesParams{UserID: id, Lim: 5})
		must(t, err)
		if len(hist) != 0 {
			t.Fatalf("a race wrote a game: %+v", hist)
		}
	}

	must(t, rm.SetQuiz(ctx, a, nil))
	must(t, rm.Start(ctx, a))
	v := rm.View(a)
	if v.Phase != Playing || v.Round == nil || v.Round.View.ImageURL == "" || v.Race != nil || v.Players[0].Total != 0 {
		t.Fatalf("a street round after the race: %+v", v)
	}
	must(t, rm.Shown(ctx, a, 1, nil))
	actual := rm.st.Round.Actual
	must(t, rm.Guess(ctx, a, 1, &actual))
	must(t, rm.Guess(ctx, b, 1, nil))
	must(t, rm.Next(ctx, a, false))
	v = rm.View(b)
	if v.Phase != Final || len(v.Results) != 1 || v.Players[0].Total != 5000 {
		t.Fatalf("the street game's table: %+v", v)
	}
	for _, id := range []uuid.UUID{a, b} {
		g, err := f.svc.Get(ctx, id, rm.st.GameRows[id])
		must(t, err)
		if g.Status != "finished" || len(g.Rounds) != 1 {
			t.Fatalf("the street game's row: %s, %d rounds", g.Status, len(g.Rounds))
		}
	}
}

// Integration (Postgres): a race is saved once when it ends, places shared by a tie; the next race
// at the same quiz and size gets each racer's previous one; an older snapshot's race still loads.
func TestARaceIsKept(t *testing.T) {
	f := setup(t, 3)
	ctx := context.Background()
	f.hub.Quizzes = testQuizzes
	a, b, c := f.users[0].ID, f.users[1].ID, f.users[2].ID
	q := Quiz{ID: "uz-regions", Size: 5, Kind: QuizName}
	rm, err := f.hub.Create(ctx, f.users[0], "city", roomRules(1, 0), &q)
	must(t, err)
	for _, u := range f.users {
		must(t, rm.Join(ctx, &page{}, u))
	}
	count := func(sql string, args ...any) int {
		t.Helper()
		var n int
		must(t, f.pool.QueryRow(ctx, sql, args...).Scan(&n))
		return n
	}

	// a and b: all right at 2 s, a tie; c: 2 right, then leaves
	must(t, rm.Start(ctx, a))
	f.tick(raceCountdown)
	first := rm.st.Race.ID
	must(t, rm.Answer(ctx, c, rm.st.Race.ID, 1, rm.st.Race.Targets[0]))
	must(t, rm.Answer(ctx, c, rm.st.Race.ID, 2, rm.st.Race.Targets[1]))
	must(t, rm.Quit(ctx, c))
	f.tick(2 * time.Second)
	for _, id := range []uuid.UUID{a, b} {
		for n := 1; n <= 5; n++ {
			must(t, rm.Answer(ctx, id, rm.st.Race.ID, n, rm.st.Race.Targets[n-1]))
		}
	}
	if rm.View(a).Phase != Final || !rm.st.Race.Saved {
		t.Fatal("the race should be over and saved")
	}
	if n := count(`SELECT count(*) FROM races WHERE id = $1 AND quiz = 'uz-regions' AND size = 5 AND kind = 'name'
		AND topic = 'regions' AND area = 'uzbekistan' AND cardinality(questions) = 5`, first); n != 1 {
		t.Fatalf("the race's row: %d", n)
	}
	type row struct {
		place, rights, ms int
		done              bool
		picks             []string
		times             []int32
	}
	rows := map[uuid.UUID]row{}
	pgRows, err := f.pool.Query(ctx, `SELECT user_id, place, rights, ms, done, picks, times FROM race_players WHERE race_id = $1`, first)
	must(t, err)
	for pgRows.Next() {
		var id uuid.UUID
		var r row
		must(t, pgRows.Scan(&id, &r.place, &r.rights, &r.ms, &r.done, &r.picks, &r.times))
		rows[id] = r
	}
	must(t, pgRows.Err())
	if len(rows) != 3 || rows[a].place != 1 || rows[b].place != 1 || rows[c].place != 3 {
		t.Fatalf("a and b share 1st, c 3rd: %+v", rows)
	}
	if r := rows[a]; r.rights != 5 || r.ms != 2000 || !r.done || len(r.picks) != 5 || len(r.times) != 5 || r.times[0] != 2000 {
		t.Fatalf("a's row: %+v", r)
	}
	if r := rows[c]; r.rights != 2 || r.done || len(r.picks) != 2 || r.ms != 2000 {
		t.Fatalf("c left after 2 answers: %+v", r)
	}
	if rm.st.Race.run(a).Previous != nil {
		t.Fatal("a first race has no previous one")
	}
	// never twice: the ticks, and a retry after a commit that looked failed
	f.tick(persistEvery)
	_, err = f.hub.races().SaveRace(ctx, rm.raceRecord())
	must(t, err)
	if n := count(`SELECT count(*) FROM race_players`); n != 3 || count(`SELECT count(*) FROM races`) != 1 {
		t.Fatalf("saved twice: %d racers", n)
	}

	// the next race at the same quiz and size: each racer's previous
	must(t, rm.Start(ctx, a))
	f.tick(raceCountdown + time.Second)
	for _, id := range []uuid.UUID{a, b} {
		for n := 1; n <= 5; n++ {
			must(t, rm.Answer(ctx, id, rm.st.Race.ID, n, "nowhere"))
		}
	}
	for _, id := range []uuid.UUID{a, b} {
		if p := rm.st.Race.run(id).Previous; p == nil || *p != (Previous{Rights: 5, Ms: 2000}) {
			t.Fatalf("%v's previous race: %+v", id, p)
		}
	}
	if count(`SELECT count(*) FROM races`) != 2 {
		t.Fatal("the second race is saved too")
	}

	// a snapshot from before saved races: no id, picks nor times
	must(t, rm.Start(ctx, a))
	f.tick(raceCountdown)
	must(t, rm.Answer(ctx, a, rm.st.Race.ID, 1, "nowhere"))
	data, err := f.store.Load(ctx, rm.st.Code)
	must(t, err)
	var snap map[string]any
	must(t, json.Unmarshal(data, &snap))
	race := snap["race"].(map[string]any)
	delete(race, "id")
	for _, run := range race["runs"].([]any) {
		delete(run.(map[string]any), "picks")
		delete(run.(map[string]any), "times")
	}
	data, err = json.Marshal(snap)
	must(t, err)
	must(t, f.store.Save(ctx, rm.st.Code, data, false))
	f.hub = f.newHub()
	f.hub.Quizzes = testQuizzes
	loaded, err := f.hub.Get(ctx, rm.st.Code)
	must(t, err)
	if lr := loaded.st.Race; lr == nil || lr.ID == uuid.Nil || len(lr.run(a).Picks) != 1 {
		t.Fatalf("the old race loads, with an id and a pick for the answer it had: %+v", lr)
	}
	must(t, loaded.Answer(ctx, a, loaded.st.Race.ID, 2, "nowhere"))
}

func TestAnswerNamesTheCurrentRace(t *testing.T) {
	f := newRace(t, 1)
	id := f.ids[0]
	f.race(Quiz{ID: "uz-regions", Size: 5, Kind: QuizName})
	old := f.rm.st.Race.ID
	f.tick(time.Hour)
	must(t, f.rm.Start(t.Context(), id))
	f.tick(raceCountdown)
	must(t, f.answer(id, 1, true))
	ver := f.rm.st.Ver
	for _, n := range []int{1, 2, 3} {
		if err := f.rm.Answer(t.Context(), id, old, n, ""); !errors.Is(err, game.ErrWrongPhase) {
			t.Fatalf("old race question %d: %v", n, err)
		}
	}
	if f.rm.st.Ver != ver || f.rm.st.Race.run(id).Answered != 1 {
		t.Fatal("stale answer changed rematch")
	}
}

func TestRacePickValidation(t *testing.T) {
	f := newRace(t, 1)
	id := f.ids[0]
	f.race(Quiz{ID: "uz-regions", Size: 5, Kind: QuizName})
	answer := func(n int, pick string) error { return f.rm.Answer(t.Context(), id, f.rm.st.Race.ID, n, pick) }
	must(t, answer(1, strings.Repeat("界", 1024)))
	ver := f.rm.st.Ver
	for _, pick := range []string{strings.Repeat("界", 1025), "\xff", "x\x00", "x\n", "\u0085", "\u007f"} {
		for _, n := range []int{1, 2} {
			if err := answer(n, pick); !errors.Is(err, game.ErrBadInput) {
				t.Fatalf("question %d, pick %q: %v", n, pick, err)
			}
		}
	}
	if f.rm.st.Ver != ver || f.rm.st.Race.run(id).Answered != 1 {
		t.Fatal("bad pick changed the race")
	}
	must(t, answer(2, ""))
}

func TestLastRacerLeavesOrIsKicked(t *testing.T) {
	for _, kick := range []bool{false, true} {
		f := newRace(t, 2)
		a, b := f.ids[0], f.ids[1]
		f.race(Quiz{ID: "uz-regions", Size: 5, Kind: QuizName})
		late := f.join()
		must(t, f.rm.MakeHost(t.Context(), a, late))
		must(t, f.rm.Quit(t.Context(), a))
		f.rm.Drop(t.Context(), f.pages[1])
		f.tick(awayGrace)
		if f.rm.st.Phase != Playing {
			t.Fatal("a disconnected racer can still return")
		}
		if kick {
			must(t, f.rm.Kick(t.Context(), late, b))
		} else {
			must(t, f.rm.Quit(t.Context(), b))
		}
		if f.rm.st.Phase != Final || len(f.races.saved) != 1 {
			t.Fatalf("kick=%v: last racer gone, phase %s", kick, f.rm.st.Phase)
		}
		must(t, f.rm.Start(t.Context(), late))
	}
}

func TestNonpositiveQuizSize(t *testing.T) {
	f := newRace(t, 1)
	f.hub.Quizzes = fakeQuizzes{"empty": {Levels: []int{-1, 0}}}
	for _, size := range []int{-1, 0} {
		q := Quiz{ID: "empty", Size: size, Kind: QuizFind}
		if err := f.rm.SetQuiz(t.Context(), f.ids[0], &q); !errors.Is(err, game.ErrBadInput) {
			t.Fatalf("set size %d: %v", size, err)
		}
		if _, err := f.hub.Create(t.Context(), Who{ID: f.ids[0]}, "city", nil, &q); !errors.Is(err, game.ErrBadInput) {
			t.Fatalf("create size %d: %v", size, err)
		}
	}
}

func TestPendingRacesSurviveRematchLobbyAndClose(t *testing.T) {
	f := newRace(t, 1)
	ctx, id := t.Context(), f.ids[0]
	f.races.away = true
	f.race(Quiz{ID: "uz-regions", Size: 5, Kind: QuizName})
	first := f.rm.st.Race.ID
	must(t, f.answer(id, 1, true))
	f.tick(time.Hour)
	must(t, f.rm.Start(ctx, id))
	second := f.rm.st.Race.ID
	f.tick(time.Hour)
	must(t, f.rm.SetQuiz(ctx, id, nil))
	f.rm.close(ctx)
	if _, err := f.hub.Get(ctx, f.rm.st.Code); !errors.Is(err, ErrNotFound) {
		t.Fatalf("closed room: %v", err)
	}
	if p := f.rm.st.PendingRaces; len(p) != 2 || p[0].Tries != 3 || p[1].Tries != 2 {
		t.Fatalf("close must retry both races: %+v", p)
	}

	// A fresh hub sees the closed snapshot and resumes its queue.
	f.hub.rooms = nil
	f.hub.Resume(ctx)
	if len(f.hub.all()) != 1 {
		t.Fatal("closed room was not recovered at startup")
	}
	if _, err := f.hub.Get(ctx, f.rm.st.Code); !errors.Is(err, ErrNotFound) {
		t.Fatalf("closed snapshot reopened: %v", err)
	}
	f.races.away = false
	f.tick(persistEvery)
	f.tick(persistEvery)
	if got := f.races.saved; len(got) != 2 || got[0].ID != first || got[1].ID != second || got[0].Racers[0].Rights != 1 {
		t.Fatalf("saved records after close: %+v", got)
	}
	data, err := f.hub.Store.Load(ctx, f.rm.st.Code)
	must(t, err)
	if data != nil || len(f.hub.all()) != 0 {
		t.Fatal("closed snapshot remained after saving")
	}
}

// Integration: creating the quiz uses the same map and validated rules even at the daily cap.
func TestQuizRoomAtDailyCap(t *testing.T) {
	f := setup(t, 1)
	f.hub.Quizzes = testQuizzes
	ctx, who := t.Context(), f.users[0]
	f.svc.Usage.Caps = map[string]int{"yandex": 1}
	_, err := store.New(f.pool).CountProviderView(ctx, store.CountProviderViewParams{Day: provider.Today(time.Now()), Provider: "yandex"})
	must(t, err)
	rs := roomRules(3, 90)
	rs.Providers = []string{"yandex"}
	if _, err := f.hub.Create(ctx, who, "city", rs, nil); !errors.Is(err, game.ErrDailyCap) {
		t.Fatalf("street room at cap: %v", err)
	}
	rm, err := f.hub.Create(ctx, who, "city", rs, &Quiz{ID: "uz-regions", Size: 5, Kind: QuizFind})
	must(t, err)
	if v := rm.View(who.ID); v.Map.Slug != "city" || v.Rules.Rounds != 3 || v.Rules.TimeSec != 90 {
		t.Fatalf("quiz room map and rules: %+v", v)
	}
	must(t, rm.Start(ctx, who.ID))
	f.tick(time.Minute * 3)
	must(t, rm.SetQuiz(ctx, who.ID, nil))
	if err := rm.Start(ctx, who.ID); !errors.Is(err, game.ErrDailyCap) {
		t.Fatalf("starting streets at cap: %v", err)
	}
}

// Integration: changing street rules clears the podium while a finished race still needs saving.
func TestSetRulesKeepsPendingRace(t *testing.T) {
	f := setup(t, 1)
	f.hub.Quizzes = testQuizzes
	saves := &fakeRaces{away: true}
	f.hub.Races = saves
	ctx, who := t.Context(), f.users[0]
	rm, err := f.hub.Create(ctx, who, "city", roomRules(1, 0), &Quiz{ID: "uz-regions", Size: 5, Kind: QuizFind})
	must(t, err)
	must(t, rm.Start(ctx, who.ID))
	id := rm.st.Race.ID
	f.tick(time.Minute * 3)
	must(t, rm.SetRules(ctx, who.ID, "city", roomRules(1, 0), nil))
	saves.away = false
	f.tick(persistEvery)
	if rm.st.Race != nil || len(saves.saved) != 1 || saves.saved[0].ID != id {
		t.Fatalf("after SetRules: %+v", saves.saved)
	}
}

func TestRematchRetriesOlderPodiumSnapshot(t *testing.T) {
	ctx := t.Context()
	f := newRace(t, 1)
	id := f.ids[0]
	f.races.away = true
	f.race(Quiz{ID: "uz-regions", Size: 5, Kind: QuizName})
	old := f.rm.st.Race.ID
	f.tick(time.Hour)
	// Before the queue existed, a failed save lived on the final race itself.
	f.rm.st.PendingRaces = nil
	f.rm.save(ctx)
	data, err := f.hub.Store.Load(ctx, f.rm.st.Code)
	must(t, err)
	loaded := &Room{hub: f.hub, conns: map[Conn]uuid.UUID{}}
	must(t, json.Unmarshal(data, &loaded.st))
	loaded.raceLoaded()
	f.hub.rooms[loaded.st.Code] = loaded
	must(t, loaded.Start(ctx, id))
	f.races.away = false
	f.tick(persistEvery)
	if loaded.st.Phase != Playing || loaded.st.Race.Saved || len(f.races.saved) != 1 || f.races.saved[0].ID != old {
		t.Fatalf("rematch should save only the old podium: %+v", f.races.saved)
	}
}
