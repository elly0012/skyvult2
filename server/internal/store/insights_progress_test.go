package store

import (
	"context"
	"testing"
	"time"
)

func TestInsightsProgress(t *testing.T) {
	ctx := context.Background()
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC).UnixMilli() // a Wednesday
	today := now / dayMs
	week := LeagueWeek(now)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := st.DB.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	// a: level 1 (40 XP), at the daily cap today, 3-in-a-row badge, Bronze, in this week's league.
	// b: level 4 (451 XP), Silver, not in this week's league. c: never played.
	exec(`INSERT INTO users (id, name, email, pass_hash, referral_code, created_at, xp, xp_day, xp_today, badges, league_tier) VALUES
		('a', 'A', 'a@example.com', '', 'RA', 0, 40, ?, 1500, '["3 in a row"]', 0),
		('b', 'B', 'b@example.com', '', 'RB', 0, 451, ?, 100, '[]', 1),
		('c', 'C', 'c@example.com', '', 'RC', 0, 0, 0, 0, '[]', 0)`, today, today-1)
	ms := MissionsFor(today)
	// Today: a finished all three; b started the first (2 of 10).
	for _, m := range ms {
		exec(`INSERT INTO missions (user_id, day, mission, progress, done) VALUES ('a', ?, ?, ?, 1)`, today, m.ID, m.Goal)
	}
	exec(`INSERT INTO missions (user_id, day, mission, progress, done) VALUES ('b', ?, ?, 2, 0)`, today, ms[0].ID)
	exec(`INSERT INTO league_members (week, user_id, tier, grp, calls, right_calls, joined_at) VALUES (?, 'a', 0, 1, 5, 3, 0)`, week)
	exec(`INSERT INTO league_members (week, user_id, tier, grp, calls, right_calls, joined_at, final_rank, move) VALUES (?, 'b', 0, 1, 30, 20, 0, 1, 'up')`, week-1)

	in, err := st.Insights(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	p := in.Progress
	if p.Players != 2 || p.Levels[0].Players != 1 || p.Levels[2].Players != 1 || p.CappedToday != 1 {
		t.Fatalf("levels: players %d %+v capped %d", p.Players, p.Levels, p.CappedToday)
	}
	if p.StreakBadges[0].Label != "3 in a row" || p.StreakBadges[0].Players != 1 || p.StreakBadges[1].Players != 0 {
		t.Fatalf("streak badges: %+v", p.StreakBadges)
	}
	last := p.MissionDays[len(p.MissionDays)-1]
	if len(p.MissionDays) != 14 || last.Day != today || last.Any != 1 || last.All != 1 || p.FullSetDays != 1 {
		t.Fatalf("mission days: %+v full %d", last, p.FullSetDays)
	}
	for _, m := range p.Missions {
		if m.ID == ms[0].ID && (m.Tried != 2 || m.Done != 1 || m.Days != 14) {
			t.Fatalf("mission %s: %+v", m.ID, m)
		}
	}
	if p.Tiers[0].Players != 1 || p.Tiers[0].ThisWeek != 1 || p.Tiers[1].Players != 1 || p.Tiers[1].ThisWeek != 0 ||
		p.LeagueGroups != 1 || p.LastWeek != [3]int{1, 0, 0} {
		t.Fatalf("leagues: %+v groups %d last %v", p.Tiers, p.LeagueGroups, p.LastWeek)
	}

	pa, err := st.PlayerProgress(ctx, "a", now)
	if err != nil || pa.Level != 1 || pa.XPToday != 1500 || pa.Tier != "Bronze" || pa.LeagueRank != 1 || pa.LeagueN != 1 || pa.MissionsDone7 != 3 || pa.FullSetDays != 1 {
		t.Fatalf("player a: %+v %v", pa, err)
	}
	pb, err := st.PlayerProgress(ctx, "b", now)
	if err != nil || pb.Level != 4 || pb.XPToday != 0 || pb.Tier != "Silver" || pb.LeagueRank != 0 {
		t.Fatalf("player b: %+v %v", pb, err)
	}
}
