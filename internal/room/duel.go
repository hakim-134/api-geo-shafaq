package room

// A duel (P1111 5.1, GeoGuessr's way): a room of exactly two plays streets until one player's
// health is gone. Both start with duelHealth. After each round the lower score loses the
// difference times the higher scorer's own multiplier, which grows by duelStep with every round
// they win (both grow on a tie). No clock until the first guess; then the other has
// duelAfterGuess, and their pin counts at the deadline. It ends when a health is gone, when a
// player leaves (the other wins), or after duelRounds (the higher health wins). The duel lives
// in the room's snapshot; each player's rounds are saved as in any room game.

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/hakim-134/api-geo-shafaq/internal/maps"
	"github.com/hakim-134/api-geo-shafaq/internal/rating"
	"github.com/hakim-134/api-geo-shafaq/internal/rules"
)

const (
	duelHealth     = 6000
	duelRounds     = 30
	duelStep       = 0.5
	duelAfterGuess = 15 * time.Second
	duelSeats      = 2
)

// Duel is the room's duel, set while the room is one. Its sides are set when a duel starts.
type Duel struct {
	Ratings []rating.Change `json:"ratings,omitempty"`
	Start   int             `json:"start"`
	Sides   []Side          `json:"sides,omitempty"` // the two players, the host first
	Winner  *uuid.UUID      `json:"winner,omitempty"`
	Over    bool            `json:"over,omitempty"`
}

// Side is one player of a duel.
type Side struct {
	Player     uuid.UUID `json:"player"`
	Health     int       `json:"health"`
	Multiplier float64   `json:"multiplier"` // what their next won round hits with
}

// Hit is what one round of a duel did; the sides as they are after it.
type Hit struct {
	Loser      *uuid.UUID `json:"loser,omitempty"` // nil on a tie
	Hit        int        `json:"hit"`             // the health the loser lost
	Multiplier float64    `json:"multiplier"`      // the winner's, before the round's step
	Sides      []Side     `json:"sides"`
}

// ---------- the maths ----------

// strike is one round of a duel: the sides before it and their scores (a for sides[0], b for
// sides[1]). The lower score loses (higher − lower) × the winner's multiplier, rounded, at most
// the health it has; the winner's multiplier grows. A tie hurts nobody and both grow; its hit's
// multiplier is the larger of the two.
func strike(before []Side, a, b int) Hit {
	after := slices.Clone(before)
	if a == b {
		for i := range after {
			after[i].Multiplier += duelStep
		}
		return Hit{Multiplier: max(before[0].Multiplier, before[1].Multiplier), Sides: after}
	}
	w, l := 0, 1
	if b > a {
		w, l = 1, 0
	}
	m := before[w].Multiplier
	hit := min(int(math.Round(float64(max(a, b)-min(a, b))*m)), before[l].Health)
	after[l].Health -= hit
	after[w].Multiplier += duelStep
	loser := before[l].Player
	return Hit{Loser: &loser, Hit: hit, Multiplier: m, Sides: after}
}

// decided says whether a duel is over after round n, and who won: the other one when a health
// is gone; after the last round, the higher health (nil on a draw).
func decided(sides []Side, n int) (bool, *uuid.UUID) {
	for i, s := range sides {
		if s.Health <= 0 {
			w := sides[1-i].Player
			return true, &w
		}
	}
	if n >= duelRounds {
		return true, byHealth(sides)
	}
	return false, nil
}

// byHealth is the side with more health left; nil when they are equal.
func byHealth(sides []Side) *uuid.UUID {
	if sides[0].Health == sides[1].Health {
		return nil
	}
	w := sides[0].Player
	if sides[1].Health > sides[0].Health {
		w = sides[1].Player
	}
	return &w
}

// ---------- the room ----------

func (r *Room) isDuelist(id uuid.UUID) bool {
	duel := r.st.Duel
	return duel != nil && slices.ContainsFunc(duel.Sides, func(s Side) bool { return s.Player == id })
}

// seats is how many players the room takes: two in a duel.
func (r *Room) seats() int {
	if r.st.Duel != nil {
		return duelSeats
	}
	return MaxPlayers
}

// guessWindow is how long the others have once someone has guessed.
func (r *Room) guessWindow() time.Duration {
	if r.st.Duel != nil {
		return duelAfterGuess
	}
	return afterFirstGuess
}

