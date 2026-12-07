package room

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hakim-134/api-geo-shafaq/internal/game"
	"github.com/hakim-134/api-geo-shafaq/internal/geo"
	"github.com/hakim-134/api-geo-shafaq/internal/rules"
)

// ---------- the maths ----------

func sides(a, b Side) []Side { return []Side{a, b} }

func TestAStrikeHitsTheLowerScore(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	cases := []struct {
		name         string
		before       []Side
		sa, sb       int
		loser        *uuid.UUID
		hit          int
		multiplier   float64
		healthA, hB  int
		multA, multB float64
	}{
		{"the difference at ×1", sides(Side{a, 6000, 1}, Side{b, 6000, 1}), 4000, 1000, &b, 3000, 1, 6000, 3000, 1.5, 1},
		{"the second side wins", sides(Side{a, 6000, 1}, Side{b, 6000, 1}), 2000, 2500, &a, 500, 1, 5500, 6000, 1, 1.5},
		{"the winner's own multiplier", sides(Side{a, 6000, 1}, Side{b, 6000, 2.5}), 1000, 3000, &a, 5000, 2.5, 1000, 6000, 1, 3},
		{"not the loser's multiplier", sides(Side{a, 6000, 3}, Side{b, 6000, 1}), 1000, 3000, &a, 2000, 1, 4000, 6000, 3, 1.5},
		{"rounded", sides(Side{a, 6000, 1.5}, Side{b, 6000, 1}), 1333, 1000, &b, 500, 1.5, 6000, 5500, 2, 1},
		{"no more than the health left", sides(Side{a, 6000, 2}, Side{b, 700, 1}), 5000, 0, &b, 700, 2, 6000, 0, 2.5, 1},
		{"a tie hurts nobody, both grow", sides(Side{a, 4000, 2}, Side{b, 5000, 1}), 3210, 3210, nil, 0, 2, 4000, 5000, 2.5, 1.5},
		{"nobody guessed: a tie", sides(Side{a, 6000, 1}, Side{b, 6000, 1}), 0, 0, nil, 0, 1, 6000, 6000, 1.5, 1.5},
	}
	for _, c := range cases {
		before := append([]Side(nil), c.before...)
		h := strike(c.before, c.sa, c.sb)
		if (h.Loser == nil) != (c.loser == nil) || (h.Loser != nil && *h.Loser != *c.loser) {
			t.Fatalf("%s: loser %v, want %v", c.name, h.Loser, c.loser)
		}
		if h.Hit != c.hit || h.Multiplier != c.multiplier {
			t.Fatalf("%s: hit %d ×%v, want %d ×%v", c.name, h.Hit, h.Multiplier, c.hit, c.multiplier)
		}
		want := sides(Side{a, c.healthA, c.multA}, Side{b, c.hB, c.multB})
		if h.Sides[0] != want[0] || h.Sides[1] != want[1] {
			t.Fatalf("%s: after %+v, want %+v", c.name, h.Sides, want)
		}
		if c.before[0] != before[0] || c.before[1] != before[1] {
			t.Fatalf("%s: the sides before were changed: %+v", c.name, c.before)
		}
	}
}

// Multipliers only grow: the winner's by a step a round, both on a tie.
func TestMultipliersNeverGoDown(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	s := sides(Side{a, 1 << 30, 1}, Side{b, 1 << 30, 1})
	for i, sc := range [][2]int{{5000, 0}, {0, 5000}, {100, 100}, {4999, 5000}, {3000, 2000}, {0, 0}} {
		h := strike(s, sc[0], sc[1])
		for j := range s {
			if d := h.Sides[j].Multiplier - s[j].Multiplier; d != 0 && d != duelStep {
				t.Fatalf("round %d: side %d went from ×%v to ×%v", i+1, j, s[j].Multiplier, h.Sides[j].Multiplier)
			}
		}
		s = h.Sides
	}
	if s[0].Multiplier != 3 || s[1].Multiplier != 3 {
		t.Fatalf("a won 2, b 2, 2 ties: ×3 each, got %+v", s)
	}
}

