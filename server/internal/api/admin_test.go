package api

import (
	"context"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elly0012/skyvult2/server/internal/game"
)

// The server's sticker list must be exactly the front end's catalog.
func TestStickerIDsMatchCatalog(t *testing.T) {
	src, err := os.ReadFile("../../../frontend/src/stickers/catalog.ts")
	if err != nil {
		t.Skip("front end not next to the server:", err)
	}
	block := regexp.MustCompile(`(?s)export const STICKERS = \{(.*?)\n\}`).FindSubmatch(src)
	if block == nil {
		t.Fatal("STICKERS not found in catalog.ts")
	}
	var front []string
	for _, m := range regexp.MustCompile(`(?m)^\s*'?([a-z0-9-]+)'?:\s*make\(`).FindAllSubmatch(block[1], -1) {
		front = append(front, string(m[1]))
	}
	var back []string
	for id := range stickerIDs {
		back = append(back, id)
	}
	slices.Sort(front)
	slices.Sort(back)
	if !slices.Equal(front, back) {
		t.Fatalf("catalog.ts has %v\nserver has    %v", front, back)
	}
}

type reaction struct {
	ID        string `json:"id"`
	RoomID    string `json:"roomId"`
	StickerID string `json:"stickerId"`
	From      struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Avatar string `json:"avatar"`
	} `json:"from"`
	Mine  bool   `json:"mine"`
	Error string `json:"error"`
}

func TestReactions(t *testing.T) {
	ts, _, srv := newServerFull(t)
	advance := fakeClock(srv)
	pip, bao := newClient(t, ts), newClient(t, ts)
	p := signUp(t, pip, "Pip", "pip@example.com")
	signUp(t, bao, "Bao", "bao@example.com")

	pipWS, baoWS := dial(t, ts, pip, "/ws/rooms/demo/reactions"), dial(t, ts, bao, "/ws/rooms/demo/reactions")
	anonWS := dial(t, ts, newClient(t, ts), "/ws/rooms/demo/reactions")
	otherRoom := dial(t, ts, bao, "/ws/rooms/calm/reactions")
	time.Sleep(50 * time.Millisecond)

	var e reaction
	if code := pip.do("POST", "/api/rooms/demo/reactions", map[string]string{"stickerId": "hello <b>"}, &e); code != 400 || e.Error != "Unknown sticker" {
		t.Fatalf("free text: %d %q", code, e.Error)
	}
	if code := pip.do("POST", "/api/rooms/nowhere/reactions", map[string]string{"stickerId": "soro"}, &e); code != 404 {
		t.Fatalf("unknown room: %d", code)
	}
	if code := newClient(t, ts).do("POST", "/api/rooms/demo/reactions", map[string]string{"stickerId": "soro"}, &e); code != 401 {
		t.Fatalf("signed out: %d", code)
	}

	var sent reaction
	if code := pip.do("POST", "/api/rooms/demo/reactions", map[string]string{"stickerId": "owl-wow"}, &sent); code != 200 {
		t.Fatalf("send: %d %s", code, sent.Error)
	}
	if !sent.Mine || sent.From.ID != p.ID || sent.From.Name != "Pip" || sent.From.Avatar != "avatars-cat" || sent.RoomID != "demo" {
		t.Fatalf("sent: %+v", sent)
	}
	var got reaction
	if !next(t, pipWS, &got) || got.ID != sent.ID || !got.Mine {
		t.Fatalf("sender's own socket: %+v", got)
	}
	if !next(t, baoWS, &got) || got.ID != sent.ID || got.Mine {
		t.Fatalf("other player: %+v", got)
	}
	if !next(t, anonWS, &got) || got.Mine {
		t.Fatalf("signed-out viewer: %+v", got)
	}
	if next(t, otherRoom, &got) {
		t.Fatalf("reaction leaked to another room: %+v", got)
	}

	// One per 3 s, five per 30 s.
	if code := pip.do("POST", "/api/rooms/demo/reactions", map[string]string{"stickerId": "soro"}, &e); code != 429 {
		t.Fatalf("within 3 s: %d", code)
	}
	for i := 0; i < 4; i++ {
		advance(3 * time.Second)
		if code := pip.do("POST", "/api/rooms/demo/reactions", map[string]string{"stickerId": "fam"}, &e); code != 200 {
			t.Fatalf("reaction %d: %d %s", i+2, code, e.Error)
		}
	}
	advance(3 * time.Second)
	if code := pip.do("POST", "/api/rooms/demo/reactions", map[string]string{"stickerId": "fam"}, &e); code != 429 {
		t.Fatalf("6th in 30 s: %d", code)
	}
	advance(30 * time.Second)
	if code := pip.do("POST", "/api/rooms/demo/reactions", map[string]string{"stickerId": "fam"}, &e); code != 200 {
		t.Fatalf("after the window: %d %s", code, e.Error)
	}
}

