package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"testing"
	"time"
)

func TestLeagueWeeksStartOnMonday(t *testing.T) {
	mon := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC).UnixMilli() // a Monday
	w := LeagueWeek(mon)
	if LeagueWeekStart(w) != mon || LeagueWeek(mon-1) != w-1 || LeagueWeek(mon+weekMs-1) != w {
		t.Fatalf("week %d starts %d, want %d", w, LeagueWeekStart(w), mon)
	}
}

func TestLeagueScoreAndMoves(t *testing.T) {
	// Volume alone doesn't win: 12/20 right beats 55/100 right.
	if !(LeagueScore(12, 20) > LeagueScore(55, 100)) {
		t.Fatal("score rewards volume")
	}
	// But 3/3 doesn't beat a solid 70/100 either.
	if !(LeagueScore(70, 100) > LeagueScore(3, 3)) {
		t.Fatal("score trusts tiny samples")
	}
	for _, c := range []struct{ n, up, down int }{{1, 1, 0}, {3, 1, 0}, {6, 1, 1}, {12, 2, 2}, {30, 5, 5}} {
		if up, down := LeagueMoves(c.n); up != c.up || down != c.down {
			t.Errorf("LeagueMoves(%d) = %d, %d; want %d, %d", c.n, up, down, c.up, c.down)
		}
	}
}

func TestLeagueGroupsAndWeekEnd(t *testing.T) {
	ctx := context.Background()
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	monday := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC).UnixMilli()
	user := func(i, tier int) string {
		id := fmt.Sprintf("u%02d", i)
		if _, err := st.DB.ExecContext(ctx, `INSERT INTO users (id, name, email, pass_hash, referral_code, created_at, league_tier) VALUES (?, ?, ?, '', ?, 0, ?)`,
			id, "P"+id, id+"@example.com", "R"+id, tier); err != nil {
			t.Fatal(err)
		}
		return id
	}
	call := func(id string, result int, at int64) {
		t.Helper()
		if err := st.Tx(ctx, func(tx *sql.Tx) error { return LeagueCall(ctx, tx, id, result, at) }); err != nil {
			t.Fatal(err)
		}
	}

	// 31 Silver players join: a full group of 30 and a second group.
	var ids []string
	for i := range 31 {
		ids = append(ids, user(i, 1))
	}
	idle := user(99, 1) // plays nothing this week
	for i, id := range ids {
		// Player i gets 30 calls with 30-i right (player 0 is best); flats don't count.
		for c := range 30 {
			r := -1
			if c < 30-i {
				r = 1
			}
			call(id, r, monday+int64(i*1000+c))
		}
		call(id, 0, monday)
	}
	g, err := st.LeagueFor(ctx, ids[0], LeagueWeek(monday))
	if err != nil || g == nil || len(g.Rows) != 30 || g.Tier != 1 || g.Rows[0].UserID != ids[0] || g.Rows[0].Calls != 30 {
		t.Fatalf("group: %+v %v", g, err)
	}
	if g.Rows[0].Zone != "up" || g.Rows[4].Zone != "up" || g.Rows[5].Zone != "stay" || g.Rows[25].Zone != "down" {
		t.Fatalf("zones: %s %s %s %s", g.Rows[0].Zone, g.Rows[4].Zone, g.Rows[5].Zone, g.Rows[25].Zone)
	}
	if g2, _ := st.LeagueFor(ctx, ids[30], LeagueWeek(monday)); g2 == nil || len(g2.Rows) != 1 {
		t.Fatalf("second group: %+v", g2)
	}
	if g3, _ := st.LeagueFor(ctx, idle, LeagueWeek(monday)); g3 != nil {
		t.Fatal("idle player is in a group")
	}

	// Mid-week nothing closes; after Monday it does, once.
	if n, err := st.CloseLeagueWeeks(ctx, monday+86_400_000); n != 0 || err != nil {
		t.Fatalf("closed early: %d %v", n, err)
	}
	next := LeagueWeekStart(LeagueWeek(monday)+1) + 60_000
	if n, err := st.CloseLeagueWeeks(ctx, next); n != 1 || err != nil {
		t.Fatalf("close: %d %v", n, err)
	}
	if n, _ := st.CloseLeagueWeeks(ctx, next); n != 0 {
		t.Fatal("closed twice")
	}
	tier := func(id string) int {
		t.Helper()
		n, err := st.LeagueTier(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if tier(ids[0]) != 2 || tier(ids[4]) != 2 || tier(ids[5]) != 1 || tier(ids[29]) != 0 || tier(idle) != 1 {
		t.Fatalf("tiers: %d %d %d %d idle %d", tier(ids[0]), tier(ids[4]), tier(ids[5]), tier(ids[29]), tier(idle))
	}
	// The lone player in group 2 had 30 calls: top of a group of 1, so up, but no winner badge alone.
	if tier(ids[30]) != 2 {
		t.Fatalf("group 2 winner tier %d", tier(ids[30]))
	}
	u0, _ := st.UserByID(ctx, ids[0])
	u30, _ := st.UserByID(ctx, ids[30])
	if !slices.Contains(u0.Badges, "Gold league") || !slices.Contains(u0.Badges, "League winner · Silver") || slices.Contains(u30.Badges, "League winner · Silver") {
		t.Fatalf("badges: %v / %v", u0.Badges, u30.Badges)
	}
	res, err := st.LastLeagueResult(ctx, ids[29])
	if err != nil || res == nil || res.Rank != 30 || res.Size != 30 || res.Move != "down" || res.Tier != 1 {
		t.Fatalf("last result: %+v %v", res, err)
	}
}

func TestLeaguePromotionNeedsEnoughCalls(t *testing.T) {
	rows := []LeagueRow{{UserID: "a", Calls: 5, Right: 5, Score: LeagueScore(5, 5)}, {UserID: "b", Calls: 25, Right: 13, Score: LeagueScore(13, 25)}}
	rankLeague(rows, 0)
	if rows[0].UserID != "a" || rows[0].Zone != "stay" {
		t.Fatalf("a: %+v", rows[0])
	}
}