// prepare validates the host's settings, using an endless game's availability check for a duel.
func (r *Room) prepare(ctx context.Context, slug string, rs *rules.Rules, duel *bool) (*maps.Map, rules.Rules, error) {
	m, checked, err := r.hub.Games.MapRules(ctx, slug, rs)
	if err != nil {
		return nil, checked, err
	}
	on := r.st.Duel != nil
	if duel != nil {
		on = *duel
	}
	rounds := checked.Rounds
	checked, err = r.hub.Games.PlayableRules(ctx, m, rulesForGame(checked, on))
	if on {
		checked.Rounds = rounds // keep the host's setting for streets
	}
	return m, checked, err
}

func rulesForGame(rs rules.Rules, duel bool) rules.Rules {
	if duel {
		rs.Rounds = 0
	}
	return rs
}

// savedRules classifies a retry from the finished round, even after the lobby changes modes.
func (d *Done) savedRules(rs rules.Rules) rules.Rules {
	if d.Rounds != nil {
		rs.Rounds = *d.Rounds
	}
	return rulesForGame(rs, d.Duel != nil)
}

// checkDuel: a duel cannot be turned on with more than two players in the room.
func (r *Room) checkDuel(on *bool) error {
	if on != nil && *on && len(r.active()) > duelSeats {
		return ErrDuelTwo
	}
	return nil
}

// setDuel turns the duel on (a fresh one; a duel plays streets, so the quiz goes) or off; nil
// keeps it as it is, fresh for the lobby.
func (r *Room) setDuel(on *bool) {
	switch {
	case on != nil && *on:
		r.st.Duel = &Duel{Start: duelHealth}
		r.st.Quiz = nil
	case on != nil:
		r.st.Duel = nil
	case r.st.Duel != nil:
		r.st.Duel = &Duel{Start: duelHealth}
	}
}

// duelSides are the room's players at full health, the host first.
func (r *Room) duelSides() []Side {
	sides := []Side{}
	add := func(p *Player) {
		sides = append(sides, Side{Player: p.ID, Health: duelHealth, Multiplier: 1})
	}
	if h := r.player(r.st.Host); h != nil && !h.Left {
		add(h)
	}
	for _, p := range r.active() {
		if p.ID != r.st.Host && len(sides) < duelSeats {
			add(p)
		}
	}
	return sides
}

// startDuel begins a duel (Start, which has checked there are two): full health, ×1. A rematch
// starts the same way.
func (r *Room) startDuel() {
	if r.st.Duel != nil {
		r.st.Duel = &Duel{Start: duelHealth, Sides: r.duelSides()}
	}
}

// duelRound strikes the round's hit (endRound, after the scores are known) and keeps it on the
// round's result; the duel may be decided by it.
func (r *Room) duelRound(d *Done) {
	duel := r.st.Duel
	if duel == nil || duel.Over || len(duel.Sides) != duelSeats {
		return
	}
	score := func(id uuid.UUID) int {
		for _, sc := range d.Scores {
			if sc.Player == id {
				return sc.Score
			}
		}
		return 0
	}
	hit := strike(duel.Sides, score(duel.Sides[0].Player), score(duel.Sides[1].Player))
	duel.Sides = slices.Clone(hit.Sides)
	d.Duel = &hit
	duel.Over, duel.Winner = decided(duel.Sides, d.Round.N)
}

// duelEnd decides a duel that ends before a health is gone (no panoramas left): by health.
func (r *Room) duelEnd() {
	if duel := r.st.Duel; duel != nil && !duel.Over && len(duel.Sides) == duelSeats {
		duel.Over, duel.Winner = true, byHealth(duel.Sides)
	}
}

// duelGone: a player of a duel on is gone. One who left loses (the one who stays wins); one who
// was kicked ends it by health, so a host cannot kick their way to a win. The round on is
// dropped and the table comes at once.
func (r *Room) duelGone(ctx context.Context, id uuid.UUID, kicked bool) {
	duel := r.st.Duel
	if duel == nil || duel.Over || (r.st.Phase != Playing && r.st.Phase != Result) {
		return
	}
	i := slices.IndexFunc(duel.Sides, func(s Side) bool { return s.Player == id })
	if i < 0 || len(duel.Sides) != duelSeats {
		return
	}
	duel.Over = true
	if kicked {
		duel.Winner = byHealth(duel.Sides)
	} else {
		w := duel.Sides[1-i].Player
		duel.Winner = &w
	}
	r.finish(ctx)
}

// duelView is the duel as the pages see it: in the lobby, the players there at full health.
func (r *Room) duelView() *Duel {
	duel := r.st.Duel
	if duel == nil {
		return nil
	}
	if r.st.Phase == Lobby {
		return &Duel{Start: duel.Start, Sides: r.duelSides()}
	}
	v := *duel
	v.Sides = slices.Clone(duel.Sides)
	return &v
}
