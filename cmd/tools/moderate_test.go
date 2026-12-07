package main

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/hakim-134/api-geo-shafaq/internal/players"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
	"github.com/hakim-134/api-geo-shafaq/internal/testdb"
)

func TestPhotoModerationCommands(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	q := store.New(pool)
	ps := players.Service{Pool: pool, Q: q}
	u, err := q.CreateUser(ctx, store.CreateUserParams{Name: "Ali Valiyev", Avatar: "🐼"})
	if err != nil {
		t.Fatal(err)
	}
	if err := q.SetAccount(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	u, _, err = ps.SetPhoto(ctx, u.ID, []byte("photo"))
	if err != nil {
		t.Fatal(err)
	}
	if err := moderate(ctx, pool, "photo-off", []string{u.Name}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.GetPhoto(ctx, u.PhotoID); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("taken-down photo: %v", err)
	}
	if _, _, err := ps.SetPhoto(ctx, u.ID, []byte("replacement")); !errors.Is(err, players.ErrPhotoBlocked) {
		t.Fatalf("upload after photo-off: %v", err)
	}
	if err := moderate(ctx, pool, "photo-on", []string{u.ID.String()}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ps.SetPhoto(ctx, u.ID, []byte("replacement")); err != nil {
		t.Fatal(err)
	}

	// Suppress the update after the command finds the player. This gives the same
	// affected-row count as a merge deleting the account between those two queries.
	if _, err := pool.Exec(ctx, `CREATE FUNCTION skip_photo_update() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN RETURN NULL; END; $$;
		CREATE TRIGGER skip_photo_update BEFORE UPDATE OF photo_blocked_at ON users
		FOR EACH ROW EXECUTE FUNCTION skip_photo_update()`); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"photo-off", "photo-on"} {
		if err := moderate(ctx, pool, cmd, []string{u.ID.String()}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("%s with no affected player: %v", cmd, err)
		}
	}
}