func TestADuelIsDecided(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	cases := []struct {
		name   string
		s      []Side
		n      int
		over   bool
		winner *uuid.UUID
	}{
		{"both standing", sides(Side{a, 10, 1}, Side{b, 6000, 1}), 5, false, nil},
		{"a health gone", sides(Side{a, 0, 1}, Side{b, 6000, 1}), 2, true, &b},
		{"the other health gone", sides(Side{a, 300, 1}, Side{b, 0, 1}), 7, true, &a},
		{"round 29 goes on", sides(Side{a, 300, 1}, Side{b, 200, 1}), duelRounds - 1, false, nil},
		{"after round 30 the higher health", sides(Side{a, 300, 1}, Side{b, 200, 1}), duelRounds, true, &a},
		{"after round 30 equal: a draw", sides(Side{a, 300, 1}, Side{b, 300, 1}), duelRounds, true, nil},
	}
	for _, c := range cases {
		over, w := decided(c.s, c.n)
		if over != c.over || (w == nil) != (c.winner == nil) || (w != nil && *w != *c.winner) {
			t.Fatalf("%s: over %v winner %v, want %v %v", c.name, over, w, c.over, c.winner)
		}
	}
}

// ---------- the room ----------

func duelOn() *bool  { on := true; return &on }
func duelOff() *bool { off := false; return &off }

// duel is a room of the fixture's players turned into a duel by its host, the first.
func (f *fixture) duel(rs *rules.Rules) (*Room, []*page) {
	f.t.Helper()
	rm, pages := f.open(rs)
	must(f.t, rm.SetRules(context.Background(), f.users[0].ID, "city", rs, duelOn()))
	return rm, pages
}

func sideOf(d *Duel, id uuid.UUID) Side {
	for _, s := range d.Sides {
		if s.Player == id {
			return s
		}
	}
	return Side{}
}

func scoreIn(res ResultView, id uuid.UUID) int {
	for _, sc := range res.Scores {
		if sc.Player == id {
			return sc.Score
		}
	}
	return -1
}

var far = geo.Point{Lat: 40, Lon: 60} // scores 0 on the city map

// both answer round n: a at pa, b at pb (nil: no answer); the round ends.
func duelRound(t *testing.T, rm *Room, a, b uuid.UUID, n int, pa, pb func(actual geo.Point) *geo.Point) ResultView {
	t.Helper()
	ctx := context.Background()
	must(t, rm.Shown(ctx, a, n, nil))
	must(t, rm.Shown(ctx, b, n, nil))
	actual := rm.st.Round.Actual
	must(t, rm.Guess(ctx, a, n, pa(actual)))
	must(t, rm.Guess(ctx, b, n, pb(actual)))
	v := rm.View(a)
	if v.Phase != Result || len(v.Results) != n {
		t.Fatalf("round %d should have ended: %s, %d results", n, v.Phase, len(v.Results))
	}
	return v.Results[n-1]
}

func at(p geo.Point) *geo.Point         { return &p }
func there(actual geo.Point) *geo.Point { return at(actual) }
func farOff(geo.Point) *geo.Point       { return at(far) }
func none(geo.Point) *geo.Point         { return nil }

