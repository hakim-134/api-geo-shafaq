package rating

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
	"github.com/hakim-134/api-geo-shafaq/internal/testdb"
)

func TestElo(t *testing.T) {
	for _, tc := range []struct {
		a, b    int32
		outcome float64
		want    int32
	}{
		{1000, 1000, 1, 16}, {1000, 1000, 0, -16}, {1000, 1000, 0.5, 0},
		{1000, 1400, 1, 29}, {1000, 1400, 0, -3}, {1000, 1400, 0.5, 13},
	} {
		if d := delta(tc.a, tc.b, tc.outcome); d != tc.want || delta(tc.b, tc.a, 1-tc.outcome) != -d {
			t.Errorf("%+v: delta %d", tc, d)
		}
	}
}

func TestRatingWriteOnce(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	q := store.New(pool)
	account := func(name string) uuid.UUID {
		u, err := q.CreateUser(ctx, store.CreateUserParams{Name: name, Avatar: "🐼"})
		if err != nil {
			t.Fatal(err)
		}
		if err := q.SetAccount(ctx, u.ID); err != nil {
			t.Fatal(err)
		}
		return u.ID
	}
	a, b := account("Sim A"), account("Sim B")
	id := uuid.New()
	type result struct {
		changes []Change
		err     error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() { c, err := Apply(ctx, pool, id, "ABCDE", a, b, &b); results <- result{c, err} }()
	}
	want := []Change{{a, 1000, 984}, {b, 1000, 1016}}
	for range 2 {
		r := <-results
		if r.err != nil || !slices.Equal(r.changes, want) {
			t.Fatalf("concurrent rating: %v, %v", r.changes, r.err)
		}
	}
	// The code has been recycled for a new game. Replaying the original afterwards
	// must return its historical ratings and count neither duel a second time.
	if _, err := Apply(ctx, pool, uuid.New(), "ABCDE", a, b, nil); err != nil {
		t.Fatal(err)
	}
	replay, err := Apply(ctx, pool, id, "ABCDE", a, b, &b)
	if err != nil || !slices.Equal(replay, want) {
		t.Fatalf("replay: %v, %v", replay, err)
	}
	for i, id := range []uuid.UUID{a, b} {
		user, err := q.GetUser(ctx, id)
		if err != nil || user.RatedDuels != 2 || user.Rating != []int32{985, 1015}[i] {
			t.Fatalf("account: %v, %v", user, err)
		}
	}
}
