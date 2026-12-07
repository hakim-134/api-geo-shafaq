package players

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hakim-134/api-geo-shafaq/internal/auth"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
	"github.com/hakim-134/api-geo-shafaq/internal/testdb"
)

func TestAccounts(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	q := store.New(pool)
	s := &Service{Pool: pool, Q: q, TTL: time.Hour}
	var mapID int64
	if err := pool.QueryRow(ctx, `INSERT INTO maps (slug, name_uz, rules, pick) VALUES ('m', 'M', '{}', '{}') RETURNING id`).Scan(&mapID); err != nil {
		t.Fatal(err)
	}
	play := func(u uuid.UUID) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO games (user_id, map_id, rules, size_km, seed, status) VALUES ($1, $2, '{"rounds":5}', 10, 1, 'finished')`, u, mapID); err != nil {
			t.Fatal(err)
		}
	}
	games := func(u uuid.UUID) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM games WHERE user_id = $1`, u).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	guest := func() (store.User, string) {
		t.Helper()
		u, token, err := s.NewGuest(ctx, "test")
		if err != nil {
			t.Fatal(err)
		}
		return u, token
	}
	tg := auth.TelegramUser{ID: 42, FirstName: "Ali", Username: "ali"}.Identity()
	google := auth.Identity{Provider: "google", Subject: "g-1", Name: "Ali", Username: "ali@example.com"}

	// A guest plays on the phone, then signs in with Telegram through the bot.
	phone, phoneToken := guest()
	play(phone.ID)
	code, err := s.StartTelegram(ctx, phone)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := s.CheckTelegram(ctx, phone, "test", code); err != nil || out.Status != Pending {
		t.Fatalf("before Start: %+v, %v", out, err)
	}
	if ok, err := s.ConfirmTelegram(ctx, code, auth.TelegramUser{ID: 42, FirstName: "Ali", Username: "ali"}); !ok || err != nil {
		t.Fatalf("confirm: %v, %v", ok, err)
	}
	if ok, _ := s.ConfirmTelegram(ctx, code, auth.TelegramUser{ID: 99}); ok {
		t.Fatal("a code was confirmed twice")
	}
	out, err := s.CheckTelegram(ctx, phone, "test", code)
	if err != nil || out.Status != Linked || out.User.Guest {
		t.Fatalf("sign-in: %+v, %v", out, err)
	}
	if _, err := s.CheckTelegram(ctx, phone, "test", code); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a code was used twice: %v", err)
	}

	// On the laptop, another guest plays, signs in with Telegram, and links Google there.
	laptop, laptopToken := guest()
	play(laptop.ID)
	out, err = s.SignIn(ctx, &laptop, "test", tg)
	if err != nil || out.Status != SignedIn || out.User.ID != phone.ID || out.Token != "" {
		t.Fatalf("laptop sign-in: %+v, %v", out, err)
	}
	if u, err := s.FromToken(ctx, laptopToken); err != nil || u.ID != phone.ID {
		t.Fatalf("the laptop's session is %v, %v; want the phone's account", u.ID, err)
	}
	if _, err := q.GetUser(ctx, laptop.ID); err == nil {
		t.Fatal("the laptop's guest is still there")
	}
	acct := out.User
	if out, err := s.SignIn(ctx, &acct, "test", google); err != nil || out.Status != Linked {
		t.Fatalf("link google: %+v, %v", out, err)
	}
	if n := games(acct.ID); n != 2 {
		t.Fatalf("history: %d games, want both", n)
	}
	if u, _ := s.FromToken(ctx, phoneToken); u.ID != acct.ID {
		t.Fatal("the phone lost its session")
	}

	// A second account signs in with that Telegram: offered a merge, says yes.
	other, _ := guest()
	play(other.ID)
	if _, err := s.SignIn(ctx, &other, "test", auth.Identity{Provider: "google", Subject: "g-2"}); err != nil {
		t.Fatal(err)
	}
	other, _ = q.GetUser(ctx, other.ID)
	out, err = s.SignIn(ctx, &other, "test", tg)
	if err != nil || out.Status != Merge || out.Other.ID != acct.ID || out.MergeToken == "" {
		t.Fatalf("merge offer: %+v, %v", out, err)
	}
	if _, err := s.AcceptMerge(ctx, acct, out.MergeToken); !errors.Is(err, ErrNotFound) {
		t.Fatal("someone else's merge offer was accepted")
	}
	merged, err := s.AcceptMerge(ctx, other, out.MergeToken)
	if err != nil {
		t.Fatal(err)
	}
	ids, _ := q.UserIdentities(ctx, merged.ID)
	if n := games(merged.ID); n != 3 || len(ids) != 3 {
		t.Fatalf("after merge: %d games, %d identities; want 3 and 3", n, len(ids))
	}
	if u, _ := s.FromToken(ctx, phoneToken); u.ID != merged.ID {
		t.Fatal("the merged account's phone is signed out")
	}

	// Unlinking: never the last way in.
	for _, id := range ids[:2] {
		if err := s.Unlink(ctx, merged, IdentityID(id)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Unlink(ctx, merged, IdentityID(ids[2])); !errors.Is(err, ErrLastIdentity) {
		t.Fatalf("unlinked the last identity: %v", err)
	}

	// Names go through the filter; avatars come from the list.
	if _, err := s.UpdateProfile(ctx, merged, ptr("suka"), nil); !errors.Is(err, ErrBadName) {
		t.Fatal("a rude name passed")
	}
	if _, err := s.UpdateProfile(ctx, merged, nil, ptr("💩")); !errors.Is(err, ErrBadAvatar) {
		t.Fatal("an avatar off the list passed")
	}
	if u, err := s.UpdateProfile(ctx, merged, ptr(" Ali  Valiyev "), ptr("🦊")); err != nil || u.Name != "Ali Valiyev" || u.Avatar != "🦊" {
		t.Fatalf("profile: %+v, %v", u, err)
	}

	// Signing out everywhere ends every session.
	if err := s.Logout(ctx, &merged, phoneToken, true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FromToken(ctx, laptopToken); !errors.Is(err, ErrNoSession) {
		t.Fatal("the laptop is still signed in")
	}
}

func ptr(s string) *string { return &s }

func TestPrefs(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	s := &Service{Pool: pool, Q: store.New(pool), TTL: time.Hour}
	u, token, err := s.NewGuest(ctx, "test")
	if err != nil {
		t.Fatal(err)
	}
	u, err = s.UpdatePrefs(ctx, u, Prefs{Compass: "mnemonic"})
	if err != nil || UserPrefs(u).Compass != "mnemonic" {
		t.Fatalf("saved: %v %+v", err, UserPrefs(u))
	}
	// another device with the same account sees it
	if again, err := s.FromToken(ctx, token); err != nil || UserPrefs(again).Compass != "mnemonic" {
		t.Fatalf("from the session: %v %+v", err, UserPrefs(again))
	}
	u, _ = s.UpdatePrefs(ctx, u, Prefs{}) // nothing sent: nothing changes
	if UserPrefs(u).Compass != "mnemonic" {
		t.Fatal("an empty update cleared the compass")
	}
	if _, err := s.UpdatePrefs(ctx, u, Prefs{Compass: "sundial"}); !errors.Is(err, ErrBadPrefs) {
		t.Fatalf("unknown style: %v", err)
	}
}

func TestMergeLearnProgress(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	s := &Service{Pool: pool, Q: store.New(pool), TTL: time.Hour}
	keep, _, err := s.NewGuest(ctx, "keep")
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := s.NewGuest(ctx, "other")
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO learned (user_id,item,streak,rights,misses,updated_at) VALUES
		($1,'a',3,3,1,'2026-01-01'), ($2,'a',0,2,4,'2026-01-02'),
		($1,'b',4,4,0,'2026-01-02'), ($2,'b',0,0,1,'2026-01-01'),
		($2,'c',1,1,0,'2026-01-02')`, keep.ID, other.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO learn_bests (user_id,quiz,size,rights,ms,at) VALUES
		($1,'uz-regions',5,3,200,'2026-01-01'), ($2,'uz-regions',5,3,100,'2026-01-02'),
		($1,'uz-regions',10,7,100,'2026-01-02'), ($2,'uz-regions',10,6,50,'2026-01-01'),
		($2,'uz-regions',14,12,300,'2026-01-02')`, keep.ID, other.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.merge(ctx, keep.ID, other.ID); err != nil {
		t.Fatal(err)
	}

	for _, want := range []struct {
		item                   string
		streak, rights, misses int
	}{
		{"a", 0, 5, 5}, {"b", 4, 4, 1}, {"c", 1, 1, 0},
	} {
		var streak, rights, misses int
		var recent bool
		err := pool.QueryRow(ctx, `SELECT streak, rights, misses, updated_at = '2026-01-02'::timestamptz
			FROM learned WHERE user_id=$1 AND item=$2`, keep.ID, want.item).Scan(&streak, &rights, &misses, &recent)
		if err != nil || streak != want.streak || rights != want.rights || misses != want.misses || !recent {
			t.Errorf("%s: streak/rights/misses = %d/%d/%d, recent=%v, err=%v", want.item, streak, rights, misses, recent, err)
		}
	}
	for _, want := range []struct{ size, rights, ms int }{{5, 3, 100}, {10, 7, 100}, {14, 12, 300}} {
		var rights, ms int
		var recent bool
		err := pool.QueryRow(ctx, `SELECT rights,ms,at = '2026-01-02'::timestamptz
			FROM learn_bests WHERE user_id=$1 AND quiz='uz-regions' AND size=$2`, keep.ID, want.size).Scan(&rights, &ms, &recent)
		if err != nil || rights != want.rights || ms != want.ms || !recent {
			t.Errorf("size %d: rights/ms = %d/%d, recent=%v, err=%v", want.size, rights, ms, recent, err)
		}
	}
}

// A guest's saved races move with them; a race both raced in keeps the kept account's row.
func TestMergeMovesRaces(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	q := store.New(pool)
	s := &Service{Pool: pool, Q: q, TTL: time.Hour}
	keep, _, err := s.NewGuest(ctx, "keep")
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := s.NewGuest(ctx, "other")
	if err != nil {
		t.Fatal(err)
	}
	both, alone := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{both, alone} {
		err := q.CreateRace(ctx, store.CreateRaceParams{ID: id, RoomCode: "RACES", Quiz: "uz-regions", Topic: "regions",
			Area: "uzbekistan", Size: 5, Kind: "find", Questions: []string{}, StartedAt: time.Now(), EndedAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, rc := range []store.CreateRacePlayerParams{
		{RaceID: both, UserID: keep.ID, Place: 1, Rights: 5},
		{RaceID: both, UserID: other.ID, Place: 2, Rights: 3},
		{RaceID: alone, UserID: other.ID, Place: 1, Rights: 4},
	} {
		rc.Picks, rc.Times = []string{}, []int32{}
		if err := q.CreateRacePlayer(ctx, rc); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.merge(ctx, keep.ID, other.ID); err != nil {
		t.Fatal(err)
	}
	rows, err := q.MyRaces(ctx, store.MyRacesParams{UserID: keep.ID, Lim: 10})
	if err != nil {
		t.Fatal(err)
	}
	rights := map[uuid.UUID]int32{}
	for _, r := range rows {
		rights[r.ID] = r.Rights
	}
	if len(rows) != 2 || rights[both] != 5 || rights[alone] != 4 {
		t.Fatalf("the kept account's races: %+v", rows)
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM race_players WHERE user_id = $1`, other.ID).Scan(&left); err != nil || left != 0 {
		t.Fatalf("the other's rows: %d, %v", left, err)
	}
}

func TestMergePhotos(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	s := &Service{Pool: pool, Q: store.New(pool), TTL: time.Hour}
	account := func() store.User {
		t.Helper()
		out, err := s.SignIn(ctx, nil, "test", auth.Identity{Provider: "google", Subject: uuid.NewString()})
		if err != nil {
			t.Fatal(err)
		}
		return out.User
	}
	upload := func(u store.User) *uuid.UUID {
		t.Helper()
		updated, _, err := s.SetPhoto(ctx, u.ID, []byte(u.ID.String()))
		if err != nil || updated.PhotoID == nil {
			t.Fatalf("set photo: %v", err)
		}
		return updated.PhotoID
	}
	for _, tc := range []struct {
		name                                string
		keepPhoto, otherPhoto, otherBlocked bool
	}{
		{"keeps its own", true, true, false},
		{"inherits the other photo", false, true, false},
		{"inherits the block", true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			keep, other := account(), account()
			var want, moved *uuid.UUID
			if tc.keepPhoto {
				want = upload(keep)
			}
			if tc.otherPhoto {
				moved = upload(other)
				if want == nil {
					want = moved
				}
			}
			if tc.otherBlocked {
				if _, err := s.TakeDownPhoto(ctx, other.ID); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.merge(ctx, keep.ID, other.ID); err != nil {
				t.Fatal(err)
			}
			got, err := s.Q.GetUser(ctx, keep.ID)
			if err != nil || got.PhotoID == nil || *got.PhotoID != *want || (got.PhotoBlockedAt != nil) != tc.otherBlocked {
				t.Fatalf("merged user: %+v %v", got, err)
			}
			photo, err := s.Q.GetPhoto(ctx, want)
			wantData := keep.ID.String()
			if !tc.keepPhoto {
				wantData = other.ID.String()
			}
			if err != nil || string(photo) != wantData {
				t.Fatalf("merged photo: %q %v", photo, err)
			}
			if moved != nil && *moved != *want {
				if _, err := s.Q.GetPhoto(ctx, moved); !errors.Is(err, pgx.ErrNoRows) {
					t.Fatalf("superseded photo: %v", err)
				}
			}
		})
	}
}
