package room

// A race (P1111 3.6, "Do‘stlar bilan"): a room set to one of O‘rganish's quizzes plays it
// instead of streets. Everyone gets the same questions in the same order, at their own pace;
// the server judges every answer and keeps the time. A finished race waits in the snapshot
// for Postgres (races, race_players) until its save succeeds or retries run out.

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hakim-134/api-geo-shafaq/internal/game"
	"github.com/hakim-134/api-geo-shafaq/internal/learn"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

const (
	QuizFind = "find" // tap it on the map
	QuizName = "name" // pick its name from a few

	// The countdown before the first question.
	raceCountdown = 3 * time.Second
	// The game's pause after each answer, on top of the question's clock.
	racePause = 3 * time.Second
	// The race's deadline allows this much more, for the network.
	raceSlack = 5 * time.Second
)

// Quizzes is where races get their quizzes: the learn service.
type Quizzes interface {
	RaceQuiz(ctx context.Context, id string) (learn.RaceQuiz, error)
}

// Quiz is the quiz a room races at.
type Quiz struct {
	ID   string `json:"id"`
	Size int    `json:"size"`
	Kind string `json:"kind"`
}

// Race is a race at the room's quiz: kept through Final for the podium.
type Race struct {
	ID        uuid.UUID `json:"id"`
	Topic     string    `json:"topic"`     // the quiz's, as saved
	Area      string    `json:"area"`      // the place whose map it plays on
	Questions []string  `json:"questions"` // the items' ids, in the asked order
	Targets   []string  `json:"targets"`   // the shape that answers each
	StartAt   time.Time `json:"startAt"`   // after the countdown
	Deadline  time.Time `json:"deadline"`  // it ends by itself then
	EndedAt   time.Time `json:"endedAt"`
	Runs      []*Run    `json:"runs"`            // one per racer, in the players' order
	Saved     bool      `json:"saved,omitempty"` // in Postgres (or given up on)
	Tries     int       `json:"tries,omitempty"`
}

// Run is one racer's race.
type Run struct {
	Player   uuid.UUID `json:"player"`
	Answered int       `json:"answered"`
	Rights   int       `json:"rights"`
	Ms       int       `json:"ms"` // from StartAt to the last answer (the race's length if not done)
	Done     bool      `json:"done"`
	Picks    []string  `json:"picks,omitempty"` // each answer's pick, "" when its clock ran out
	Times    []int     `json:"times,omitempty"` // each answer's ms: from the previous answer, or StartAt
	Previous *Previous `json:"previous,omitempty"`
}

// Previous is a racer's last earlier race at the same quiz and size, read when the race is saved.
type Previous struct {
	Rights int `json:"rights"`
	Ms     int `json:"ms"`
}

// RaceView is the race as the pages see it.
type RaceView struct {
	ID        uuid.UUID
	Questions []string
	StartsIn  *time.Duration // counting down
	Remaining *time.Duration // on: until it ends by itself
	Runs      []Run          // best first
}

// bestFirst: more right answers, then less time (then more answered).
func bestFirst(a, b Run) int {
	return cmp.Or(cmp.Compare(b.Rights, a.Rights), cmp.Compare(a.Ms, b.Ms), cmp.Compare(b.Answered, a.Answered))
}

func (race *Race) run(id uuid.UUID) *Run {
	for _, run := range race.Runs {
		if run.Player == id {
			return run
		}
	}
	return nil
}

// quiz checks a quiz for a room: it exists, its size is one of its levels and its kind is
// find or name (a bus quiz is always name).
func (h *Hub) quiz(ctx context.Context, q Quiz) (Quiz, learn.RaceQuiz, error) {
	if q.Size < 1 || h.Quizzes == nil || (q.Kind != QuizFind && q.Kind != QuizName) {
		return q, learn.RaceQuiz{}, game.ErrBadInput
	}
	rq, err := h.Quizzes.RaceQuiz(ctx, q.ID)
	if errors.Is(err, learn.ErrNotFound) {
		return q, rq, game.ErrBadInput
	}
	if err != nil {
		return q, rq, err
	}
	if !slices.Contains(rq.Levels, q.Size) || q.Size > len(rq.Items) {
		return q, rq, game.ErrBadInput
	}
	switch rq.Topic {
	case learn.TopicBuses, learn.TopicMetroLines, learn.TopicMetroNeighbours, learn.TopicMetroOrder, learn.TopicMetroNames:
		q.Kind = QuizName
	case learn.TopicMetroStations, learn.TopicMetroMeetings:
		q.Kind = QuizFind
	}
	return q, rq, nil
}