func TestAdminEndpointsNeedAdmin(t *testing.T) {
	ts, _ := newServer(t)
	pip := newClient(t, ts)
	signUp(t, pip, "Pip", "pip@example.com")
	for _, ep := range [][2]string{
		{"GET", "/api/admin/overview"}, {"GET", "/api/admin/players?q="}, {"POST", "/api/admin/players/x/points"},
		{"POST", "/api/admin/players/x/status"}, {"GET", "/api/admin/rooms"}, {"POST", "/api/admin/rooms/demo/paused"},
		{"GET", "/api/admin/investor-leads"}, {"POST", "/api/admin/tournaments"}, {"GET", "/api/admin/chat"},
		{"DELETE", "/api/admin/community/x"},
	} {
		if code := pip.do(ep[0], ep[1], map[string]any{}, nil); code != 403 {
			t.Errorf("%s %s as a player: %d", ep[0], ep[1], code)
		}
		if code := newClient(t, ts).do(ep[0], ep[1], map[string]any{}, nil); code != 401 {
			t.Errorf("%s %s signed out: %d", ep[0], ep[1], code)
		}
	}
}

type adminPlayer struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Email  string  `json:"email"`
	Points float64 `json:"points"`
	Rounds int     `json:"rounds"`
	Status string  `json:"status"`
}

