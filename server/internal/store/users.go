package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

type User struct {
	ID               string
	Name             string
	Email            string
	PassHash         string
	Points           int64
	Role             string
	Badges           []string
	Avatar           string
	ReferralCode     string
	ReferredBy       string // "" when none
	ReferralRewarded bool
	Status           string
	Country          string
	DailyAvailableAt int64
	CreatedAt        int64
	GoogleSub        string // "" unless the player signs in with Google
	XP               int64
	Streak           int // right calls in a row now
	BestStreak       int
}

const userCols = `id, name, email, pass_hash, points, role, badges, avatar, referral_code,
  COALESCE(referred_by, ''), referral_rewarded, status, COALESCE(country, ''), daily_available_at, created_at,
  COALESCE(google_sub, ''), xp, streak, best_streak`

type scanner interface{ Scan(...any) error }

func scanUser(row scanner) (*User, error) {
	var u User
	var badges string
	err := row.Scan(&u.ID, &u.Name, &u.Email, &u.PassHash, &u.Points, &u.Role, &badges, &u.Avatar,
		&u.ReferralCode, &u.ReferredBy, &u.ReferralRewarded, &u.Status, &u.Country, &u.DailyAvailableAt, &u.CreatedAt, &u.GoogleSub,
		&u.XP, &u.Streak, &u.BestStreak)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(badges), &u.Badges); err != nil || u.Badges == nil {
		u.Badges = []string{}
	}
	return &u, nil
}

func (s *Store) UserByID(ctx context.Context, id string) (*User, error) {
	return scanUser(s.R.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
}

func (s *Store) UserByEmail(ctx context.Context, email string) (*User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE email = ?`, email))
}

func (s *Store) UserByReferralCode(ctx context.Context, code string) (*User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE referral_code = ?`, code))
}

// InsertUser adds a player with zero points; credit the welcome points in the same transaction.
func InsertUser(ctx context.Context, tx *sql.Tx, u *User) error {
	badges, _ := json.Marshal(u.Badges)
	_, err := tx.ExecContext(ctx, `INSERT INTO users (id, name, email, pass_hash, role, badges, avatar, referral_code, referred_by, created_at, google_sub)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		u.ID, u.Name, u.Email, u.PassHash, u.Role, string(badges), u.Avatar, u.ReferralCode, nullIfEmpty(u.ReferredBy), u.CreatedAt, nullIfEmpty(u.GoogleSub))
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return ErrDuplicate
	}
	return err
}

func nullIfEmpty(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func (s *Store) UserByGoogleSub(ctx context.Context, sub string) (*User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE google_sub = ?`, sub))
}

// LinkGoogle attaches a Google account to an existing player (whose email Google has verified).
func (s *Store) LinkGoogle(ctx context.Context, userID, sub string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE users SET google_sub = ? WHERE id = ? AND google_sub IS NULL`, sub, userID)
	return err
}

func (s *Store) SetName(ctx context.Context, id, name string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE users SET name = ? WHERE id = ?`, name, id)
	return err
}

func (s *Store) SetRole(ctx context.Context, id, role string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE users SET role = ? WHERE id = ?`, role, id)
	return err
}

// AddBadge adds a badge once; reports whether it was new.
func AddBadge(ctx context.Context, tx *sql.Tx, userID, badge string) (bool, error) {
	// One statement: this runs for every player at every settlement, nearly always a no-op.
	res, err := tx.ExecContext(ctx, `UPDATE users SET badges = json_insert(badges, '$[#]', ?)
		WHERE id = ? AND NOT EXISTS (SELECT 1 FROM json_each(users.badges) WHERE value = ?)`, badge, userID, badge)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ── Sessions ────────────────────────────────────────────────────────────
// The cookie holds a random token; only its SHA-256 is stored, so a leaked database can't sign anyone in.

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func (s *Store) CreateSession(ctx context.Context, userID string, now, expires int64) (string, error) {
	b := make([]byte, 32)
	rand.Read(b)
	token := hex.EncodeToString(b)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO sessions (token_hash, user_id, created_at, expires_at) VALUES (?,?,?,?)`,
		hashToken(token), userID, now, expires)
	return token, err
}

func (s *Store) UserBySession(ctx context.Context, token string, now int64) (*User, error) {
	return scanUser(s.R.QueryRowContext(ctx, `SELECT `+userCols+` FROM users
		WHERE id = (SELECT user_id FROM sessions WHERE token_hash = ? AND expires_at > ?)`, hashToken(token), now))
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

func (s *Store) DeleteExpiredSessions(ctx context.Context, now int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now)
	return err
}