// SetQuiz: the host sets the quiz the room races at, or (nil) goes back to streets, between
// games. The room's map and rules stay for when it plays streets again.
func (r *Room) SetQuiz(ctx context.Context, id uuid.UUID, q *Quiz) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, err := r.host(id); err != nil {
		return err
	}
	if r.st.Phase != Lobby && r.st.Phase != Final {
		return game.ErrWrongPhase
	}
	if q != nil {
		checked, _, err := r.hub.quiz(ctx, *q)
		if err != nil {
			return err
		}
		q = &checked
	}
	r.st.Quiz, r.st.Race = q, nil
	if q != nil {
		r.st.Duel = nil // a race is not a duel
	}
	r.st.Phase = Lobby
	r.changed(ctx)
	return nil
}

// startRace is Start with a quiz set (called with the lock held, by the host, between games):
// the quiz's first size items in a fresh order, the same for everyone, after a countdown.
func (r *Room) startRace(ctx context.Context) error {
	if r.st.Games > 0 {
		r.persist(ctx) // the last street game's rows, before they are forgotten
	}
	q, rq, err := r.hub.quiz(ctx, *r.st.Quiz) // the catalogue may have changed since it was set
	if err != nil {
		return err
	}
	now := r.now()
	race := &Race{
		ID: uuid.New(), Topic: rq.Topic, Area: rq.Area, StartAt: now.Add(raceCountdown),
		Questions: make([]string, q.Size), Targets: make([]string, q.Size),
	}
	asked := make([]learn.RaceItem, q.Size)
	for i, j := range rand.Perm(q.Size) {
		asked[i] = rq.Items[j]
	}
	for i, item := range apart(asked) {
		race.Questions[i], race.Targets[i] = item.ID, item.Target
	}
	limit := questionClock(rq.Topic, q.Kind, rq.Steps)
	race.Deadline = race.StartAt.Add(time.Duration(q.Size)*(limit+racePause) + raceSlack)
	r.st.Players = slices.DeleteFunc(r.st.Players, func(p *Player) bool { return p.Left })
	for _, p := range r.st.Players {
		p.Total, p.HintsUsed = 0, 0
		race.Runs = append(race.Runs, &Run{Player: p.ID})
	}
	r.st.Quiz = &q
	r.st.Race = race
	r.st.Games++
	r.st.GameID = uuid.New()
	r.st.StartedAt = now
	// A race is saved on its own when it ends: no games rows, no Barg.
	r.st.GameRows = map[uuid.UUID]uuid.UUID{}
	r.st.Closed = true
	r.st.Done = nil
	r.st.Round = nil
	r.st.NextAt = nil
	r.st.Phase = Playing
	r.changed(ctx)
	return nil
}

// apart moves a question that would come right after another of its group (a meeting asked
// both ways) to the first later place where it touches none of them, else the first earlier one.
func apart(items []learn.RaceItem) []learn.RaceItem {
	out := slices.Clone(items)
	clash := func(a, b learn.RaceItem) bool { return a.Group != "" && a.Group == b.Group }
	fits := func(list []learn.RaceItem, at int, item learn.RaceItem) bool {
		return (at == 0 || !clash(list[at-1], item)) && (at == len(list) || !clash(list[at], item))
	}
	for i, moves := 1, 0; i < len(out) && moves < len(out)*len(out); i++ {
		if !clash(out[i-1], out[i]) {
			continue
		}
		item, rest := out[i], slices.Delete(slices.Clone(out), i, i+1)
		to := -1
		for j := i + 1; j <= len(rest) && to < 0; j++ {
			if fits(rest, j, item) {
				to = j
			}
		}
		for j := 0; j < i && to < 0; j++ {
			if fits(rest, j, item) {
				to = j
			}
		}
		if to < 0 {
			continue // nowhere apart: it stays
		}
		out, moves, i = slices.Insert(rest, to, item), moves+1, 0
	}
	return out
}

