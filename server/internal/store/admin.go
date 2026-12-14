package store

import (
	"context"
	"database/sql"
	"strings"
)

const adminSchema = `
CREATE TABLE IF NOT EXISTS investor_leads (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  email TEXT NOT NULL,
  firm TEXT,
  message TEXT NOT NULL,
  at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS users_created ON users(created_at);
CREATE INDEX IF NOT EXISTS users_referred ON users(referred_by);
`

type Overview struct {
	Players             int
	SignupsToday        int
	RoundsToday         int
	PointsInCirculation int64
	OpenThreads         int
	ReferralsThisWeek   int
	OpenReports         int
}

// Overview gathers the admin dashboard figures. dayAgo / weekAgo are epoch ms.
func (s *Store) Overview(ctx context.Context, dayAgo, weekAgo int64) (Overview, error) {
	var o Overview
	err := s.DB.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM users),
		(SELECT COUNT(*) FROM users WHERE created_at >= ?),
		(SELECT COUNT(*) FROM rounds WHERE settled_at >= ? AND up + down > 0),
		(SELECT COALESCE(SUM(points), 0) FROM users),
		(SELECT COUNT(*) FROM users WHERE referred_by IS NOT NULL AND created_at >= ?)`,
		dayAgo, dayAgo, weekAgo).Scan(&o.Players, &o.SignupsToday, &o.RoundsToday, &o.PointsInCirculation, &o.ReferralsThisWeek)
	if err != nil {
		return o, err
	}
	threads, err := s.Threads(ctx)
	if err != nil {
		return o, err
	}
	for _, t := range threads {
		if t.AwaitingReply {
			o.OpenThreads++
		}
	}
	o.OpenReports, err = s.OpenReports(ctx)
	return o, err
}

type AdminPlayer struct {
	ID       string
	Name     string
	Email    string
	Points   int64
	Rounds   int
	Status   string
	JoinedAt int64
}

// Players finds players by name or email (case-insensitive, contains), newest first.
func (s *Store) Players(ctx context.Context, q string, limit int) ([]AdminPlayer, error) {
	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(q)) + "%"
	rows, err := s.DB.QueryContext(ctx, `SELECT u.id, u.name, u.email, u.points,
		(SELECT COUNT(*) FROM predictions p WHERE p.user_id = u.id AND p.settled = 1 AND p.pick != 'pass'),
		u.status, u.created_at
		FROM users u WHERE lower(u.name) LIKE ? ESCAPE '\' OR u.email LIKE ? ESCAPE '\'
		ORDER BY u.created_at DESC LIMIT ?`, like, like, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminPlayer{}
	for rows.Next() {
		var p AdminPlayer
		if err := rows.Scan(&p.ID, &p.Name, &p.Email, &p.Points, &p.Rounds, &p.Status, &p.JoinedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// AdjustPoints credits (or debits) a player with a reason shown in their wallet.
func (s *Store) AdjustPoints(ctx context.Context, userID string, amount int64, reason string, now int64) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		_, err := Credit(ctx, tx, userID, amount, "admin", "Adjusted by the team · "+reason, now)
		return err
	})
}

// SetStatus changes a player's status; suspending also signs them out everywhere.
func (s *Store) SetStatus(ctx context.Context, userID, status string) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE users SET status = ? WHERE id = ?`, status, userID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return ErrNotFound
		}
		if status == "suspended" {
			_, err = tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
		}
		return err
	})
}

func (s *Store) SetRoomPaused(ctx context.Context, roomID string, paused bool) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE rooms SET paused = ? WHERE id = ?`, paused, roomID)
	return err
}

type InvestorLead struct {
	ID      string
	Name    string
	Email   string
	Firm    string
	Message string
	At      int64
}

func (s *Store) AddInvestorLead(ctx context.Context, l InvestorLead) error {
	var firm any
	if l.Firm != "" {
		firm = l.Firm
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO investor_leads (id, name, email, firm, message, at) VALUES (?,?,?,?,?,?)`,
		l.ID, l.Name, l.Email, firm, l.Message, l.At)
	return err
}

func (s *Store) InvestorLeads(ctx context.Context, limit int) ([]InvestorLead, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, email, COALESCE(firm, ''), message, at FROM investor_leads ORDER BY at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InvestorLead{}
	for rows.Next() {
		var l InvestorLead
		if err := rows.Scan(&l.ID, &l.Name, &l.Email, &l.Firm, &l.Message, &l.At); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
