// Command matchsim plays demo stranger duels against the local API.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"

	"github.com/hakim-134/api-geo-shafaq/internal/httpapi/oapi"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

var (
	api     = flag.String("api", "http://localhost:8131", "local API address")
	origin  = flag.String("origin", "http://localhost:8130", "game origin")
	n       = flag.Int("players", 4, "even number of accounts")
	place   = flag.String("place", "tashkent", "fun duel map slug")
	timeout = flag.Duration("timeout", 16*time.Minute, "deadline for the full simulation")
)

func main() {
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	if err := run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type player struct {
	client *http.Client
	user   oapi.User
}

func (p *player) call(ctx context.Context, method, path string, body, out any) error {
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, *api+path, &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Origin", *origin)
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		var e oapi.Error
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return fmt.Errorf("%s %s: HTTP %d %s", method, path, resp.StatusCode, e.Code)
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	_, err = io.Copy(io.Discard, resp.Body)
	return err
}

func newPlayer(ctx context.Context, pool *pgxpool.Pool) (*player, error) {
	jar, _ := cookiejar.New(nil)
	p := &player{client: &http.Client{Jar: jar, Timeout: 10 * time.Second}}
	var me oapi.Me
	if err := p.call(ctx, "POST", "/v1/session", nil, &me); err != nil {
		return nil, err
	}
	id := me.User.Id
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := q.AddIdentity(ctx, store.AddIdentityParams{Provider: "telegram", Subject: "sim-" + id.String(), UserID: id, Name: "Sim"}); err != nil {
			return err
		}
		return q.SetAccount(ctx, id)
	})
	if err != nil {
		return nil, err
	}
	if err := p.call(ctx, "GET", "/v1/me", nil, &me); err != nil {
		return nil, err
	}
	if me.User.Guest || me.User.Rating == nil || *me.User.Rating != (oapi.Rating{Value: 1000}) {
		return nil, errors.New("new account missing its initial rating")
	}
	p.user = me.User
	return p, nil
}

func (p *player) poll(ctx context.Context, kind oapi.MatchKind) (oapi.MatchStatus, error) {
	providers := []string{"demo"}
	body := oapi.MatchRequest{Kind: kind, Providers: &providers}
	if kind == oapi.Fun {
		body.Place = place
	}
	var st oapi.MatchStatus
	err := p.call(ctx, "POST", "/v1/match", body, &st)
	return st, err
}