// questionClock is how long a question lasts: the metro's topics each have their own.
func questionClock(topic, kind string, steps int) time.Duration {
	switch {
	case topic == learn.TopicMetroLines || topic == learn.TopicMetroNames:
		return 10 * time.Second
	case topic == learn.TopicMetroStations || topic == learn.TopicMetroMeetings:
		return 15 * time.Second
	case topic == learn.TopicMetroNeighbours:
		return 20 * time.Second
	case topic == learn.TopicMetroOrder:
		return 60 * time.Second
	case kind == QuizName:
		return 10 * time.Second
	case steps == 2:
		return 25 * time.Second
	}
	return 15 * time.Second
}

// maxPick is the longest pick, in characters: a metro answer is up to 17 stations' slugs.
const maxPick = 1024

// Answer: a racer's answer to question n (pick: the shape they chose; empty when its clock ran
// out). Answers come in order; n already answered is a retry and changes nothing.
func (r *Room) Answer(ctx context.Context, id, raceID uuid.UUID, n int, pick string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, err := r.member(id)
	if err != nil {
		return err
	}
	race := r.st.Race
	if race == nil || race.ID != raceID || (r.st.Phase != Playing && r.st.Phase != Final) {
		return game.ErrWrongPhase
	}
	run := race.run(id)
	if run == nil {
		return ErrNotInRoom // joined after it started: they watch
	}
	if n < 1 || !utf8.ValidString(pick) || utf8.RuneCountInString(pick) > maxPick || strings.ContainsFunc(pick, unicode.IsControl) {
		return game.ErrBadInput
	}
	if n <= run.Answered {
		return nil // a retry
	}
	now := r.now()
	if r.st.Phase != Playing || now.Before(race.StartAt) || now.After(race.Deadline.Add(guessGrace)) {
		return game.ErrWrongPhase
	}
	if n != run.Answered+1 || n > len(race.Questions) {
		return game.ErrBadInput
	}
	run.Answered++
	if learn.Right(race.Targets[n-1], pick) {
		run.Rights++
	}
	ms := int(earlier(now, race.Deadline).Sub(race.StartAt) / time.Millisecond)
	run.Picks = append(run.Picks, pick)
	run.Times = append(run.Times, max(ms-run.Ms, 0))
	run.Ms = ms
	run.Done = run.Answered == len(race.Questions)
	p.Total = run.Rights
	r.endIfRacersDone(ctx)
	r.changed(ctx)
	return nil
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// A racer who left or was kicked never holds up the race. With nobody finished,
// keep waiting for disconnected racers to return, as long as they still have seats.
func (r *Room) racersDone(now time.Time) bool {
	allLeft, finished := true, false
	for _, run := range r.st.Race.Runs {
		finished = finished || run.Done
		if p := r.player(run.Player); p != nil && !p.Left {
			allLeft = false
			if !run.Done && r.present(p, now) {
				return false
			}
		}
	}
	return allLeft || finished
}

func (r *Room) endIfRacersDone(ctx context.Context) {
	if r.st.Phase != Playing || r.st.Race == nil {
		return
	}
	now := r.now()
	if r.racersDone(now) {
		r.endRace(now)
		r.saveRaces(ctx, false)
	}
}

// endRace: the podium, and the race saved. A racer not done gets the race's length; what they
// left is wrong.
func (r *Room) endRace(now time.Time) {
	race := r.st.Race
	length := int(max(earlier(now, race.Deadline).Sub(race.StartAt), 0) / time.Millisecond)
	for _, run := range race.Runs {
		if !run.Done {
			run.Ms = length
		}
	}
	race.EndedAt = now
	r.st.Phase = Final
	r.st.NextAt = nil
	if !race.Saved {
		r.st.PendingRaces = append(r.st.PendingRaces, &pendingRace{Record: r.raceRecord()})
	}
}

func (r *Room) tickRace(ctx context.Context, now time.Time) bool {
	race := r.st.Race
	ended := race != nil && r.st.Phase == Playing && (now.After(race.Deadline.Add(guessGrace)) || r.racersDone(now))
	if ended {
		r.endRace(now)
	}
	saved := r.saveRaces(ctx, false)
	return ended || saved
}

// closeRace ends any live race and gives all queued records an immediate attempt.
func (r *Room) closeRace(ctx context.Context) {
	if r.st.Race != nil && r.st.Phase == Playing {
		r.endRace(r.now())
	}
	r.saveRaces(ctx, true)
}

// raceLoaded brings a race from a snapshot older than saved races up to date: an id, and an
// empty pick and time for each answer it kept none of. It is not saved (it began unsaved).
func (r *Room) raceLoaded() {
	race := r.st.Race
	if race == nil {
		return
	}
	if race.ID != uuid.Nil {
		// Older snapshots kept an unsaved result only on the podium.
		if r.st.Phase == Final && !race.Saved && !slices.ContainsFunc(r.st.PendingRaces, func(p *pendingRace) bool { return p.Record.ID == race.ID }) {
			r.st.PendingRaces = append(r.st.PendingRaces, &pendingRace{Record: r.raceRecord(), Tries: race.Tries})
		}
		return
	}
	race.ID, race.Saved = uuid.New(), true
	for _, run := range race.Runs {
		for len(run.Picks) < run.Answered {
			run.Picks, run.Times = append(run.Picks, ""), append(run.Times, 0)
		}
	}
}

// setRaceView fills the quiz settings and podium before the street round and results.
func (r *Room) setRaceView(v *View) bool {
	if r.st.Quiz == nil {
		return false
	}
	q := *r.st.Quiz
	v.Quiz, v.Max = &q, q.Size
	v.Race = r.raceView(r.now())
	if v.Race != nil {
		v.Max = len(v.Race.Questions)
	}
	return true
}

// raceView is the race on its countdown, on, and on its podium; runs best first.
func (r *Room) raceView(now time.Time) *RaceView {
	race := r.st.Race
	if race == nil || (r.st.Phase != Playing && r.st.Phase != Final) {
		return nil
	}
	v := &RaceView{ID: race.ID, Questions: race.Questions, Runs: make([]Run, len(race.Runs))}
	for i, run := range race.Runs {
		v.Runs[i] = *run
		v.Runs[i].Picks, v.Runs[i].Times = nil, nil
		if r.st.Phase == Final {
			v.Runs[i].Picks, v.Runs[i].Times = slices.Clone(run.Picks), slices.Clone(run.Times)
		}
	}
	slices.SortStableFunc(v.Runs, bestFirst)
	if r.st.Phase == Playing {
		if now.Before(race.StartAt) {
			left := race.StartAt.Sub(now)
			v.StartsIn = &left
		} else {
			left := max(race.Deadline.Sub(now), 0)
			v.Remaining = &left
		}
	}
	return v
}

// Recover closed rooms without waiting for a request. Their last pages already left.
func (h *Hub) Resume(ctx context.Context) {
	for ctx.Err() == nil {
		codes, err := h.Store.ClosingRooms(ctx)
		for _, code := range codes {
			if _, loadErr := h.load(ctx, code); loadErr != nil && !errors.Is(loadErr, ErrNotFound) {
				err = errors.Join(err, loadErr)
			}
		}
		if err == nil {
			return
		}
		slog.WarnContext(ctx, "resuming room snapshots", "err", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(persistEvery):
		}
	}
}

// ---------- saved races ----------

// RaceStore keeps finished races: Postgres, a fake in tests.
type RaceStore interface {
	// SaveRace writes a finished race (again: nothing) and returns each racer's previous race at
	// the same quiz and size, read before it was written.
	SaveRace(ctx context.Context, rec RaceRecord) (map[uuid.UUID]Previous, error)
}

// RaceRecord is a finished race as it is saved.
type RaceRecord struct {
	ID                 uuid.UUID
	Room               string
	Quiz               Quiz
	Topic, Area        string
	Questions          []string
	StartedAt, EndedAt time.Time
	Racers             []Racer // best first
}

// Racer is a run with its place: 1 for the best; a tie in both rights and time shares it. Seat is
// the racer's index in the room's order when the race started (their colour).
type Racer struct {
	Run
	Place int
	Seat  int
}

func (h *Hub) races() RaceStore {
	if h.Races != nil {
		return h.Races
	}
	return pgRaces{h.Pool}
}

// A finished record and its retry count survive changes to the game on screen.
type pendingRace struct {
	Record RaceRecord `json:"record"`
	Tries  int        `json:"tries"`
}

func (r *Room) saveRaces(ctx context.Context, force bool) bool {
	if len(r.st.PendingRaces) == 0 {
		return false
	}
	now := r.now()
	// A fast rematch waits for the same retry, so the older race can supply its previous score.
	if at := r.st.RetryRacesAt; !force && at != nil && now.Before(*at) {
		return false
	}
	r.st.PendingRaces = slices.DeleteFunc(r.st.PendingRaces, func(p *pendingRace) bool {
		prev, err := r.hub.races().SaveRace(ctx, p.Record)
		if err != nil {
			p.Tries++
		}
		finished := err == nil || p.Tries >= persistTries
		if race := r.st.Race; race != nil && race.ID == p.Record.ID {
			race.Saved, race.Tries = finished, p.Tries
			for _, run := range race.Runs {
				if v, ok := prev[run.Player]; ok {
					run.Previous = &v
				}
			}
		}
		if err != nil {
			if finished {
				slog.ErrorContext(ctx, "race lost", "room", r.st.Code, "race", p.Record.ID, "err", err)
			} else {
				slog.WarnContext(ctx, "race not saved yet", "room", r.st.Code, "race", p.Record.ID, "err", err)
			}
		}
		return finished
	})
	r.st.RetryRacesAt = nil
	if len(r.st.PendingRaces) > 0 {
		at := now.Add(persistEvery)
		r.st.RetryRacesAt = &at
	}
	return true
}

func (r *Room) raceRecord() RaceRecord {
	race := r.st.Race
	runs := make([]Run, len(race.Runs))
	seats := make(map[uuid.UUID]int, len(race.Runs))
	for i, run := range race.Runs {
		runs[i] = *run
		seats[run.Player] = i
	}
	slices.SortStableFunc(runs, bestFirst)
	rec := RaceRecord{
		ID: race.ID, Room: r.st.Code, Quiz: *r.st.Quiz, Topic: race.Topic, Area: race.Area,
		Questions: race.Questions, StartedAt: race.StartAt, EndedAt: race.EndedAt, Racers: make([]Racer, len(runs)),
	}
	for i, run := range runs {
		place := i + 1
		if i > 0 && run.Rights == runs[i-1].Rights && run.Ms == runs[i-1].Ms {
			place = rec.Racers[i-1].Place
		}
		rec.Racers[i] = Racer{Run: run, Place: place, Seat: seats[run.Player]}
	}
	return rec
}

// pgRaces is the RaceStore in Postgres: one transaction for the race and its racers.
type pgRaces struct{ pool *pgxpool.Pool }

func (p pgRaces) SaveRace(ctx context.Context, rec RaceRecord) (map[uuid.UUID]Previous, error) {
	prev := map[uuid.UUID]Previous{}
	err := pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		users := make([]uuid.UUID, len(rec.Racers))
		for i, rc := range rec.Racers {
			users[i] = rc.Player
		}
		rows, err := q.PreviousRaces(ctx, store.PreviousRacesParams{Users: users, Quiz: rec.Quiz.ID, Size: int32(rec.Quiz.Size), Before: rec.StartedAt})
		if err != nil {
			return err
		}
		for _, row := range rows {
			prev[row.UserID] = Previous{Rights: int(row.Rights), Ms: int(row.Ms)}
		}
		err = q.CreateRace(ctx, store.CreateRaceParams{
			ID: rec.ID, RoomCode: rec.Room, Quiz: rec.Quiz.ID, Topic: rec.Topic, Area: rec.Area, Size: int32(rec.Quiz.Size),
			Kind: rec.Quiz.Kind, Questions: rec.Questions, StartedAt: rec.StartedAt, EndedAt: rec.EndedAt,
		})
		if err != nil {
			return err
		}
		for _, rc := range rec.Racers {
			times := make([]int32, len(rc.Times))
			for i, ms := range rc.Times {
				times[i] = int32(ms)
			}
			err := q.CreateRacePlayer(ctx, store.CreateRacePlayerParams{
				RaceID: rec.ID, UserID: rc.Player, Seat: int32(rc.Seat), Place: int32(rc.Place), Rights: int32(rc.Rights), Ms: int32(rc.Ms),
				Done: rc.Done, Picks: append([]string{}, rc.Picks...), Times: times,
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return prev, nil
}