func TestADuelNeedsTwo(t *testing.T) {
	f := setup(t, 3)
	ctx := context.Background()
	rm, _ := f.open(roomRules(5, 0))
	a, b, c := f.users[0].ID, f.users[1].ID, f.users[2].ID

	if err := rm.SetRules(ctx, a, "city", roomRules(5, 0), duelOn()); !errors.Is(err, ErrDuelTwo) {
		t.Fatalf("a duel with three in the room: %v", err)
	}
	if v := rm.View(a); v.Duel != nil || v.Seats != MaxPlayers {
		t.Fatalf("a refused duel changes nothing: %+v %d", v.Duel, v.Seats)
	}
	if err := rm.SetRules(ctx, b, "city", roomRules(5, 0), duelOn()); !errors.Is(err, ErrNotHost) {
		t.Fatalf("only the host turns a duel on: %v", err)
	}
	must(t, rm.Quit(ctx, c))
	must(t, rm.SetRules(ctx, a, "city", roomRules(5, 0), duelOn()))

	// in the lobby: both at full health, ×1, the host first; two seats
	v := rm.View(b)
	if v.Duel == nil || v.Duel.Start != duelHealth || len(v.Duel.Sides) != 2 || v.Seats != 2 {
		t.Fatalf("the lobby shows the duel: %+v, %d seats", v.Duel, v.Seats)
	}
	if s := v.Duel.Sides; s[0] != (Side{a, duelHealth, 1}) || s[1] != (Side{b, duelHealth, 1}) || v.Duel.Over || v.Duel.Winner != nil {
		t.Fatalf("the sides: %+v", v.Duel)
	}
	// a third is refused, and sees why
	if err := rm.Check(c); !errors.Is(err, ErrFull) {
		t.Fatalf("a third player may open a duel: %v", err)
	}
	if err := rm.Join(ctx, &page{}, f.users[2]); !errors.Is(err, ErrFull) {
		t.Fatalf("a third player joined a duel: %v", err)
	}
	if v := rm.View(c); !errors.Is(v.Blocked, ErrFull) {
		t.Fatalf("the third player's page should say room_full: %v", v.Blocked)
	}
	// rules changed without a word on the duel keep it
	must(t, rm.SetRules(ctx, a, "city", roomRules(3, 0), nil))
	if rm.View(a).Duel == nil {
		t.Fatal("rules without duel turned it off")
	}
	// fewer than two cannot start
	must(t, rm.Quit(ctx, b))
	if err := rm.Start(ctx, a); !errors.Is(err, ErrDuelTwo) {
		t.Fatalf("a duel alone: %v", err)
	}
	if v := rm.View(a); v.Phase != Lobby || len(v.Duel.Sides) != 1 {
		t.Fatalf("still the lobby, one side: %s %+v", v.Phase, v.Duel)
	}
	// off: a room for twelve again
	must(t, rm.SetRules(ctx, a, "city", roomRules(3, 0), duelOff()))
	if v := rm.View(a); v.Duel != nil || v.Seats != MaxPlayers {
		t.Fatalf("the duel should be off: %+v", v.Duel)
	}
	must(t, rm.Join(ctx, &page{}, f.users[1]))
	must(t, rm.Join(ctx, &page{}, f.users[2]))

	// a race is not a duel, and a duel is not a race
	must(t, rm.Quit(ctx, c))
	rm.hub.Quizzes = testQuizzes
	must(t, rm.SetRules(ctx, a, "city", roomRules(3, 0), duelOn()))
	must(t, rm.SetQuiz(ctx, a, &Quiz{ID: "uz-regions", Size: 5, Kind: QuizFind}))
	if v := rm.View(a); v.Duel != nil || v.Quiz == nil {
		t.Fatalf("a quiz turns the duel off: %+v", v.Duel)
	}
	must(t, rm.SetRules(ctx, a, "city", roomRules(3, 0), duelOn()))
	if v := rm.View(a); v.Duel == nil || v.Quiz != nil {
		t.Fatalf("a duel plays streets: %+v", v.Quiz)
	}
}

