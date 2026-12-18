package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestBackupIsAWorkingCopy(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.DB.ExecContext(ctx, `INSERT INTO investor_leads (id, name, email, message, at) VALUES ('l1', 'Ama', 'ama@example.com', 'hi', 1)`); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "copy.db")
	if err := st.Backup(ctx, dest); err != nil {
		t.Fatal(err)
	}
	if err := st.Backup(ctx, dest); err == nil {
		t.Fatal("overwrote an existing backup")
	}
	cp, err := Open(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer cp.Close()
	var name string
	if err := cp.DB.QueryRowContext(ctx, `SELECT name FROM investor_leads WHERE id = 'l1'`).Scan(&name); err != nil || name != "Ama" {
		t.Fatalf("copy is missing data: %q %v", name, err)
	}
}

func TestScoresWindowsBackfillAndReaders(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "s.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := int64(1_800_000_000_000)
	for _, id := range []string{"ama", "kofi"} {
		if _, err := st.DB.ExecContext(ctx, `INSERT INTO users (id, name, email, pass_hash, role, badges, avatar, referral_code, created_at)
			VALUES (?, ?, ?, 'x', 'player', '[]', 'a', ?, 0)`, id, id, id+"@x.io", id); err != nil {
			t.Fatal(err)
		}
	}
	// Picks from before the score tables existed: settled, one a pass (never counted).
	for i, p := range []struct {
		user, pick string
		delta, ago int64
	}{
		{"ama", "up", 50, 2 * hourMs}, {"ama", "down", -60, 3 * dayMs}, {"kofi", "up", 40, hourMs},
		{"kofi", "pass", 0, hourMs}, {"kofi", "down", 30, 10 * dayMs},
	} {
		if _, err := st.DB.ExecContext(ctx, `INSERT INTO predictions (round_id, user_id, room_id, pick, stake, delta, at, settled)
			VALUES (?, ?, 'demo', ?, 60, ?, ?, 1)`, "r"+string(rune('a'+i)), p.user, p.pick, p.delta, now-p.ago); err != nil {
			t.Fatal(err)
		}
	}
	st.DB.ExecContext(ctx, `DELETE FROM scores`)
	st.Close()

	st, err = Open(path) // upgrade: fills scores from the picks above
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	board := func(w string) map[string]Score {
		rows, err := st.Leaderboard(ctx, w, now)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]Score{}
		for _, r := range rows {
			m[r.UserID] = r
		}
		return m
	}
	if d := board("day"); d["ama"].Net != 50 || d["kofi"].Net != 40 || d["kofi"].Rounds != 1 {
		t.Fatalf("day: %+v", d)
	}
	if w := board("week"); w["ama"].Net != -10 || w["ama"].Rounds != 2 || w["kofi"].Net != 40 {
		t.Fatalf("week: %+v", w)
	}
	if a := board("all"); a["kofi"].Net != 70 || a["kofi"].Rounds != 2 || a["kofi"].Wins != 2 {
		t.Fatalf("all: %+v", a)
	}

	// New results go in at settlement, and the read connections see them at once.
	tx, _ := st.DB.BeginTx(ctx, nil)
	if err := AddScore(ctx, tx, "ama", 100, now); err != nil {
		t.Fatal(err)
	}
	tx.Commit()
	if st.R == st.DB {
		t.Fatal("a file database should have its own read connections")
	}
	if me, _ := st.PlayerScore(ctx, "ama", "day", now); me.Net != 150 || me.Rounds != 2 || me.Wins != 2 {
		t.Fatalf("after a settle: %+v", me)
	}
	if _, err := st.R.ExecContext(ctx, `DELETE FROM scores`); err == nil {
		t.Fatal("read connections must be read-only")
	}

	// Pruning keeps what the windows and Insights need (hourly 28 days, daily 400), and all-time totals.
	if err := st.PruneScores(ctx, now+30*dayMs); err != nil {
		t.Fatal(err)
	}
	var hourly, daily int
	st.DB.QueryRowContext(ctx, `SELECT COUNT(*) FILTER (WHERE period = 'h'), COUNT(*) FILTER (WHERE period = 'd') FROM scores`).Scan(&hourly, &daily)
	if hourly != 0 || daily == 0 {
		t.Fatalf("after 30 days: %d hourly, %d daily buckets", hourly, daily)
	}
	if err := st.PruneScores(ctx, now+401*dayMs); err != nil {
		t.Fatal(err)
	}
	if a := board("all"); a["ama"].Net != 90 {
		t.Fatalf("all-time after pruning: %+v", a)
	}
	var left int
	st.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM scores WHERE period != 'a'`).Scan(&left)
	if left != 0 {
		t.Fatalf("%d old buckets left", left)
	}
}