func (p *player) play(ctx context.Context, kind oapi.MatchKind) error {
	var code string
	for code == "" {
		st, err := p.poll(ctx, kind)
		if err != nil {
			return err
		}
		if st.Status == oapi.Matched && st.Room != nil {
			code = *st.Room
			break
		}
		if st.Status != oapi.Waiting {
			return fmt.Errorf("unexpected match status %v", st)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	path := "/v1/rooms/" + code
	endpoint, err := url.Parse(*api)
	if err != nil {
		return err
	}
	headers := http.Header{"Origin": {*origin}}
	for _, c := range p.client.Jar.Cookies(endpoint) {
		headers.Add("Cookie", c.String())
	}
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, strings.Replace(*api, "http", "ws", 1)+path+"/live", headers)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	played := 0
	for {
		var msg oapi.RoomMessage
		if err := conn.ReadJSON(&msg); err != nil {
			return fmt.Errorf("room %s: %w", code, err)
		}
		s := msg.State
		if s == nil || s.Stranger == nil || s.Stranger.Kind != kind || s.Duel == nil {
			return fmt.Errorf("room %s: unexpected message %s", code, msg.T)
		}
		if (kind == oapi.Rated && s.Map.Slug != "uzbekistan") || (kind == oapi.Fun && (s.Stranger.Place == nil || *s.Stranger.Place != *place || s.Map.Slug != *place)) {
			return fmt.Errorf("room %s: wrong map %s", code, s.Map.Slug)
		}
		if s.Phase == "final" {
			if played == 0 {
				return errors.New("room finished without playing")
			}
			if kind == oapi.Rated && s.Duel.Ratings == nil {
				continue
			}
			return p.checkResult(ctx, s, kind)
		}
		rd := s.Round
		if rd == nil || rd.N <= played {
			continue
		}
		if rd.View.Provider != "demo" {
			return fmt.Errorf("room %s: unexpected provider %s", code, rd.View.Provider)
		}
		round := fmt.Sprintf("%s/rounds/%d", path, rd.N)
		if err := p.call(ctx, "POST", round+"/shown", oapi.RoundShown{}, nil); err != nil {
			return err
		}
		// Most demo streets are in the capital. Alternate plausible local guesses
		// with distant pins; the server scores them against the hidden panorama.
		pos := oapi.LatLon{Lat: 41.30 + (rand.Float64()-0.5)*0.12, Lon: 69.25 + (rand.Float64()-0.5)*0.2}
		if rand.IntN(2) == 0 {
			pos = oapi.LatLon{Lat: -30 - rand.Float64()*5, Lon: 20 + rand.Float64()*5}
		}
		if err := p.call(ctx, "POST", round+"/guess", oapi.GuessRequest{Pos: &pos}, nil); err != nil {
			return err
		}
		played = rd.N
	}
}

func (p *player) checkResult(ctx context.Context, s *oapi.RoomState, kind oapi.MatchKind) error {
	var me oapi.Me
	if err := p.call(ctx, "GET", "/v1/me", nil, &me); err != nil {
		return err
	}
	old, now := p.user.Rating, me.User.Rating
	if now == nil {
		return errors.New("missing profile rating")
	}
	if kind == oapi.Fun {
		if *now != *old || s.Duel.Ratings != nil {
			return errors.New("fun duel changed the rating")
		}
		return nil
	}
	ratings := *s.Duel.Ratings
	if len(ratings) != 2 || ratings[0].Player == ratings[1].Player {
		return errors.New("missing duelists in rating changes")
	}
	sum := 0
	found := false
	for _, c := range ratings {
		sum += c.After - c.Before
		if c.Player == p.user.Id && c.Before == old.Value && c.After == now.Value {
			found = true
		}
	}
	if !found || sum < -1 || sum > 1 || now.Duels != old.Duels+1 || now.Value == old.Value {
		return fmt.Errorf("room %s: inconsistent or unchanged rating %v -> %v, end screen %v", s.Code, *old, *now, ratings)
	}
	fmt.Printf("%s  %s  %d → %d\n", s.Code, p.user.Name, old.Value, now.Value)
	p.user = me.User
	return nil
}

func run(ctx context.Context) error {
	if *n < 2 || *n%2 != 0 {
		return errors.New("-players must be even and at least two")
	}
	if *place == "" || *place == "uzbekistan" {
		return errors.New("choose another place for the fun duel")
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("DATABASE_URL must point to the local API database")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	players := make([]*player, *n)
	for i := range players {
		p, err := newPlayer(ctx, pool)
		if err != nil {
			return err
		}
		players[i] = p
	}
	st, err := players[0].poll(ctx, oapi.Rated)
	if err != nil {
		return err
	}
	if st.Status != oapi.Waiting || st.Others != 0 {
		return fmt.Errorf("lone player saw %v", st)
	}
	fmt.Println("Lone player waiting, 0 others.")
	if err := players[0].call(ctx, "DELETE", "/v1/match", nil, nil); err != nil {
		return err
	}
	for _, kind := range []oapi.MatchKind{oapi.Rated, oapi.Fun} {
		group, gctx := errgroup.WithContext(ctx)
		participants := players
		if kind == oapi.Fun {
			participants = players[:2]
		}
		for _, p := range participants {
			group.Go(func() error { return p.play(gctx, kind) })
		}
		if err := group.Wait(); err != nil {
			return err
		}
	}
	fmt.Printf("Fun duel on %s finished with both ratings unchanged.\n", *place)
	return nil
}