// A whole duel: no clock until the first guess, then 15 s, a pin counted at the deadline,
// the rules' one round not applying, the health gone, the winner, the rematch.
func TestADuelToTheEnd(t *testing.T) {
	f := setup(t, 2)
	ctx := context.Background()
	rm, _ := f.duel(roomRules(1, 0))
	a, b := f.users[0].ID, f.users[1].ID
	must(t, rm.Start(ctx, a))

	// round 1: no clock until a guesses, then b has 15 s; b only places a pin
	must(t, rm.Shown(ctx, a, 1, nil))
	must(t, rm.Shown(ctx, b, 1, nil))
	if r := rm.View(b).Round.Remaining; r != nil {
		t.Fatalf("no clock before the first guess: %v", r)
	}
	f.tick(40 * time.Second)
	actual := rm.st.Round.Actual
	must(t, rm.Guess(ctx, a, 1, &actual))
	if r := rm.View(b).Round.Remaining; r == nil || *r != duelAfterGuess {
		t.Fatalf("after the first guess the other has 15 s: %v", r)
	}
	pin := geo.Offset(actual, 0.4, 2)
	must(t, rm.Pin(ctx, b, 1, &pin))
	f.tick(15 * time.Second)
	if rm.View(a).Phase != Playing {
		t.Fatal("the round ended before its grace")
	}
	f.tick(3 * time.Second)
	v := rm.View(a)
	if v.Phase != Result || len(v.Results) != 1 {
		t.Fatalf("the round should end at the deadline: %s", v.Phase)
	}
	res := v.Results[0]
	sa, sb := scoreIn(res, a), scoreIn(res, b)
	if sa != 5000 || sb <= 0 || sb >= 5000 {
		t.Fatalf("a perfect, b by the pin: %d %d", sa, sb)
	}
	h := res.Duel
	if h == nil || h.Loser == nil || *h.Loser != b || h.Hit != sa-sb || h.Multiplier != 1 {
		t.Fatalf("round 1's hit: %+v", h)
	}
	if s := sideOf(v.Duel, b); s.Health != duelHealth-(sa-sb) || s.Multiplier != 1 || sideOf(v.Duel, a).Multiplier != 1.5 {
		t.Fatalf("after round 1: %+v", v.Duel.Sides)
	}
	if v.Duel.Over || v.Max != 5000 {
		t.Fatalf("one round of one is not the end of a duel: %+v, max %d", v.Duel, v.Max)
	}

	// round 2: the rules' one round does not apply; a ×1.5 takes the rest of b's health
	must(t, rm.Next(ctx, a, true)) // the host cannot finish a duel early
	if v := rm.View(a); v.Phase != Playing || v.Round.N != 2 {
		t.Fatalf("round 2 should be on: %s", v.Phase)
	}
	res = duelRound(t, rm, a, b, 2, there, farOff)
	left := duelHealth - (sa - sb)
	if h := res.Duel; h == nil || *h.Loser != b || h.Hit != left || h.Multiplier != 1.5 {
		t.Fatalf("round 2's hit: no more than b's %d: %+v", left, h)
	}
	v = rm.View(b)
	if v.Phase != Result || !v.Duel.Over || v.Duel.Winner == nil || *v.Duel.Winner != a || sideOf(v.Duel, b).Health != 0 {
		t.Fatalf("b's health is gone: the result shows it, a wins: %s %+v", v.Phase, v.Duel)
	}
	f.tick(revealFor + autoNext)
	v = rm.View(b)
	if v.Phase != Final || !v.Duel.Over || *v.Duel.Winner != a || len(v.Results) != 2 || v.Results[1].Duel == nil {
		t.Fatalf("then the table: %s %+v", v.Phase, v.Duel)
	}

	// each player's game is saved like any room game's, endless: its rounds were not fixed
	for _, id := range []uuid.UUID{a, b} {
		g, err := f.svc.Get(ctx, id, rm.st.GameRows[id])
		must(t, err)
		if g.Status != "finished" || len(g.Rounds) != 2 || g.Rules.Rounds != 0 {
			t.Fatalf("the saved duel: %s, %d rounds, rules %d", g.Status, len(g.Rounds), g.Rules.Rounds)
		}
	}

	// the rematch: full health, ×1, no winner
	must(t, rm.Start(ctx, a))
	v = rm.View(a)
	if v.Phase != Playing || v.Duel.Over || v.Duel.Winner != nil || len(v.Results) != 0 {
		t.Fatalf("a rematch starts afresh: %s %+v", v.Phase, v.Duel)
	}
	if s := v.Duel.Sides; s[0] != (Side{a, duelHealth, 1}) || s[1] != (Side{b, duelHealth, 1}) {
		t.Fatalf("a rematch's sides: %+v", s)
	}
}

