package store

import (
	"context"
	"database/sql"
	"slices"
	"testing"
)

func TestMissionRotation(t *testing.T) {
	seen := map[string]bool{}
	for day := int64(20000); day < 20000+int64(len(missionPairs)); day++ {
		ms := MissionsFor(day)
		if len(ms) != 3 || ms[0].ID != "calls" || ms[1].ID == ms[2].ID {
			t.Fatalf("day %d: %+v", day, ms)
		}
		for _, m := range ms {
			seen[m.ID] = true
		}
	}
	if len(seen) != len(missionPool) {
		t.Fatalf("not every mission comes up: %v", seen)
	}
}

func TestProgressMissions(t *testing.T) {
	ctx := context.Background()
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.DB.ExecContext(ctx, `INSERT INTO users (id, name, email, pass_hash, referral_code, created_at) VALUES ('u', 'Ama', 'a@example.com', '', 'R1', 0)`); err != nil {
		t.Fatal(err)
	}
	progress := func(day int64, c CallInfo) []MissionDone {
		t.Helper()
		var done []MissionDone
		if err := st.Tx(ctx, func(tx *sql.Tx) (err error) {
			done, err = ProgressMissions(ctx, tx, "u", c, day*86_400_000+1000)
			return
		}); err != nil {
			t.Fatal(err)
		}
		return done
	}
	xp := func() int64 { u, _ := st.UserByID(ctx, "u"); return u.XP }

	// Day with "Make 10 calls", "Beat the crowd" and "Sit one out" (pair index 1).
	day := int64(20000)
	for day%int64(len(missionPairs)) != 1 {
		day++
	}
	if done := progress(day, CallInfo{Choice: "pass"}); len(done) != 1 || done[0].Title != "Sit one out" || xp() != MissionXP {
		t.Fatalf("pass: %+v xp %d", done, xp())
	}
	if done := progress(day, CallInfo{Choice: "pass"}); done != nil || xp() != MissionXP {
		t.Fatalf("a finished mission paid twice: %+v", done)
	}
	for i := range 9 {
		if done := progress(day, CallInfo{Choice: "up", Result: -1}); done != nil {
			t.Fatalf("call %d finished something: %+v", i+1, done)
		}
	}
	// The 10th call also beats the crowd: two missions at once, the full set, and its badge.
	done := progress(day, CallInfo{Choice: "down", Result: 1, Minority: true})
	if len(done) != 2 || done[1].Badge != FullSetBadge || xp() != 3*MissionXP {
		t.Fatalf("full set: %+v xp %d", done, xp())
	}
	got, err := st.MissionsToday(ctx, "u", day*86_400_000+5000)
	if err != nil || len(got) != 3 || !got[0].Done || got[0].Progress != 10 || !got[1].Done || !got[2].Done {
		t.Fatalf("today: %+v %v", got, err)
	}
	// The next day starts fresh.
	got, _ = st.MissionsToday(ctx, "u", (day+1)*86_400_000)
	if got[0].Progress != 0 || got[0].Done {
		t.Fatalf("next day: %+v", got[0])
	}
	u, _ := st.UserByID(ctx, "u")
	if !slices.Contains(u.Badges, FullSetBadge) || slices.Contains(u.Badges, MissionsBadge) {
		t.Fatalf("badges: %v", u.Badges)
	}
}
