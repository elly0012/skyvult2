package store

import (
	"context"
	"database/sql"
	"slices"
	"testing"
)

func TestLevelCurve(t *testing.T) {
	for _, c := range []struct {
		xp         int64
		level      int
		into, need int64
	}{
		{0, 1, 0, 50},
		{49, 1, 49, 50},
		{50, 2, 0, 141},  // 50·2^1.5 = 141.4
		{191, 3, 0, 260}, // 50 + 141
		{450, 3, 259, 260},
		{451, 4, 0, 400},
	} {
		lv, into, need := Level(c.xp)
		if lv != c.level || into != c.into || need != c.need {
			t.Errorf("Level(%d) = %d, %d/%d; want %d, %d/%d", c.xp, lv, into, need, c.level, c.into, c.need)
		}
	}
}

func TestRecordCall(t *testing.T) {
	ctx := context.Background()
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.DB.ExecContext(ctx, `INSERT INTO users (id, name, email, pass_hash, referral_code, created_at) VALUES ('u', 'Ama', 'a@example.com', '', 'R1', 0)`); err != nil {
		t.Fatal(err)
	}
	const day = 86_400_000
	call := func(result int, at int64) Call {
		t.Helper()
		var c Call
		if err := st.Tx(ctx, func(tx *sql.Tx) (err error) { c, err = RecordCall(ctx, tx, "u", result, at); return }); err != nil {
			t.Fatal(err)
		}
		return c
	}

	// right, right, flat (no change), right → 3 in a row; a miss resets it.
	if c := call(1, day); c.XP != 15 || c.Streak != 1 {
		t.Fatalf("first win: %+v", c)
	}
	call(1, day)
	if c := call(0, day); c.XP != 10 || c.Streak != 2 {
		t.Fatalf("flat: %+v", c)
	}
	if c := call(1, day); c.Streak != 3 || !slices.Equal(c.NewBadges, []string{"3 in a row"}) || c.LevelUp != 2 {
		t.Fatalf("third win (55 XP, level 2): %+v", c)
	}
	if c := call(-1, day); c.XP != 10 || c.Streak != 0 {
		t.Fatalf("miss: %+v", c)
	}
	// A second 3-streak doesn't give the badge again.
	call(1, day)
	call(1, day)
	if c := call(1, day); len(c.NewBadges) != 0 {
		t.Fatalf("badge twice: %+v", c)
	}

	// The daily cap: XP stops at XPDailyCap for the day and starts again the next.
	for range 200 {
		call(-1, day)
	}
	u, _ := st.UserByID(ctx, "u")
	if u.XP != XPDailyCap || u.Streak != 0 || u.BestStreak != 3 {
		t.Fatalf("after the cap: xp %d streak %d best %d", u.XP, u.Streak, u.BestStreak)
	}
	if c := call(1, 2*day); c.XP != 15 {
		t.Fatalf("next day: %+v", c)
	}
	if !slices.Contains(u.Badges, "3 in a row") {
		t.Fatalf("badges: %v", u.Badges)
	}
}
