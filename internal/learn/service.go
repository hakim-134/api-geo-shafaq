package learn

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"math"
	"slices"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hakim-134/api-geo-shafaq/internal/places"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

var (
	ErrNotFound = errors.New("unknown quiz")
	ErrBadInput = errors.New("invalid quiz answers")
)

type Service struct {
	pool         *pgxpool.Pool
	q            *store.Queries
	mu           sync.Mutex
	local, world []definition
	buses        []places.BusRoute
	metro        *places.MetroNetwork
}

// New serves the geography quizzes, including Tashkent's transport quizzes when supplied.
func New(pool *pgxpool.Pool, buses []places.BusRoute, metro *places.MetroNetwork) *Service {
	return &Service{pool: pool, q: store.New(pool), buses: buses, metro: metro}
}

func (s *Service) quizzes(ctx context.Context) ([]definition, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	local, err := s.localQuizzes(ctx)
	if err != nil {
		return nil, err
	}
	if s.world == nil {
		countries, err := s.q.WorldCountries(ctx)
		if err != nil {
			return nil, err
		}
		s.world = worldQuizzes(countries)
	}
	return slices.Concat(local, s.world), nil
}

// Called with the catalogue lock held. Each dataset may be imported first.
func (s *Service) localQuizzes(ctx context.Context) ([]definition, error) {
	if s.local != nil {
		return s.local, nil
	}
	rows, err := s.q.LearnPlaces(ctx)
	if err != nil {
		return nil, err
	}
	defs := catalogue(rows)
	if len(rows) == 0 {
		return defs, nil // retry until the place tree is imported
	}
	// KADASTR: decision 0023. Restart after an import to rebuild the catalogue.
	mahallas, err := s.q.LearnMahallas(ctx)
	if err != nil {
		return nil, err
	}
	// KADASTR: decision 0031. Keep each mavze quiz next to its mahallas.
	mavzes, err := s.q.LearnMavzes(ctx)
	if err != nil {
		return nil, err
	}
	defs = append(defs, mahallaQuizzes(mahallas, mavzes)...)
	defs = append(defs, busQuizzes(s.buses, rows)...)
	s.local = append(defs, metroQuizzes(s.metro, rows)...)
	return s.local, nil
}

func (s *Service) find(ctx context.Context, id string) (definition, error) {
	defs, err := s.quizzes(ctx)
	if err != nil {
		return definition{}, err
	}
	for _, d := range defs {
		if d.card.ID == id {
			return d, nil
		}
	}
	return definition{}, ErrNotFound
}

type progress struct {
	known map[string]bool
	bests map[string][]Test
}

func readProgress(ctx context.Context, q *store.Queries, user uuid.UUID, defs []definition) (progress, error) {
	items := make(map[string]bool)
	ids := make([]string, 0, len(defs))
	for _, d := range defs {
		ids = append(ids, d.card.ID)
		for _, item := range d.items {
			items[item.ID] = true
		}
	}
	known, err := q.KnownItems(ctx, store.KnownItemsParams{UserID: user, Items: slices.Collect(maps.Keys(items))})
	if err != nil {
		return progress{}, err
	}
	bests, err := q.LearnBests(ctx, store.LearnBestsParams{UserID: user, Quizzes: ids})
	if err != nil {
		return progress{}, err
	}
	p := progress{known: make(map[string]bool, len(known)), bests: make(map[string][]Test)}
	for _, slug := range known {
		p.known[slug] = true
	}
	for _, b := range bests {
		p.bests[b.Quiz] = append(p.bests[b.Quiz], Test{Size: int(b.Size), Rights: int(b.Rights), Ms: int(b.Ms)})
	}
	return p, nil
}

func (p progress) card(d definition) Card {
	card := d.card
	card.Bests = p.bests[card.ID]
	firstUnknown := len(d.items)
	for i, item := range d.items {
		if p.known[item.ID] {
			card.Known++
		} else if i < firstUnknown {
			firstUnknown = i
		}
	}
	card.Level = len(card.Levels) - 1
	for i, size := range card.Levels {
		if firstUnknown < size {
			card.Level = i
			break
		}
	}
	return card
}