func TestAdminPlayers(t *testing.T) {
	ts, _ := newServer(t)
	boss, mika, juno := newClient(t, ts), newClient(t, ts), newClient(t, ts)
	b := signUp(t, boss, "Boss", "boss@skyvult.test")
	m := signUp(t, mika, "Mika", "mika@example.com")
	signUp(t, juno, "Juno", "juno@juno.org")

	var ps []adminPlayer
	boss.do("GET", "/api/admin/players?q=", nil, &ps)
	if len(ps) != 3 {
		t.Fatalf("all players: %+v", ps)
	}
	boss.do("GET", "/api/admin/players?q=MIK", nil, &ps)
	if len(ps) != 1 || ps[0].ID != m.ID || ps[0].Email != "mika@example.com" || ps[0].Points != 100 || ps[0].Status != "active" {
		t.Fatalf("search by name: %+v", ps)
	}
	boss.do("GET", "/api/admin/players?q=juno.org", nil, &ps)
	if len(ps) != 1 || ps[0].Name != "Juno" {
		t.Fatalf("search by email: %+v", ps)
	}
	boss.do("GET", "/api/admin/players?q=%25", nil, &ps) // a literal %, not a wildcard
	if len(ps) != 0 {
		t.Fatalf("%% should match nothing: %+v", ps)
	}

	// Points.
	var e userResp
	pts := func(amount float64, reason string) int {
		return boss.do("POST", "/api/admin/players/"+m.ID+"/points", map[string]any{"amount": amount, "reason": reason}, &e)
	}
	if pts(0, "x") != 400 || pts(5, "  ") != 400 || pts(20000, "too much") != 400 || pts(-101, "more than they have") != 400 {
		t.Fatal("bad adjustments accepted")
	}
	if code := pts(12.5, "Round glitch refund"); code != 204 {
		t.Fatalf("adjust: %d %s", code, e.Error)
	}
	if code := boss.do("POST", "/api/admin/players/u_nobody/points", map[string]any{"amount": 5, "reason": "x"}, &e); code != 404 {
		t.Fatalf("unknown player: %d", code)
	}
	var wallet struct {
		Balance float64 `json:"balance"`
		Ledger  []struct {
			Kind, Label string
		} `json:"ledger"`
	}
	mika.do("GET", "/api/wallet", nil, &wallet)
	if wallet.Balance != 112.5 || wallet.Ledger[0].Kind != "admin" || wallet.Ledger[0].Label != "Adjusted by the team · Round glitch refund" {
		t.Fatalf("player's wallet: %+v", wallet)
	}

	// Status.
	status := func(c *client, id, st string) int {
		return c.do("POST", "/api/admin/players/"+id+"/status", map[string]string{"status": st}, &e)
	}
	if status(boss, b.ID, "suspended") != 400 || e.Error != "You can't suspend yourself" {
		t.Fatalf("self-suspend: %q", e.Error)
	}
	if status(boss, m.ID, "banned") != 400 {
		t.Fatal("unknown status accepted")
	}
	if code := status(boss, m.ID, "suspended"); code != 204 {
		t.Fatalf("suspend: %d", code)
	}
	if code := mika.do("GET", "/api/me", nil, nil); code != 401 {
		t.Fatalf("suspended player still signed in: %d", code)
	}
	if code := mika.do("POST", "/api/auth/signin", map[string]string{"email": "mika@example.com", "password": "hunter2hunter2"}, &e); code != 403 {
		t.Fatalf("suspended sign-in: %d", code)
	}
	var board []leaderEntry
	boss.do("GET", "/api/leaderboard?period=all", nil, &board)
	for _, r := range board {
		if r.UserID == m.ID {
			t.Fatal("suspended player on the leaderboard")
		}
	}
	if code := status(boss, m.ID, "active"); code != 204 {
		t.Fatalf("reactivate: %d", code)
	}
	if code := mika.do("POST", "/api/auth/signin", map[string]string{"email": "mika@example.com", "password": "hunter2hunter2"}, &e); code != 200 {
		t.Fatalf("sign-in after reactivation: %d", code)
	}
}

