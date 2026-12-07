// Package rating records the outcome of rated stranger duels.
package rating

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/google/uuid"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Change struct {
	Player uuid.UUID `json:"player"`
	Before int32     `json:"before"`
	After  int32     `json:"after"`
}

func delta(a, b int32, outcome float64) int32 {
	expected := 1 / (1 + math.Pow(10, (float64(b)-float64(a))/400))
	return int32(math.Round(32 * (outcome - expected)))
}

// Apply locks both accounts in ID order. A replay returns the recorded before/after,
// even if either player has since played other duels.
func Apply(ctx context.Context, pool *pgxpool.Pool, gameID uuid.UUID, code string, a, b uuid.UUID, winner *uuid.UUID) ([]Change, error) {
	var changes []Change
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		rows, err := q.LockRatings(ctx, []uuid.UUID{a, b})
		if err != nil {
			return err
		}
		old, err := q.GetRatedDuel(ctx, gameID)
		if err == nil {
			changes = []Change{{old.PlayerA, old.BeforeA, old.AfterA}, {old.PlayerB, old.BeforeB, old.AfterB}}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if len(rows) != 2 {
			return fmt.Errorf("rated duel %s needs two accounts", gameID)
		}
		ra, rb := rows[0].Rating, rows[1].Rating
		if rows[0].ID != a {
			ra, rb = rb, ra
		}
		outcome := 0.5
		if winner != nil {
			if *winner == a {
				outcome = 1
			} else {
				outcome = 0
			}
		}
		d := delta(ra, rb, outcome)
		changes = []Change{{a, ra, ra + d}, {b, rb, rb - d}}
		if err := q.SaveRatedDuel(ctx, store.SaveRatedDuelParams{GameID: gameID, RoomCode: code, PlayerA: a, PlayerB: b, Winner: winner, BeforeA: ra, BeforeB: rb, AfterA: ra + d, AfterB: rb - d}); err != nil {
			return err
		}
		for _, c := range changes {
			if err := q.SetRating(ctx, store.SetRatingParams{ID: c.Player, Rating: c.After}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return changes, nil
}
