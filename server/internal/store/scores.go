package store

import (
	"context"
	"database/sql"
	"errors"
)

// Running scores, updated as rounds settle, so the leaderboard never re-adds every pick.
// period "h" = hourly buckets, "d" = daily, "a" = all time. The leaderboard reads the last 24
// hourly or 7 daily ones; admin Insights reads further back (see PruneScores).
const scoresSchema = `
CREATE TABLE IF NOT EXISTS scores (
  period TEXT NOT NULL,
  bucket INTEGER NOT NULL,
  user_id TEXT NOT NULL REFERENCES users(id),
  net INTEGER NOT NULL,
  rounds INTEGER NOT NULL,
  wins INTEGER NOT NULL,
  PRIMARY KEY (period, bucket, user_id)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS scores_user ON scores(user_id, period, bucket);
`

const (
	hourMs = 3_600_000
	dayMs  = 24 * hourMs
)

var ErrBadWindow = errors.New("unknown leaderboard window")

// scoreWindow maps a window to the buckets that cover it. Edges move in whole hours ("day")
// or days ("week"), which nobody notices on a leaderboard.
func scoreWindow(window string, now int64) (period string, from int64, err error) {
	switch window {
	case "day":
		return "h", now/hourMs - 23, nil
	case "week":
		return "d", now/dayMs - 6, nil
	case "all":
		return "a", 0, nil
	}
	return "", 0, ErrBadWindow
}

// AddScore records one settled pick (not a pass) in the running scores, inside the round's
// settlement transaction.
func AddScore(ctx context.Context, tx *sql.Tx, userID string, delta, at int64) error {
	win := 0
	if delta > 0 {
		win = 1
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO scores (period, bucket, user_id, net, rounds, wins) VALUES
		('h', ?, ?, ?, 1, ?), ('d', ?, ?, ?, 1, ?), ('a', 0, ?, ?, 1, ?)
		ON CONFLICT (period, bucket, user_id) DO UPDATE SET
		  net = net + excluded.net, rounds = rounds + 1, wins = wins + excluded.wins`,
		at/hourMs, userID, delta, win, at/dayMs, userID, delta, win, userID, delta, win)
	return err
}

// PruneScores drops buckets older than anything reads: hourly ones after 28 days (the
// Insights "when people play" grid), daily ones after 400 (activity and retention).
func (s *Store) PruneScores(ctx context.Context, now int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM scores WHERE (period = 'h' AND bucket < ?) OR (period = 'd' AND bucket < ?)`,
		now/hourMs-28*24, now/dayMs-400)
	return err
}

// backfillScores fills the score tables from existing picks, once, for databases made before
// they existed.
func (s *Store) backfillScores(ctx context.Context) error {
	var have, picks bool
	if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM scores),
		EXISTS (SELECT 1 FROM predictions WHERE settled = 1 AND pick != 'pass')`).Scan(&have, &picks); err != nil {
		return err
	}
	if have || !picks {
		return nil
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO scores (period, bucket, user_id, net, rounds, wins)
		SELECT 'h', at / ?, user_id, SUM(delta), COUNT(*), SUM(delta > 0) FROM predictions
		  WHERE settled = 1 AND pick != 'pass' GROUP BY 2, 3
		UNION ALL
		SELECT 'd', at / ?, user_id, SUM(delta), COUNT(*), SUM(delta > 0) FROM predictions
		  WHERE settled = 1 AND pick != 'pass' GROUP BY 2, 3
		UNION ALL
		SELECT 'a', 0, user_id, SUM(delta), COUNT(*), SUM(delta > 0) FROM predictions
		  WHERE settled = 1 AND pick != 'pass' GROUP BY 3`, hourMs, dayMs)
	return err
}