func (s *Service) List(ctx context.Context, user uuid.UUID) ([]Card, error) {
	defs, err := s.quizzes(ctx)
	if err != nil {
		return nil, err
	}
	p, err := readProgress(ctx, s.q, user, defs)
	if err != nil {
		return nil, err
	}
	cards := make([]Card, len(defs))
	for i, d := range defs {
		cards[i] = p.card(d)
	}
	return cards, nil
}

func (s *Service) Get(ctx context.Context, user uuid.UUID, id string) (Quiz, error) {
	d, err := s.find(ctx, id)
	if err != nil {
		return Quiz{}, err
	}
	p, err := readProgress(ctx, s.q, user, []definition{d})
	if err != nil {
		return Quiz{}, err
	}
	items := slices.Clone(d.items)
	for i := range items {
		items[i].Known = p.known[items[i].ID]
	}
	return Quiz{Card: p.card(d), Items: items}, nil
}

type Answer struct {
	Item  string
	Right bool
}

func (d definition) validate(answers []Answer, test *Test) error {
	if answers == nil || len(answers) > 50 {
		return ErrBadInput
	}
	for _, a := range answers {
		if !slices.ContainsFunc(d.items, func(item Item) bool { return a.Item == item.ID }) {
			return ErrBadInput
		}
	}
	if test != nil && (!slices.Contains(d.card.Levels, test.Size) || test.Rights < 0 || test.Rights > test.Size || test.Ms < 1 || test.Ms > math.MaxInt32) {
		return ErrBadInput
	}
	return nil
}

func (s *Service) Save(ctx context.Context, user uuid.UUID, id string, answers []Answer, test *Test) (Card, error) {
	d, err := s.find(ctx, id)
	if err != nil {
		return Card{}, err
	}
	if err := d.validate(answers, test); err != nil {
		return Card{}, err
	}
	var card Card
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if _, err := q.LockUser(ctx, user); err != nil {
			return err
		}
		for _, a := range answers {
			if err := q.RecordAnswer(ctx, store.RecordAnswerParams{UserID: user, Item: a.Item, Correct: a.Right}); err != nil {
				return err
			}
		}
		if test != nil {
			if err := q.RecordTest(ctx, store.RecordTestParams{UserID: user, Quiz: id, Size: int32(test.Size), Rights: int32(test.Rights), Ms: int32(test.Ms)}); err != nil {
				return err
			}
		}
		p, err := readProgress(ctx, q, user, []definition{d})
		if err != nil {
			return err
		}
		card = p.card(d)
		return nil
	})
	return card, err
}

// RaceItem is a quiz item as a room race asks it: Target is the shape a player taps or picks
// for it (the item's answer, else its place, else its id; the metro's encodings are judged by Right);
// two items of one Group are never asked one after the other.
type RaceItem struct{ ID, Target, Group string }

// RaceQuiz is a quiz for a room race (P1111 3.6): its items in the ladder's order, no progress.
type RaceQuiz struct {
	Topic  string
	Area   string // the place whose map it plays on
	Steps  int
	Levels []int
	Items  []RaceItem
}

func (s *Service) RaceQuiz(ctx context.Context, id string) (RaceQuiz, error) {
	d, err := s.find(ctx, id)
	if err != nil {
		return RaceQuiz{}, err
	}
	items := make([]RaceItem, len(d.items))
	for i, item := range d.items {
		items[i] = RaceItem{ID: item.ID, Target: cmp.Or(item.Answer, item.Place, item.ID), Group: item.Group}
	}
	return RaceQuiz{Topic: d.card.Topic, Area: d.card.Area, Steps: d.card.Steps, Levels: slices.Clone(d.card.Levels), Items: items}, nil
}