// The rules' time limit still caps a round; a guess before anyone's viewer opened the
// panorama starts the 15 s too.
func TestADuelsClock(t *testing.T) {
	f := setup(t, 2)
	ctx := context.Background()
	rm, _ := f.duel(roomRules(5, 60))
	a, b := f.users[0].ID, f.users[1].ID
	must(t, rm.Start(ctx, a))
	must(t, rm.Shown(ctx, a, 1, nil))
	if r := rm.View(b).Round.Remaining; r == nil || *r != 60*time.Second {
		t.Fatalf("the rules' 60 s: %v", r)
	}
	f.tick(50 * time.Second)
	must(t, rm.Guess(ctx, a, 1, nil))
	if r := rm.View(b).Round.Remaining; r == nil || *r != 10*time.Second {
		t.Fatalf("15 s after the guess, but no later than the rules' 60: %v", r)
	}
	f.tick(13 * time.Second)
	res := rm.View(a).Results[0]
	if res.Duel == nil || res.Duel.Loser != nil || res.Duel.Hit != 0 {
		t.Fatalf("no answers: a tie that hurts nobody: %+v", res.Duel)
	}
	must(t, rm.Next(ctx, a, false))

	// round 2: b answers before any viewer opened it
	must(t, rm.Guess(ctx, b, 2, nil))
	if r := rm.View(a).Round.Remaining; r == nil || *r != duelAfterGuess {
		t.Fatalf("15 s from the first guess: %v", r)
	}
	f.tick(5 * time.Second)
	must(t, rm.Shown(ctx, a, 2, nil))
	if r := rm.View(a).Round.Remaining; r == nil || *r != 10*time.Second {
		t.Fatalf("opening the panorama does not give more time: %v", r)
	}
}

// After round 30 the higher health wins.
func TestADuelEndsAfterRound30(t *testing.T) {
	f := setup(t, 2)
	ctx := context.Background()
	rm, _ := f.duel(roomRules(5, 0))
	a, b := f.users[0].ID, f.users[1].ID
	must(t, rm.Start(ctx, a))
	near := func(actual geo.Point) *geo.Point { return at(geo.Offset(actual, 2, 0)) }
	res := duelRound(t, rm, a, b, 1, near, there)
	hit := res.Duel.Hit
	if hit <= 0 || *res.Duel.Loser != a {
		t.Fatalf("b won round 1: %+v", res.Duel)
	}
	for n := 2; n <= duelRounds; n++ {
		must(t, rm.Next(ctx, a, false))
		res = duelRound(t, rm, a, b, n, none, none)
		if res.Duel.Hit != 0 {
			t.Fatalf("round %d was a tie: %+v", n, res.Duel)
		}
		if over := rm.View(a).Duel.Over; over != (n == duelRounds) {
			t.Fatalf("round %d: over %v", n, over)
		}
	}
	must(t, rm.Next(ctx, a, false))
	v := rm.View(a)
	if v.Phase != Final || len(v.Results) != duelRounds || v.Duel.Winner == nil || *v.Duel.Winner != b {
		t.Fatalf("after round 30 b wins by health: %s, %d rounds, %+v", v.Phase, len(v.Results), v.Duel)
	}
	if s := sideOf(v.Duel, a); s.Health != duelHealth-hit || s.Multiplier != 1+duelStep*float64(duelRounds-1) {
		t.Fatalf("a after 29 ties: %+v", s)
	}
}

// A player who leaves mid-duel loses at once; a kick ends it by health, so it never wins it.
func TestADuelWhenAPlayerGoes(t *testing.T) {
	t.Run("the host leaves", func(t *testing.T) {
		f := setup(t, 2)
		ctx := context.Background()
		rm, pages := f.duel(roomRules(5, 0))
		a, b := f.users[0].ID, f.users[1].ID
		must(t, rm.Start(ctx, a))
		duelRound(t, rm, a, b, 1, there, farOff) // a well ahead
		must(t, rm.Next(ctx, a, false))
		must(t, rm.Shown(ctx, a, 2, nil))
		must(t, rm.Quit(ctx, a))
		v := rm.View(b)
		if v.Phase != Final || !v.Duel.Over || v.Duel.Winner == nil || *v.Duel.Winner != b || v.Host != b {
			t.Fatalf("the one who stays wins at once: %s %+v", v.Phase, v.Duel)
		}
		if len(v.Results) != 1 || pages[0].closed != "left" {
			t.Fatalf("the round on is dropped: %d results", len(v.Results))
		}
		// the seat is free again: a comes back, and the duel goes again, b hosting
		must(t, rm.Join(ctx, &page{}, f.users[0]))
		must(t, rm.Start(ctx, b))
		if v := rm.View(b); v.Duel.Sides[0].Player != b || v.Duel.Sides[1].Player != a || v.Duel.Over {
			t.Fatalf("a rematch, b hosting: %+v", v.Duel)
		}
	})
	t.Run("the host kicks the one ahead", func(t *testing.T) {
		f := setup(t, 2)
		ctx := context.Background()
		rm, _ := f.duel(roomRules(5, 0))
		a, b := f.users[0].ID, f.users[1].ID
		must(t, rm.Start(ctx, a))
		duelRound(t, rm, a, b, 1, farOff, there) // b well ahead
		must(t, rm.Kick(ctx, a, b))
		v := rm.View(a)
		if v.Phase != Final || !v.Duel.Over || v.Duel.Winner == nil || *v.Duel.Winner != b {
			t.Fatalf("a kick does not win a duel: %s %+v", v.Phase, v.Duel)
		}
	})
}

