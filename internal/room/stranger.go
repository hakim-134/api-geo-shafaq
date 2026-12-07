package room

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/hakim-134/api-geo-shafaq/internal/game"
	"github.com/hakim-134/api-geo-shafaq/internal/geo"
	"github.com/hakim-134/api-geo-shafaq/internal/maps"
	"github.com/hakim-134/api-geo-shafaq/internal/rating"
	"github.com/hakim-134/api-geo-shafaq/internal/rules"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

type Stranger struct {
	Kind   string                  `json:"kind"`
	Place  string                  `json:"place,omitempty"`
	Queued map[uuid.UUID]time.Time `json:"queued"`
}

// CreateMatch reserves both seats before the room is saved or published.
func (h *Hub) CreateMatch(ctx context.Context, stranger Stranger, m *maps.Map, providers []string, a, b Who) (string, error) {
	// every stranger duel plays the same rules: the game's defaults, whatever the map's row says
	rs := rules.Default
	rs.Providers = append([]string{}, providers...)
	if err := rs.Validate(h.Games.Reg.Known()); err != nil {
		return "", game.ErrBadInput
	}
	checked, err := h.Games.PlayableRules(ctx, m, rulesForGame(rs, true))
	if err != nil {
		return "", err
	}
	checked.Rounds = rs.Rounds
	r, err := h.create(ctx, m, checked, nil, uuid.Nil, []Who{a, b}, &stranger)
	if err != nil {
		return "", err
	}
	return r.st.Code, nil
}

// indexMatch runs under the hub lock, before the room is published. A restored
// result with a pending write still owns both seats until their ratings are known.
func (h *Hub) indexMatch(r *Room) {
	if r.st.Stranger == nil || r.st.Gone || (r.st.Phase == Final && !r.ratingPending()) {
		return
	}
	if h.matches == nil {
		h.matches = map[uuid.UUID]*Room{}
	}
	for _, p := range r.st.Players {
		h.matches[p.ID] = r
	}
}

func (h *Hub) ActiveMatch(id uuid.UUID) (string, time.Duration) {
	h.mu.Lock()
	r := h.matches[id]
	h.mu.Unlock()
	if r == nil {
		return "", 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.st.Gone || (r.st.Phase == Final && !r.ratingPending()) || r.joinExpired() {
		return "", 0
	}
	return r.st.Code, r.st.CreatedAt.Sub(r.st.Stranger.Queued[id])
}

func (r *Room) joinExpired() bool {
	return r.st.Stranger != nil && r.st.Phase == Lobby && !r.now().Before(r.st.CreatedAt.Add(20*time.Second))
}
func (r *Room) rated() bool { return r.st.Stranger != nil && r.st.Stranger.Kind == "rated" }
func (r *Room) ratingPending() bool {
	return r.rated() && r.st.Duel.Over && len(r.st.Duel.Ratings) == 0
}

// Run only after a snapshot containing the final outcome has been saved.
func (r *Room) tryRating(ctx context.Context) bool {
	if !r.ratingPending() || r.now().Before(r.retryRatingAt) {
		return false
	}
	d := r.st.Duel
	changes, err := rating.Apply(ctx, r.hub.Pool, r.st.GameID, r.st.Code, d.Sides[0].Player, d.Sides[1].Player, d.Winner)
	if err != nil {
		slog.WarnContext(ctx, "duel rating pending", "room", r.st.Code, "err", err)
		r.retryRatingAt = r.now().Add(persistEvery)
		return false
	}
	d.Ratings = changes
	return true
}

func (r *Room) noteShown(rd *Round, id uuid.UUID) bool {
	if !r.rated() {
		return false
	}
	if _, ok := rd.PlayerShown[id]; ok {
		return false
	}
	if rd.PlayerShown == nil {
		rd.PlayerShown = map[uuid.UUID]time.Time{}
	}
	rd.PlayerShown[id] = r.now()
	return true
}

func (r *Room) flagGuess(ctx context.Context, rd *Round, id uuid.UUID, pos *geo.Point, now time.Time) error {
	shown, ok := rd.PlayerShown[id]
	if !ok || !r.rated() || pos == nil {
		return nil
	}
	elapsed := now.Sub(shown)
	if elapsed < 0 || elapsed > 8*time.Second {
		return nil
	}
	km := geo.DistanceKm(rd.Actual, *pos)
	if km > 0.1 {
		return nil
	}
	return store.New(r.hub.Pool).FlagGuess(ctx, store.FlagGuessParams{GameID: r.st.GameID, RoomCode: r.st.Code, UserID: id, RoundN: int32(rd.N), Km: km, Ms: int32(elapsed.Milliseconds()), At: now})
}