func TestAdminRoomsAndOverview(t *testing.T) {
	ts, eng := newServer(t)
	boss, pip := newClient(t, ts), newClient(t, ts)
	signUp(t, boss, "Boss", "boss@skyvult.test")
	signUp(t, pip, "Pip", "pip@example.com")
	var e userResp

	// Pip picks, then the room is paused mid-round: the round still settles, then it stops.
	sub, leave, _ := eng.Subscribe("storm", "")
	st := <-sub.C
	leave()
	if code := pip.do("POST", "/api/rooms/storm/rounds/"+st.RoundID+"/prediction", map[string]string{"pick": "up"}, &e); code != 204 {
		t.Fatalf("pick: %d %s", code, e.Error)
	}
	if code := boss.do("POST", "/api/admin/rooms/storm/paused", map[string]any{}, &e); code != 400 {
		t.Fatalf("missing paused: %d", code)
	}
	if code := boss.do("POST", "/api/admin/rooms/storm/paused", map[string]bool{"paused": true}, &e); code != 204 {
		t.Fatalf("pause: %d", code)
	}
	var rooms []struct {
		ID     string `json:"id"`
		Paused bool   `json:"paused"`
	}
	boss.do("GET", "/api/admin/rooms", nil, &rooms)
	if len(rooms) != 4 || rooms[2].ID != "storm" || !rooms[2].Paused {
		t.Fatalf("admin rooms: %+v", rooms)
	}
	pip.do("GET", "/api/rooms", nil, &rooms)
	if len(rooms) != 3 || slices.ContainsFunc(rooms, func(r struct {
		ID     string `json:"id"`
		Paused bool   `json:"paused"`
	}) bool {
		return r.ID == "storm"
	}) {
		t.Fatalf("paused room listed to players: %+v", rooms)
	}
	if code := pip.do("POST", "/api/rooms/storm/rounds/"+st.RoundID+"/prediction", map[string]string{"pick": "down"}, &e); code != 409 || e.Error != "This room is paused" {
		t.Fatalf("pick in paused room: %d %q", code, e.Error)
	}

	ctx := context.Background()
	lock := time.UnixMilli(st.PhaseEndsAt)
	eng.Step(ctx, lock)
	eng.Step(ctx, lock.Add(game.LockedFor))
	eng.Step(ctx, lock.Add(game.LockedFor+game.ShowFor+time.Minute))
	sub, leave, _ = eng.Subscribe("storm", "")
	paused := <-sub.C
	leave()
	if paused.RoundID != st.RoundID || paused.Phase != "settled" {
		t.Fatalf("paused room should hold on the settled round: %s %s", paused.RoundID, paused.Phase)
	}
	var hist []map[string]any
	pip.do("GET", "/api/history", nil, &hist)
	if len(hist) != 1 {
		t.Fatalf("the round in play should still settle: %+v", hist)
	}

	boss.do("POST", "/api/admin/rooms/storm/paused", map[string]bool{"paused": false}, &e)
	eng.Step(ctx, lock.Add(game.LockedFor+game.ShowFor+2*time.Minute))
	sub, leave, _ = eng.Subscribe("storm", "")
	resumed := <-sub.C
	leave()
	if resumed.Phase != "open" || resumed.RoundID == st.RoundID {
		t.Fatalf("resumed room: %+v", resumed.Phase)
	}

	// Overview.
	pip.do("POST", "/api/chat", map[string]string{"text": "hello team"}, nil)
	var o struct {
		Players             int     `json:"players"`
		SignupsToday        int     `json:"signupsToday"`
		RoundsToday         int     `json:"roundsToday"`
		PointsInCirculation float64 `json:"pointsInCirculation"`
		OpenThreads         int     `json:"openThreads"`
	}
	if code := boss.do("GET", "/api/admin/overview", nil, &o); code != 200 {
		t.Fatalf("overview: %d", code)
	}
	// 200, or 197.5 if Pip's lone pick lost (a stake lost with no winner to pay goes to no one).
	if o.Players != 2 || o.SignupsToday != 2 || o.RoundsToday != 1 || o.OpenThreads != 1 || (o.PointsInCirculation != 200 && o.PointsInCirculation != 197.5) {
		t.Fatalf("overview: %+v", o)
	}
}

func TestInvestorInterest(t *testing.T) {
	ts, _ := newServer(t)
	anon, boss := newClient(t, ts), newClient(t, ts)
	signUp(t, boss, "Boss", "boss@skyvult.test")
	var e userResp
	lead := map[string]string{"name": "Ada Investor", "email": "Ada@Fund.example", "firm": "Fund", "message": "We'd love to hear more about Skyvult."}

	for _, bad := range []map[string]string{
		{"name": "A", "email": "a@b.co", "message": "long enough message"},
		{"name": "Ada", "email": "nope", "message": "long enough message"},
		{"name": "Ada", "email": "a@b.co", "message": "short"},
	} {
		if code := anon.do("POST", "/api/investors/interest", bad, &e); code != 400 {
			t.Fatalf("%v accepted: %d", bad, code)
		}
	}
	if code := anon.do("POST", "/api/investors/interest", lead, &e); code != 204 {
		t.Fatalf("lead: %d %s", code, e.Error)
	}
	var leads []struct {
		Name, Email, Firm, Message string
	}
	boss.do("GET", "/api/admin/investor-leads", nil, &leads)
	if len(leads) != 1 || leads[0].Email != "ada@fund.example" || leads[0].Firm != "Fund" || !strings.HasPrefix(leads[0].Message, "We'd love") {
		t.Fatalf("leads: %+v", leads)
	}
	anon.do("POST", "/api/investors/interest", lead, &e)
	if code := anon.do("POST", "/api/investors/interest", lead, &e); code != 429 {
		t.Fatalf("same email a third time: %d", code)
	}
}
