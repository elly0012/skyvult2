package store

import (
	"context"
	"testing"
)

// A small world where every figure can be worked out by hand.
func TestInsights(t *testing.T) {
	ctx := context.Background()
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	const today = int64(20_000) // a Friday
	now := today*dayMs + 12*hourMs
	day := func(d int64) int64 { return d * dayMs }
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := st.DB.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	user := func(id string, joined int64, points int64) {
		exec(`INSERT INTO users (id, name, email, pass_hash, referral_code, created_at, points) VALUES (?, ?, ?, 'x', ?, ?, ?)`,
			id, "Player "+id, id+"@x.io", "code-"+id, day(joined)+hourMs, points)
	}
	visit := func(id string, from, to int64) { exec(`INSERT INTO visits VALUES (?, ?, ?)`, id, from, to) }
	score := func(id string, d int64, rounds, wins int, net int64) {
		exec(`INSERT INTO scores VALUES ('d', ?, ?, ?, ?, ?)`, d, id, net, rounds, wins)
	}

	// A joined 10 days ago: back the next day and a week later (5 picks that day, at 14:00).
	user("A", today-10, 0)
	visit("A", day(today-10)+hourMs, day(today-10)+hourMs+20*60_000)
	visit("A", day(today-9), day(today-9)+3*60_000)
	score("A", today-3, 5, 2, 60)
	exec(`INSERT INTO scores VALUES ('h', ?, 'A', 60, 5, 2), ('a', 0, 'A', 60, 5, 2)`, (today-3)*24+14)
	// B joined the same day and never came back.
	user("B", today-10, 10_000)
	visit("B", day(today-10)+2*hourMs, day(today-10)+2*hourMs+30_000)
	// C joined 50 days ago; a regular who has gone quiet (back on day 30, last seen 12 days ago).
	user("C", today-50, 10_000)
	for _, d := range []int64{today - 50, today - 20, today - 15, today - 12} {
		score("C", d, 1, 0, -60)
	}
	// D, an old player, has had the app open for 12 hours today.
	user("D", today-1000, 10_000)
	visit("D", day(today), now)

	// Two rounds in Demo two hours ago: A wins in the last second and plays again, B loses
	// and stops, C passes.
	lock := now - 2*hourMs
	exec(`INSERT INTO rounds VALUES ('r1', 'demo', 1, 100, 101, 'up', 1, 1, ?, ?), ('r2', 'demo', 2, 101, 100, 'down', 1, 0, ?, ?)`,
		lock, lock+12_000, lock+26_000, lock+38_000)
	exec(`INSERT INTO predictions VALUES ('r1', 'A', 'demo', 'up', 60, 60, ?, 1), ('r1', 'B', 'demo', 'down', 60, -60, ?, 1),
		('r1', 'C', 'demo', 'pass', 0, 0, ?, 1), ('r2', 'A', 'demo', 'up', 60, -60, ?, 1)`,
		lock-1000, lock-5000, lock-4000, lock+23_000)

	in, err := st.Insights(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if in.Active1 != 1 || in.Active7 != 2 || in.Active30 != 4 {
		t.Errorf("active today/7/30: %d %d %d, want 1 2 4", in.Active1, in.Active7, in.Active30)
	}
	if d := in.Daily[19]; d.Day != today-10 || d.Active != 2 || d.New != 2 || d.AppMillis != 20*60_000+30_000 {
		t.Errorf("day A and B joined: %+v", d)
	}
	if d := in.Daily[26]; d.Active != 1 || d.Rounds != 5 {
		t.Errorf("day A played: %+v", d)
	}
	// D1: A of A, B, C. D7: A. D30: only C is old enough, and came back that day.
	if in.D1.Of != 3 || in.D1.Rate != 1.0/3 || in.D7.Of != 3 || in.D7.Rate != 1.0/3 || in.D30.Of != 1 || in.D30.Rate != 1 {
		t.Errorf("D1 %+v D7 %+v D30 %+v", in.D1, in.D7, in.D30)
	}
	want := []int{2, 1, 1, 1, 0}
	for i, s := range in.Funnel {
		if s.Count != want[i] {
			t.Errorf("funnel %q: %d, want %d", s.Step, s.Count, want[i])
		}
	}
	if len(in.Cohorts) != 8 || in.Cohorts[0].WeekStart != monday(today) {
		t.Fatalf("cohorts: %+v", in.Cohorts)
	}
	for _, c := range in.Cohorts {
		if c.WeekStart <= today-10 && today-10 < c.WeekStart+7 {
			if c.Size != 2 || c.Weeks[0] != nil { // week 1 (days 7-13 after joining) isn't over
				t.Errorf("A and B's cohort: %+v", c)
			}
		}
	}
	if in.Hours[1][14] != 5 { // today-3 is a Tuesday
		t.Errorf("hours: %v", in.Hours)
	}
	p := in.Picks
	if p.Sample != 4 || p.Up != 2 || p.Down != 1 || p.Pass != 1 || p.LastSecond != 1.0/3 || p.DecisionSec != 7 || p.WinRate != 1.0/3 {
		t.Errorf("picks: %+v", p)
	}
	if p.AgainAfterWin != 1 || p.AgainAfterLoss != 0 || p.AgainAfterPass != 0 {
		t.Errorf("played again: %+v", p)
	}
	if v := in.Visits; v.Visits != 1 || v.Players != 1 || v.AvgMinutes != 720 || v.MedianVisitSec != 720*60 || v.Lengths[5] != 1 {
		t.Errorf("visits: %+v", v)
	}
	if in.OutOfPoints != 1 {
		t.Errorf("out of points: %d (A has 0 and played this week)", in.OutOfPoints)
	}
	if in.Rooms[0].RoomID != "demo" || in.Rooms[0].Rounds != 2 || in.Rooms[0].Picks != 3 {
		t.Errorf("rooms: %+v", in.Rooms)
	}
	if len(in.Slipping) != 1 || in.Slipping[0].ID != "C" || in.Slipping[0].ActiveDays != 3 || in.Slipping[0].LastActive != day(today-12) {
		t.Errorf("slipping: %+v", in.Slipping)
	}
	if len(in.LongPlay) != 1 || in.LongPlay[0].ID != "D" || in.LongPlay[0].Minutes != 720 {
		t.Errorf("long play: %+v", in.LongPlay)
	}

	a, err := st.PlayerActivity(ctx, "A", now)
	if err != nil {
		t.Fatal(err)
	}
	if a.ActiveDays != 3 || a.Visits != 2 || a.AvgVisitSec != 690 || a.Rounds != 5 || a.Wins != 2 || a.Up != 2 || a.LastSecond != 0.5 || a.FavouriteRoom == "" {
		t.Errorf("player A: %+v", a)
	}
	if a.LastActiveAt != lock+23_000 || a.Days[26].Rounds != 5 || a.Days[19].AppMillis != 20*60_000 {
		t.Errorf("player A's days: last %d, %+v", a.LastActiveAt, a.Days)
	}
	if _, err := st.PlayerActivity(ctx, "nobody", now); err != ErrNotFound {
		t.Errorf("unknown player: %v", err)
	}
}

func TestSaveVisitsExtends(t *testing.T) {
	ctx := context.Background()
	st, _ := Open(":memory:")
	defer st.Close()
	st.DB.Exec(`INSERT INTO users (id, name, email, pass_hash, referral_code, created_at) VALUES ('u', 'U', 'u@x.io', 'x', 'c', 0)`)
	for _, end := range []int64{2000, 5000, 4000} { // a late, shorter write never shortens it
		if err := st.SaveVisits(ctx, []Visit{{"u", 1000, end}}); err != nil {
			t.Fatal(err)
		}
	}
	var n, end int64
	st.DB.QueryRow(`SELECT COUNT(*), MAX(ended_at) FROM visits`).Scan(&n, &end)
	if n != 1 || end != 5000 {
		t.Fatalf("%d visits, ends %d", n, end)
	}
}