// A duel survives a restart in the middle of a round: health, multipliers, hits, the 15 s and
// the pin.
func TestADuelSurvivesARestart(t *testing.T) {
	f := setup(t, 2)
	ctx := context.Background()
	rm, _ := f.duel(roomRules(5, 0))
	a, b := f.users[0].ID, f.users[1].ID
	must(t, rm.Start(ctx, a))
	first := duelRound(t, rm, a, b, 1, there, farOff)
	must(t, rm.Next(ctx, a, false))
	must(t, rm.Shown(ctx, a, 2, nil))
	actual := rm.st.Round.Actual
	must(t, rm.Guess(ctx, a, 2, &actual))
	pin := geo.Offset(actual, 0.3, 1)
	must(t, rm.Pin(ctx, b, 2, &pin))
	f.tick(5 * time.Second)

	f.hub.Shutdown(ctx)
	code := rm.st.Code
	f.hub = f.newHub()
	f.clock = f.clock.Add(3 * time.Second)
	rm2, err := f.hub.Get(ctx, code)
	must(t, err)
	v := rm2.View(b)
	if v.Duel == nil || v.Seats != 2 || sideOf(v.Duel, b).Health != duelHealth-first.Duel.Hit || sideOf(v.Duel, a).Multiplier != 1.5 {
		t.Fatalf("the duel comes back: %+v", v.Duel)
	}
	if len(v.Results) != 1 || v.Results[0].Duel == nil || v.Results[0].Duel.Hit != first.Duel.Hit {
		t.Fatalf("round 1's hit comes back: %+v", v.Results)
	}
	if r := v.Round.Remaining; r == nil || *r != 7*time.Second {
		t.Fatalf("b's 15 s go on from the deadline (15 − 8 s): %v", r)
	}
	must(t, rm2.Join(ctx, &page{}, f.users[0]))
	must(t, rm2.Join(ctx, &page{}, f.users[1]))
	f.tick(7*time.Second + guessGrace + time.Millisecond)
	v = rm2.View(a)
	if v.Phase != Result || len(v.Results) != 2 {
		t.Fatalf("round 2 ends at the deadline after the restart: %s", v.Phase)
	}
	res := v.Results[1]
	sb := scoreIn(res, b)
	want := min(int(math.Round(float64(5000-sb)*1.5)), duelHealth-first.Duel.Hit)
	if sb <= 0 || res.Duel == nil || *res.Duel.Loser != b || res.Duel.Hit != want {
		t.Fatalf("b's pin counted, hit at ×1.5: score %d, %+v, want %d", sb, res.Duel, want)
	}
}

