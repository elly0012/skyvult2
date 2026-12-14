package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

type Room struct {
	ID               string
	Name             string
	ChartName        string
	Stake            int64
	RoundsPerSession int
	Volatility       float64
	Paused           bool
}

func (s *Store) Rooms(ctx context.Context) ([]Room, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, chart_name, stake, rounds_per_session, volatility, paused FROM rooms ORDER BY sort`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Room
	for rows.Next() {
		var r Room
		if err := rows.Scan(&r.ID, &r.Name, &r.ChartName, &r.Stake, &r.RoundsPerSession, &r.Volatility, &r.Paused); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// InsertPick records a pick; the stake (if any) must be debited in the same transaction.
func InsertPick(ctx context.Context, tx *sql.Tx, roundID, userID, roomID, pick string, stake, at int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO predictions (round_id, user_id, room_id, pick, stake, at) VALUES (?,?,?,?,?,?)`,
		roundID, userID, roomID, pick, stake, at)
	if err != nil && isUnique(err) {
		return ErrAlreadyPicked
	}
	return err
}

func SettlePick(ctx context.Context, tx *sql.Tx, roundID, userID string, delta int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE predictions SET delta = ?, settled = 1 WHERE round_id = ? AND user_id = ?`, delta, roundID, userID)
	return err
}

type SettledRound struct {
	ID         string
	RoomID     string
	RoundIndex int
	OpenValue  float64
	CloseValue float64
	Outcome    string
	Up, Down   int
	LockedAt   int64
	SettledAt  int64
}

func InsertRound(ctx context.Context, tx *sql.Tx, r SettledRound) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO rounds (id, room_id, round_index, open_value, close_value, outcome, up, down, locked_at, settled_at)
		VALUES (?,?,?,?,?,?,?,?,?,?)`, r.ID, r.RoomID, r.RoundIndex, r.OpenValue, r.CloseValue, r.Outcome, r.Up, r.Down, r.LockedAt, r.SettledAt)
	return err
}

// PlayedRounds counts a player's settled up/down picks (passes don't count toward the invite reward).
func PlayedRounds(ctx context.Context, tx *sql.Tx, userID string) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM predictions WHERE user_id = ? AND settled = 1 AND pick != 'pass'`, userID).Scan(&n)
	return n, err
}

// MarkReferralRewarded flips the flag once; reports whether this call did it.
func MarkReferralRewarded(ctx context.Context, tx *sql.Tx, userID string) (bool, error) {
	res, err := tx.ExecContext(ctx, `UPDATE users SET referral_rewarded = 1 WHERE id = ? AND referral_rewarded = 0`, userID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// RefundUnsettled returns the stakes of picks whose round never settled (the server stopped
// mid-round) and drops those picks. Returns the players whose balance changed.
func (s *Store) RefundUnsettled(ctx context.Context, now int64) ([]string, error) {
	var users []string
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT p.round_id, p.user_id, p.stake, r.name FROM predictions p JOIN rooms r ON r.id = p.room_id WHERE p.settled = 0`)
		if err != nil {
			return err
		}
		type open struct {
			round, user, room string
			stake             int64
		}
		var list []open
		for rows.Next() {
			var o open
			if err := rows.Scan(&o.round, &o.user, &o.stake, &o.room); err != nil {
				rows.Close()
				return err
			}
			list = append(list, o)
		}
		rows.Close()
		for _, o := range list {
			if o.stake > 0 {
				if _, err := Credit(ctx, tx, o.user, o.stake, "round", "Stake returned · "+o.room+" (round cancelled)", now); err != nil {
					return err
				}
				users = append(users, o.user)
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM predictions WHERE round_id = ? AND user_id = ?`, o.round, o.user); err != nil {
				return err
			}
		}
		return nil
	})
	return users, err
}

type HistoryRow struct {
	RoundID    string
	RoomName   string
	At         int64
	Pick       string
	Outcome    string
	OpenValue  float64
	CloseValue float64
	Delta      int64
}

func (s *Store) History(ctx context.Context, userID string, limit int) ([]HistoryRow, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT p.round_id, rm.name, r.settled_at, p.pick, r.outcome, r.open_value, r.close_value, p.delta
		FROM predictions p JOIN rounds r ON r.id = p.round_id JOIN rooms rm ON rm.id = p.room_id
		WHERE p.user_id = ? AND p.settled = 1 ORDER BY r.settled_at DESC LIMIT ?`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HistoryRow{}
	for rows.Next() {
		var h HistoryRow
		if err := rows.Scan(&h.RoundID, &h.RoomName, &h.At, &h.Pick, &h.Outcome, &h.OpenValue, &h.CloseValue, &h.Delta); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

type LogRow struct {
	SettledRound
	MyPick  string // "" when the caller sat out
	MyDelta int64
}

func (s *Store) RoundLog(ctx context.Context, roomID, userID string, limit int) ([]LogRow, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT r.id, r.room_id, r.round_index, r.open_value, r.close_value, r.outcome, r.up, r.down, r.locked_at, r.settled_at,
		COALESCE(p.pick, ''), COALESCE(p.delta, 0)
		FROM rounds r LEFT JOIN predictions p ON p.round_id = r.id AND p.user_id = ?
		WHERE r.room_id = ? ORDER BY r.settled_at DESC LIMIT ?`, userID, roomID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LogRow{}
	for rows.Next() {
		var l LogRow
		if err := rows.Scan(&l.ID, &l.RoomID, &l.RoundIndex, &l.OpenValue, &l.CloseValue, &l.Outcome, &l.Up, &l.Down, &l.LockedAt, &l.SettledAt, &l.MyPick, &l.MyDelta); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

type LedgerRow struct {
	ID      string
	At      int64
	Kind    string
	Label   string
	Amount  int64
	Balance int64
}

func (s *Store) Ledger(ctx context.Context, userID string, limit int) ([]LedgerRow, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, at, kind, label, amount, balance FROM ledger WHERE user_id = ? ORDER BY at DESC, rowid DESC LIMIT ?`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LedgerRow{}
	for rows.Next() {
		var l LedgerRow
		if err := rows.Scan(&l.ID, &l.At, &l.Kind, &l.Label, &l.Amount, &l.Balance); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

var ErrNotReady = errors.New("not ready")

// ClaimDaily credits the daily points if they're ready and sets the next time.
func (s *Store) ClaimDaily(ctx context.Context, userID string, amount, now, next int64) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE users SET daily_available_at = ? WHERE id = ? AND daily_available_at <= ?`, next, userID, now)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return ErrNotReady
		}
		_, err = Credit(ctx, tx, userID, amount, "daily", "Daily points", now)
		return err
	})
}

func isUnique(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "UNIQUE") || strings.Contains(err.Error(), "PRIMARY KEY"))
}
