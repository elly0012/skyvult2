package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
)

// Weekly leagues. A week runs Monday 00:00 GMT to the next Monday. A player joins this week's
// league with their first call of the week (so groups are made of people who are playing),
// in a group of up to LeagueSize at their tier.
//
// Ranking is by (right + LeaguePrior) ÷ (calls + 2·LeaguePrior): the win rate, pulled toward
// 50% until there are enough calls to trust it. Playing more doesn't win by itself; calling
// well does. Flat rounds don't count either way. Ties go to more calls, then to whoever joined first.
//
// At the end of the week the top of each group moves up a tier (with at least LeagueMinCalls
// calls) and the bottom moves down. Not playing a week changes nothing: no penalty for a break.
// Rewards are badges only, never points.
const (
	LeagueSize     = 30
	LeaguePrior    = 10
	LeagueMinCalls = 20
	weekMs         = 7 * 86_400_000
)

var LeagueTiers = []string{"Bronze", "Silver", "Gold", "Sky"}

// LeagueWeek is the week number for a time in ms (1970-01-01 was a Thursday, so weeks
// are shifted to start on Mondays).
func LeagueWeek(now int64) int64 { return (now/86_400_000 + 3) / 7 }

// LeagueWeekStart is when a week starts, in ms.
func LeagueWeekStart(week int64) int64 { return (week*7 - 3) * 86_400_000 }

// LeagueScore is the ranking score, 0–1.
func LeagueScore(right, calls int) float64 {
	return float64(right+LeaguePrior) / float64(calls+2*LeaguePrior)
}

// Moves: how many go up and down in a group of n (about the top and bottom sixth, 5 of 30).
func LeagueMoves(n int) (up, down int) { return (n + 5) / 6, n / 6 }

// LeagueCall counts a settled call toward this week's league, joining it on the first one.
// result: +1 right, -1 wrong, 0 flat (not counted).
func LeagueCall(ctx context.Context, tx *sql.Tx, userID string, result int, now int64) error {
	if result == 0 {
		return nil
	}
	week := LeagueWeek(now)
	res, err := tx.ExecContext(ctx, `UPDATE league_members SET calls = calls + 1, right_calls = right_calls + ? WHERE week = ? AND user_id = ?`,
		b2i(result > 0), week, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	var tier int
	if err := tx.QueryRowContext(ctx, `SELECT league_tier FROM users WHERE id = ?`, userID).Scan(&tier); err != nil {
		return fmt.Errorf("league tier %s: %w", userID, err)
	}
	// The newest group at this tier, if it has room; otherwise a new one.
	var grp, size int
	err = tx.QueryRowContext(ctx, `SELECT grp, COUNT(*) FROM league_members WHERE week = ? AND tier = ? GROUP BY grp ORDER BY grp DESC LIMIT 1`, week, tier).Scan(&grp, &size)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		grp = 1
	case err != nil:
		return err
	case size >= LeagueSize:
		grp++
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO league_members (week, user_id, tier, grp, calls, right_calls, joined_at) VALUES (?, ?, ?, ?, 1, ?, ?)`,
		week, userID, tier, grp, b2i(result > 0), now)
	return err
}

// LeagueRow is one player in a league group, ranked.
type LeagueRow struct {
	Rank   int
	UserID string
	Name   string
	Avatar string
	Calls  int
	Right  int
	Score  float64
	Zone   string // up | stay | down: where they'd go if the week ended now
	joined int64
}

// LeagueGroup is the group a player is in this week, ranked; nil if they haven't joined.
type LeagueGroup struct {
	Week int64
	Tier int
	Rows []LeagueRow
}

// LeagueFor returns the player's group for a week (nil if they're not in it).
func (s *Store) LeagueFor(ctx context.Context, userID string, week int64) (*LeagueGroup, error) {
	var tier, grp int
	err := s.R.QueryRowContext(ctx, `SELECT tier, grp FROM league_members WHERE week = ? AND user_id = ?`, week, userID).Scan(&tier, &grp)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.groupRows(ctx, s.R, week, tier, grp)
	if err != nil {
		return nil, err
	}
	return &LeagueGroup{Week: week, Tier: tier, Rows: rows}, nil
}

type querier interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
}

func (s *Store) groupRows(ctx context.Context, db querier, week int64, tier, grp int) ([]LeagueRow, error) {
	rs, err := db.QueryContext(ctx, `SELECT m.user_id, u.name, u.avatar, m.calls, m.right_calls, m.joined_at
		FROM league_members m JOIN users u ON u.id = m.user_id WHERE m.week = ? AND m.tier = ? AND m.grp = ?`, week, tier, grp)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var out []LeagueRow
	for rs.Next() {
		var r LeagueRow
		if err := rs.Scan(&r.UserID, &r.Name, &r.Avatar, &r.Calls, &r.Right, &r.joined); err != nil {
			return nil, err
		}
		r.Score = LeagueScore(r.Right, r.Calls)
		out = append(out, r)
	}
	if err := rs.Err(); err != nil {
		return nil, err
	}
	rankLeague(out, tier)
	return out, nil
}

// rankLeague sorts a group and marks who would move up or down.
func rankLeague(rows []LeagueRow, tier int) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if a.Calls != b.Calls {
			return a.Calls > b.Calls
		}
		return a.joined < b.joined
	})
	up, down := LeagueMoves(len(rows))
	for i := range rows {
		rows[i].Rank = i + 1
		rows[i].Zone = "stay"
		switch {
		case i < up && tier < len(LeagueTiers)-1 && rows[i].Calls >= LeagueMinCalls:
			rows[i].Zone = "up"
		case i >= len(rows)-down && tier > 0:
			rows[i].Zone = "down"
		}
	}
}

// LeagueResult is how a player's last finished week went.
type LeagueResult struct {
	Week int64
	Tier int // the tier they played in
	Rank int
	Size int
	Move string // up | stay | down
}

// CloseLeagueWeeks finishes every week that ended before `now`: players move up or down a
// tier, and earn badges for reaching a tier and for winning a group. Safe to run repeatedly.
func (s *Store) CloseLeagueWeeks(ctx context.Context, now int64) (closed int, err error) {
	current := LeagueWeek(now)
	weeks, err := s.openLeagueWeeks(ctx, current)
	if err != nil {
		return 0, err
	}
	for _, week := range weeks {
		err := s.Tx(ctx, func(tx *sql.Tx) error {
			groups, err := tx.QueryContext(ctx, `SELECT DISTINCT tier, grp FROM league_members WHERE week = ?`, week)
			if err != nil {
				return err
			}
			type key struct{ tier, grp int }
			var keys []key
			for groups.Next() {
				var k key
				if err := groups.Scan(&k.tier, &k.grp); err != nil {
					groups.Close()
					return err
				}
				keys = append(keys, k)
			}
			groups.Close()
			for _, k := range keys {
				rows, err := s.groupRows(ctx, tx, week, k.tier, k.grp)
				if err != nil {
					return err
				}
				for _, r := range rows {
					tier := k.tier
					switch r.Zone {
					case "up":
						tier++
					case "down":
						tier--
					}
					if _, err := tx.ExecContext(ctx, `UPDATE league_members SET final_rank = ?, move = ? WHERE week = ? AND user_id = ?`, r.Rank, r.Zone, week, r.UserID); err != nil {
						return err
					}
					if tier != k.tier {
						if _, err := tx.ExecContext(ctx, `UPDATE users SET league_tier = ? WHERE id = ?`, tier, r.UserID); err != nil {
							return err
						}
					}
					if r.Zone == "up" {
						if _, err := AddBadge(ctx, tx, r.UserID, LeagueTiers[tier]+" league"); err != nil {
							return err
						}
					}
					if r.Rank == 1 && r.Calls >= LeagueMinCalls && len(rows) > 1 {
						if _, err := AddBadge(ctx, tx, r.UserID, "League winner · "+LeagueTiers[k.tier]); err != nil {
							return err
						}
					}
				}
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO league_weeks (week, closed_at) VALUES (?, ?)`, week, now)
			return err
		})
		if err != nil {
			return closed, fmt.Errorf("close league week %d: %w", week, err)
		}
		closed++
	}
	return closed, nil
}

