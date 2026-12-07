// Package match pairs callers of the polling endpoint. Waiting entries live only in this process.
package match

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/hakim-134/api-geo-shafaq/internal/room"
)

type Key struct{ Kind, Place, Providers string }
type Entry struct {
	Key               Key
	Who               room.Who
	Rating            int32
	Joined, refreshed time.Time
}
type Status struct {
	Code   string
	Wait   time.Duration
	Others int
}
type Queue struct {
	mu      sync.Mutex
	waiting []Entry // arrival order, one entry per account or guest
}

func (q *Queue) Leave(id uuid.UUID) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.waiting = slices.DeleteFunc(q.waiting, func(e Entry) bool { return e.Who.ID == id })
}

// Poll serializes seat assignment with refresh and cancellation. Rated callers collect
// until the next refresh (normally two seconds) so simultaneous arrivals can be compared.
func (q *Queue) Poll(ctx context.Context, e Entry, active func(uuid.UUID) (string, time.Duration), open func(context.Context, Entry, Entry) (string, error)) (Status, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := time.Now()
	q.waiting = slices.DeleteFunc(q.waiting, func(p Entry) bool {
		return now.Sub(p.refreshed) >= 6*time.Second || (p.Who.ID == e.Who.ID && p.Key != e.Key)
	})
	if code, wait := active(e.Who.ID); code != "" {
		return Status{Code: code, Wait: wait}, nil
	}
	i := slices.IndexFunc(q.waiting, func(p Entry) bool { return p.Who.ID == e.Who.ID })
	refreshing := i >= 0
	e.refreshed = now
	e.Joined = now
	if refreshing {
		e.Joined = q.waiting[i].Joined
		q.waiting[i] = e
	} else {
		q.waiting = append(q.waiting, e)
	}
	var peers []Entry
	for _, p := range q.waiting {
		if p.Key == e.Key {
			peers = append(peers, p)
		}
	}
	st := Status{Wait: now.Sub(e.Joined), Others: len(peers) - 1}
	if len(peers) < 2 || (e.Key.Kind == "rated" && !refreshing) {
		return st, nil
	}
	a, b := pair(peers, now)
	code, err := open(ctx, a, b)
	if err != nil {
		return Status{}, err
	}
	q.waiting = slices.DeleteFunc(q.waiting, func(p Entry) bool { return p.Who.ID == a.Who.ID || p.Who.ID == b.Who.ID })
	if e.Who.ID == a.Who.ID || e.Who.ID == b.Who.ID {
		st.Code = code
		st.Others = len(peers) - 2
	} else {
		st.Others -= 2
	}
	return st, nil
}

func pair(peers []Entry, now time.Time) (Entry, Entry) {
	a, b := peers[0], peers[1]
	if a.Key.Kind != "rated" || now.Sub(a.Joined) >= 10*time.Second {
		return a, b
	}
	// A closest pair is adjacent in rating order. Stable sort preserves FIFO within ties.
	slices.SortStableFunc(peers, func(x, y Entry) int { return int(x.Rating) - int(y.Rating) })
	a, b = peers[0], peers[1]
	for i := 2; i < len(peers); i++ {
		x, y := peers[i-1], peers[i]
		if y.Rating-x.Rating < b.Rating-a.Rating {
			a, b = x, y
		}
	}
	return a, b
}
