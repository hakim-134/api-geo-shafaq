package match

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hakim-134/api-geo-shafaq/internal/room"
)

func TestPair(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		kind string
		age  time.Duration
		a, b int32
	}{
		{"fun", 0, 800, 1500}, {"rated", 9 * time.Second, 995, 1000}, {"rated", 10 * time.Second, 800, 1500},
	} {
		var peers []Entry
		for i, r := range []int32{800, 1500, 1000, 995} {
			e := Entry{Rating: r, Key: Key{Kind: tc.kind}, Joined: now}
			if i == 0 {
				e.Joined = now.Add(-tc.age)
			}
			peers = append(peers, e)
		}
		a, b := pair(peers, now)
		if a.Rating != tc.a || b.Rating != tc.b {
			t.Errorf("%+v: paired %d, %d", tc, a.Rating, b.Rating)
		}
	}
}

func TestQueue(t *testing.T) {
	var q Queue
	waiting := func(k Key) Entry { return Entry{Key: k, Who: room.Who{ID: uuid.New()}} }
	key := Key{"fun", "tashkent", "demo"}
	a, b := waiting(key), waiting(key)
	rooms := map[uuid.UUID]string{}
	opens := 0
	poll := func(e Entry) Status {
		st, err := q.Poll(t.Context(), e, func(id uuid.UUID) (string, time.Duration) { return rooms[id], 0 },
			func(_ context.Context, x, y Entry) (string, error) {
				if x.Who.ID == y.Who.ID || x.Key != y.Key {
					return "", context.Canceled
				}
				opens++
				rooms[x.Who.ID], rooms[y.Who.ID] = "ROOM1", "ROOM1"
				return "ROOM1", nil
			})
		if err != nil {
			t.Error(err)
		}
		return st
	}
	empty := func(e Entry) {
		t.Helper()
		if s := poll(e); s.Code != "" || s.Others != 0 {
			t.Fatalf("want lone player, got %v", s)
		}
	}
	empty(a)
	empty(a)
	empty(waiting(Key{"fun", "tashkent", ""}))
	empty(waiting(Key{"fun", "other", "demo"}))
	empty(waiting(Key{"rated", "tashkent", "demo"}))
	q.Leave(a.Who.ID)
	empty(b)
	q.waiting[len(q.waiting)-1].refreshed = time.Now().Add(-6 * time.Second)
	empty(a)
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if s := poll(b); s.Code != "ROOM1" {
				t.Errorf("match: %v", s)
			}
		}()
	}
	wg.Wait()
	if opens != 1 {
		t.Fatalf("%d rooms opened", opens)
	}
	q.Leave(a.Who.ID)
	if s := poll(a); s.Code != "ROOM1" {
		t.Fatalf("lost reserved seat: %v", s)
	}
}

func TestRatedQueueCountAndSwitch(t *testing.T) {
	var q Queue
	active := func(uuid.UUID) (string, time.Duration) { return "", 0 }
	open := func(_ context.Context, a, b Entry) (string, error) {
		t.Fatalf("unexpected pair %v, %v", a, b)
		return "", nil
	}
	key := Key{Kind: "rated", Place: "uzbekistan"}
	a := Entry{Key: key, Who: room.Who{ID: uuid.New()}}
	b := Entry{Key: key, Who: room.Who{ID: uuid.New()}}
	q.Poll(t.Context(), a, active, open)
	if s, _ := q.Poll(t.Context(), b, active, open); s.Others != 1 {
		t.Fatalf("waiting: %v", s)
	}
	b.Key = Key{Kind: "fun", Place: "tashkent"}
	q.Poll(t.Context(), b, active, open)
	if s, _ := q.Poll(t.Context(), a, active, open); s.Others != 0 {
		t.Fatalf("after switch: %v", s)
	}
}
