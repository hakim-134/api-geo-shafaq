package room

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hakim-134/api-geo-shafaq/internal/maps"
	"github.com/hakim-134/api-geo-shafaq/internal/rules"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

func TestStrangerReservationTimeout(t *testing.T) {
	now := time.Now()
	h := Hub{Store: &memStore{m: map[string][]byte{}}, Now: func() time.Time { return now }}
	a, b := Who{ID: uuid.New()}, Who{ID: uuid.New()}
	r, err := h.create(t.Context(), &maps.Map{}, rules.Default, nil, uuid.Nil, []Who{a, b}, &Stranger{Kind: "rated", Queued: map[uuid.UUID]time.Time{a.ID: now, b.ID: now}})
	must(t, err)
	if err := r.Check(uuid.New()); !errors.Is(err, ErrFull) {
		t.Fatalf("outsider admitted: %v", err)
	}
	pages := []*page{{}, {}}
	for _, p := range pages {
		must(t, r.Join(t.Context(), p, a))
	}
	if r.st.Host != uuid.Nil || r.st.Phase != Lobby || r.st.Duel.Start != 6000 {
		t.Fatal("two tabs started the duel or assigned a host")
	}
	if err := r.Start(t.Context(), a.ID); !errors.Is(err, ErrNotHost) {
		t.Fatalf("start: %v", err)
	}
	now = now.Add(20 * time.Second)
	h.Tick(t.Context())
	for _, p := range pages {
		if p.closed != "closed" {
			t.Fatalf("bye %q", p.closed)
		}
	}
	if code, _ := h.ActiveMatch(a.ID); code != "" || r.st.Duel.Over {
		t.Fatal("unplayed match survived timeout or produced a result")
	}
}

func TestStrangerRoundAndForfeit(t *testing.T) {
	f := setup(t, 2)
	ctx := t.Context()
	q := store.New(f.pool)
	a, b := f.users[0], f.users[1]
	for _, id := range []uuid.UUID{a.ID, b.ID} {
		must(t, q.SetAccount(ctx, id))
	}
	a.Guest, b.Guest = false, false
	m, err := f.svc.Catalog.Get(ctx, "city")
	must(t, err)
	code, err := f.hub.CreateMatch(ctx, Stranger{Kind: "rated", Queued: map[uuid.UUID]time.Time{a.ID: f.now(), b.ID: f.now()}}, m, []string{"demo"}, a, b)
	must(t, err)
	f.hub = f.newHub()
	f.hub.Resume(ctx)
	if got, _ := f.hub.ActiveMatch(b.ID); got != code {
		t.Fatal("lost match on restart")
	}
	r, err := f.hub.Get(ctx, code)
	must(t, err)
	must(t, r.Join(ctx, &page{}, a))
	must(t, r.Join(ctx, &page{}, b))
	if r.st.Phase != Playing {
		t.Fatal("two pages did not start the duel")
	}
	must(t, r.Shown(ctx, a.ID, 1, nil))
	f.clock = f.clock.Add(9 * time.Second)
	must(t, r.Shown(ctx, b.ID, 1, nil))
	must(t, r.Shown(ctx, a.ID, 1, nil)) // does not reset the first player's clock
	actual := r.st.Round.Actual
	must(t, r.Guess(ctx, a.ID, 1, &actual))
	f.clock = f.clock.Add(8 * time.Second)
	must(t, r.Guess(ctx, b.ID, 1, &actual))
	flags, err := q.Suspects(ctx)
	must(t, err)
	if len(flags) != 1 || flags[0].ID != b.ID || flags[0].Flags != 1 {
		t.Fatalf("per-player flags: %v", flags)
	}
	must(t, r.Quit(ctx, a.ID))
	if r.st.Phase != Final || *r.st.Duel.Winner != b.ID || len(r.st.Duel.Ratings) != 2 {
		t.Fatalf("forfeit: %+v", r.st.Duel)
	}
	if got, _ := f.hub.ActiveMatch(b.ID); got != "" {
		t.Fatal("finished player still matched")
	}
}