// Start with the in-memory lobby and a closed pool: scores and snapshots work, and
// finished rounds stay pending without opening a database connection.
func offlineDuel(t *testing.T) *raceFixture {
	t.Helper()
	f := newRace(t, duelSeats)
	pool, err := pgxpool.New(t.Context(), "pool_min_conns=0 pool_min_idle_conns=0")
	must(t, err)
	pool.Close()
	f.hub.Pool = pool
	rm := f.rm
	rm.st.Rules = *roomRules(5, 0)
	rm.st.Duel = &Duel{}
	rm.startDuel()
	rm.st.Games, rm.st.Phase = 1, Playing
	a, b := f.ids[0], f.ids[1]
	rm.st.Round = &Round{
		N: 1, CreatedAt: f.clock, SizeKm: 40, In: map[uuid.UUID]bool{a: true, b: true},
		Seen: map[uuid.UUID]bool{a: true, b: true}, Guesses: map[uuid.UUID]*Guess{},
	}
	return f
}

func TestDuelWaitsForAwayPlayer(t *testing.T) {
	f := offlineDuel(t)
	rm, a, b := f.rm, f.ids[0], f.ids[1]
	ctx := t.Context()
	rm.Drop(ctx, f.pages[1])
	f.tick(awayGrace - time.Second)
	must(t, rm.Guess(ctx, a, 1, nil))
	f.tick(duelAfterGuess - time.Second)
	v := rm.View(b)
	if v.Phase != Playing || v.Round.Remaining == nil || *v.Round.Remaining != time.Second {
		t.Fatalf("away player should have one second left to guess: %+v", v)
	}
	must(t, rm.Join(ctx, &page{}, Who{ID: b}))
	must(t, rm.Guess(ctx, b, 1, &rm.st.Round.Actual))
	v = rm.View(a)
	if v.Phase != Result || scoreIn(v.Results[0], b) != 5000 {
		t.Fatalf("returning player's guess should count: %+v", v)
	}
}

func TestDuelKickKeepsWinnersFace(t *testing.T) {
	f := offlineDuel(t)
	rm, a, b := f.rm, f.ids[0], f.ids[1]
	rm.st.Duel.Sides[0].Health--
	p := rm.player(b)
	photo := "/v1/photos/" + b.String() + ".jpg"
	p.Name, p.Avatar, p.Photo = "Ali", "🐼", &photo
	ctx := t.Context()
	must(t, rm.Kick(ctx, a, b))
	v := rm.View(a)
	if v.Phase != Final || v.Duel.Winner == nil || *v.Duel.Winner != b || len(v.Players) != 2 {
		t.Fatalf("missing kicked winner: %+v", v)
	}
	winner := v.Players[1]
	if winner.ID != b || !winner.Left || winner.Online || winner.Name != "Ali" || winner.Avatar != "🐼" || winner.Photo == nil || *winner.Photo != photo {
		t.Fatalf("winner on the final screen: %+v", winner)
	}
	if err := rm.Join(ctx, &page{}, Who{ID: b}); !errors.Is(err, ErrKicked) {
		t.Fatalf("kicked player rejoining: %v", err)
	}
	f.join() // another player can take the seat
	must(t, rm.SetQuiz(ctx, a, &Quiz{ID: "uz-regions", Size: 5, Kind: QuizFind}))
	must(t, rm.Start(ctx, a))
	if rm.player(b) != nil {
		t.Fatal("kicked duelist stayed in the next game")
	}
}

func TestDuelQuitKeepsWinnersFace(t *testing.T) {
	f := offlineDuel(t)
	rm, a, b := f.rm, f.ids[0], f.ids[1]
	ctx := t.Context()
	photo := "/v1/photos/" + a.String() + ".jpg"
	p := rm.player(a)
	p.Name, p.Avatar, p.Photo = "Ali", "🐼", &photo

	must(t, rm.Quit(ctx, b))
	v := rm.View(a)
	if v.Phase != Final || v.Duel.Winner == nil || *v.Duel.Winner != a || len(v.Players) != 2 || !v.Players[1].Left || v.Players[1].Online {
		t.Fatalf("quitting a running duel: %+v", v)
	}
	must(t, rm.Check(b))
	must(t, rm.Join(ctx, &page{}, Who{ID: b}))
	v = rm.View(a)
	if len(v.Players) != 2 || v.Players[1].ID != b || v.Players[1].Left || !v.Players[1].Online {
		t.Fatalf("rejoined duelist: %+v", v.Players)
	}

	must(t, rm.Quit(ctx, a))
	v = rm.View(b)
	if v.Phase != Final || v.Host != b || v.Duel.Winner == nil || *v.Duel.Winner != a || len(v.Players) != 2 {
		t.Fatalf("final screen after the winner left: %+v", v)
	}
	winner := v.Players[0]
	if winner.ID != a || !winner.Left || winner.Online || winner.Name != "Ali" || winner.Avatar != "🐼" || winner.Photo == nil || *winner.Photo != photo {
		t.Fatalf("departed winner: %+v", winner)
	}
	if err := rm.Start(ctx, b); !errors.Is(err, ErrDuelTwo) {
		t.Fatalf("starting a rematch alone: %v", err)
	}
	f.join()
	must(t, rm.SetQuiz(ctx, b, &Quiz{ID: "uz-regions", Size: 5, Kind: QuizFind}))
	must(t, rm.Start(ctx, b))
	if rm.player(a) != nil {
		t.Fatal("departed winner stayed in the next game")
	}
}

