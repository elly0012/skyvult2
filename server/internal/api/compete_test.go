package api

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/elly0012/skyvult2/server/internal/game"
	"github.com/elly0012/skyvult2/server/internal/store"
)

func signUp(t *testing.T, c *client, name, email string) userResp {
	t.Helper()
	var u userResp
	if code := c.do("POST", "/api/auth/signup", map[string]string{"name": name, "email": email, "password": "hunter2hunter2"}, &u); code != 200 {
		t.Fatalf("signup %s: %d %s", email, code, u.Error)
	}
	return u
}

type tourney struct {
	ID         string   `json:"id"`
	Status     string   `json:"status"`
	Players    int      `json:"players"`
	MaxPlayers int      `json:"maxPlayers"`
	Joined     bool     `json:"joined"`
	Prizes     []string `json:"prizes"`
}

func TestLeaderboardAndTournaments(t *testing.T) {
	ts, eng, srv := newServerFull(t)
	boss, alice, bob, carol, dave := newClient(t, ts), newClient(t, ts), newClient(t, ts), newClient(t, ts), newClient(t, ts)
	signUp(t, boss, "Boss", "boss@skyvult.test")
	a := signUp(t, alice, "Alice", "alice@example.com")
	b := signUp(t, bob, "Bob", "bob@example.com")
	c := signUp(t, carol, "Carol", "carol@example.com")
	signUp(t, dave, "Dave", "dave@example.com")

	now := time.Now()
	cup := map[string]any{
		"name": "Test Cup", "description": "A test.", "roomId": "demo",
		"startsAt": now.Add(-time.Minute).UnixMilli(), "endsAt": now.Add(time.Hour).UnixMilli(),
		"maxPlayers": 3, "prizes": []string{"Gold", " Silver ", ""},
	}
	var e userResp
	if code := alice.do("POST", "/api/admin/tournaments", cup, &e); code != 403 || e.Error != "Admins only" {
		t.Fatalf("player creating a tournament: %d %q", code, e.Error)
	}
	if code := boss.do("POST", "/api/admin/tournaments", map[string]any{"name": "X", "roomId": "demo"}, &e); code != 400 {
		t.Fatalf("bad tournament: %d", code)
	}
	if code := boss.do("POST", "/api/admin/tournaments", cup, &e); code != 204 {
		t.Fatalf("create: %d %s", code, e.Error)
	}

	var list []tourney
	newClient(t, ts).do("GET", "/api/tournaments", nil, &list)
	if len(list) != 1 || list[0].Status != "live" || list[0].Players != 0 || !slices.Equal(list[0].Prizes, []string{"Gold", "Silver"}) {
		t.Fatalf("list: %+v", list)
	}
	id := list[0].ID
	for _, p := range []*client{alice, bob, carol, alice} {
		if code := p.do("POST", "/api/tournaments/"+id+"/join", nil, &e); code != 204 {
			t.Fatalf("join: %d %s", code, e.Error)
		}
	}
	if code := dave.do("POST", "/api/tournaments/"+id+"/join", nil, &e); code != 409 || e.Error != "This tournament is full" {
		t.Fatalf("join full: %d %q", code, e.Error)
	}
	alice.do("GET", "/api/tournaments", nil, &list)
	if list[0].Players != 3 || !list[0].Joined {
		t.Fatalf("after joins: %+v", list[0])
	}

	// One round in the tournament's room: Alice up, Bob down, Carol sits out.
	sub, leave, _ := eng.Subscribe("demo", "")
	st := <-sub.C
	leave()
	for p, pick := range map[*client]string{alice: "up", bob: "down"} {
		if code := p.do("POST", "/api/rooms/demo/rounds/"+st.RoundID+"/prediction", map[string]string{"pick": pick}, &e); code != 204 {
			t.Fatalf("pick: %d %s", code, e.Error)
		}
	}
	ctx := context.Background()
	lock := time.UnixMilli(st.PhaseEndsAt)
	eng.Step(ctx, lock)
	eng.Step(ctx, lock.Add(game.LockedFor))

	var log []struct {
		Outcome string `json:"outcome"`
	}
	alice.do("GET", "/api/rooms/demo/rounds?limit=1", nil, &log)
	outcome := log[0].Outcome
	first, second, net := a.ID, b.ID, 0.6
	switch outcome {
	case "down":
		first, second = b.ID, a.ID
	case "flat": // tie: earlier joiner first
		net = 0
	}

	var board []leaderEntry
	carol.do("GET", "/api/leaderboard?period=day", nil, &board)
	if len(board) != 3 || board[0].UserID != first || board[0].Score != net || board[0].Rounds != 1 || board[0].Rank != 1 {
		t.Fatalf("leaderboard (%s): %+v", outcome, board)
	}
	// Carol hasn't played: she's listed (as "me") with 0, which ranks above a loss and below a win.
	wantCarol := 1 // index: winner, Carol, loser
	if net == 0 {
		wantCarol = 2 // all on 0; those who played come first
	}
	if mine := board[wantCarol]; mine.UserID != c.ID || !mine.IsMe || mine.Rounds != 0 || mine.Rank != wantCarol+1 {
		t.Fatalf("caller with no rounds (%s): %+v", outcome, board)
	}
	newClient(t, ts).do("GET", "/api/leaderboard?period=all", nil, &board)
	if len(board) != 2 || board[0].IsMe || board[1].UserID != second {
		t.Fatalf("signed-out leaderboard: %+v", board)
	}
	if code := alice.do("GET", "/api/leaderboard?period=year", nil, &e); code != 400 {
		t.Fatalf("bad period: %d", code)
	}

	var stand []leaderEntry
	bob.do("GET", "/api/tournaments/"+id+"/standings", nil, &stand)
	if len(stand) != 3 || stand[0].UserID != first || stand[wantCarol].UserID != c.ID || stand[wantCarol].Rounds != 0 || !stand[slices.IndexFunc(stand, func(e leaderEntry) bool { return e.UserID == b.ID })].IsMe {
		t.Fatalf("standings: %+v", stand)
	}

	// Not over yet: nothing awarded.
	if err := srv.AwardFinished(ctx); err != nil {
		t.Fatal(err)
	}
	var me userResp
	alice.do("GET", "/api/me", nil, &me)
	if slices.Contains(me.Badges, "Gold") || slices.Contains(me.Badges, "Silver") {
		t.Fatalf("awarded early: %v", me.Badges)
	}

	// After the end (plus time for the last round to settle), the top two who played get badges.
	srv.now = func() time.Time { return now.Add(time.Hour + awardDelay + time.Second) }
	for range 2 { // twice: must not award again
		if err := srv.AwardFinished(ctx); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]string{first: "Gold", second: "Silver"}
	for _, p := range []*client{alice, bob, carol} {
		var u userResp
		p.do("GET", "/api/me", nil, &u)
		n := 0
		for _, b := range u.Badges {
			if b == "Gold" || b == "Silver" {
				n++
				if want[u.ID] != b {
					t.Fatalf("%s got %s", u.Name, b)
				}
			}
		}
		if (want[u.ID] != "") != (n == 1) {
			t.Fatalf("%s badges: %v", u.Name, u.Badges)
		}
	}

	dave.do("GET", "/api/tournaments", nil, &list)
	if list[0].Status != "finished" {
		t.Fatalf("status after end: %s", list[0].Status)
	}
	if code := dave.do("POST", "/api/tournaments/"+id+"/join", nil, &e); code != 409 || e.Error != "This tournament has finished" {
		t.Fatalf("join finished: %d %q", code, e.Error)
	}
}

func TestBoardCache(t *testing.T) {
	c := boardCache{ttl: 10 * time.Second}
	calls := 0
	load := func() ([]store.Score, error) { calls++; return []store.Score{{UserID: fmt.Sprint(calls)}}, nil }
	t0 := time.Unix(1_800_000_000, 0)
	ctx := context.Background()
	a, _ := c.get(ctx, "day", t0, load)
	b, _ := c.get(ctx, "day", t0.Add(9*time.Second), load)
	w, _ := c.get(ctx, "week", t0, load)
	d, _ := c.get(ctx, "day", t0.Add(11*time.Second), load)
	if a[0].UserID != "1" || b[0].UserID != "1" || w[0].UserID != "2" || d[0].UserID != "3" {
		t.Fatalf("cache: %v %v %v %v", a, b, w, d)
	}
	var wg sync.WaitGroup
	for range 50 { // a crowd at expiry: one load
		wg.Add(1)
		go func() { defer wg.Done(); c.get(ctx, "all", t0, load) }()
	}
	wg.Wait()
	if calls != 4 {
		t.Fatalf("%d loads for 50 simultaneous requests", calls-3)
	}
}