func (s *Store) openLeagueWeeks(ctx context.Context, current int64) ([]int64, error) {
	rs, err := s.DB.QueryContext(ctx, `SELECT DISTINCT week FROM league_members
		WHERE week < ? AND week NOT IN (SELECT week FROM league_weeks) ORDER BY week`, current)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	var weeks []int64
	for rs.Next() {
		var w int64
		if err := rs.Scan(&w); err != nil {
			return nil, err
		}
		weeks = append(weeks, w)
	}
	return weeks, rs.Err()
}

// LastLeagueResult is the player's most recent finished week, or nil.
func (s *Store) LastLeagueResult(ctx context.Context, userID string) (*LeagueResult, error) {
	var r LeagueResult
	err := s.R.QueryRowContext(ctx, `SELECT m.week, m.tier, m.final_rank, m.move,
		  (SELECT COUNT(*) FROM league_members o WHERE o.week = m.week AND o.tier = m.tier AND o.grp = m.grp)
		FROM league_members m WHERE m.user_id = ? AND m.final_rank IS NOT NULL ORDER BY m.week DESC LIMIT 1`, userID).
		Scan(&r.Week, &r.Tier, &r.Rank, &r.Move, &r.Size)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &r, err
}

// LeagueTier is the player's current tier.
func (s *Store) LeagueTier(ctx context.Context, userID string) (int, error) {
	var t int
	err := s.R.QueryRowContext(ctx, `SELECT league_tier FROM users WHERE id = ?`, userID).Scan(&t)
	return t, err
}

const leaguesSchema = `
CREATE TABLE IF NOT EXISTS league_members (
  week INTEGER NOT NULL,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  tier INTEGER NOT NULL,
  grp INTEGER NOT NULL,
  calls INTEGER NOT NULL DEFAULT 0,
  right_calls INTEGER NOT NULL DEFAULT 0,
  joined_at INTEGER NOT NULL,
  final_rank INTEGER,
  move TEXT,
  PRIMARY KEY (week, user_id)
);
CREATE INDEX IF NOT EXISTS league_group ON league_members(week, tier, grp);
CREATE INDEX IF NOT EXISTS league_user ON league_members(user_id, week);
CREATE TABLE IF NOT EXISTS league_weeks (
  week INTEGER PRIMARY KEY,
  closed_at INTEGER NOT NULL
);`