func TestDuelRetryUsesFinishedRound(t *testing.T) {
	for _, duel := range []bool{false, true} {
		f := offlineDuel(t)
		rm := f.rm
		want := rm.st.Rules.Rounds
		if duel {
			want = 0
		} else {
			rm.st.Duel = nil
		}
		must(t, rm.Guess(t.Context(), f.ids[0], 1, nil))
		must(t, rm.Guess(t.Context(), f.ids[1], 1, nil))
		done := rm.st.Done[0]
		if done.Saved || done.Tries != 1 {
			t.Fatal("round should be waiting to retry")
		}
		nextDuel := !duel
		rm.setDuel(&nextDuel)
		rm.st.Rules.Rounds = 3
		if got := done.savedRules(rm.st.Rules).Rounds; got != want {
			t.Fatalf("retry after switching duel to %t: rounds %d, want %d", nextDuel, got, want)
		}
	}
}

func TestDuelGuessBeforeShownBlocksFail(t *testing.T) {
	f := offlineDuel(t)
	rm := f.rm
	ctx := t.Context()
	must(t, rm.Guess(ctx, f.ids[0], 1, nil))
	if err := rm.Fail(ctx, f.ids[1], 1, 0, true); !errors.Is(err, game.ErrWrongPhase) {
		t.Fatalf("fail after the opponent guessed: %v", err)
	}
	if rd := rm.st.Round; rd.ShownAt != nil || rd.Swap != 0 || rd.Deadline == nil || rd.Deadline.Sub(f.clock) != duelAfterGuess {
		t.Fatalf("unexpected round after Fail: %+v", rd)
	}
}

func TestDuelAdmissionUsesEndlessRules(t *testing.T) {
	rs := *roomRules(5, 60)
	check := rulesForGame(rs, true)
	if !check.Endless() || check.TimeSec != rs.TimeSec {
		t.Fatalf("duel availability rules: %+v", check)
	}
	if got := rulesForGame(rs, false).Rounds; got != 5 {
		t.Fatalf("street round setting after checking a duel: %d", got)
	}
}

func TestDuelStartsWithOneUncappedPanorama(t *testing.T) {
	f := setup(t, 2)
	ctx := t.Context()
	// Leave one demo panorama alongside the capped provider's full set.
	_, err := f.pool.Exec(ctx, "DELETE FROM panoramas WHERE provider = 'demo' AND ref <> 'demo-0'")
	must(t, err)
	rs := roomRules(5, 0)
	rs.Providers = []string{"demo", "yandex"}
	rm, _ := f.open(rs)
	f.svc.Usage.Caps = map[string]int{"yandex": 1}
	f.svc.Usage.Count(ctx, "yandex")
	host := f.users[0].ID
	if err := rm.SetRules(ctx, host, "city", rs, duelOff()); !errors.Is(err, game.ErrDailyCap) {
		t.Fatalf("five street rounds with one available: %v", err)
	}
	must(t, rm.SetRules(ctx, host, "city", rs, duelOn()))
	must(t, rm.Start(ctx, host))
	if v := rm.View(host); v.Rules.Rounds != 5 || v.Round.View.Provider != "demo" {
		t.Fatalf("started duel: %+v", v)
	}
}
