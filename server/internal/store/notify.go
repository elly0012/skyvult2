package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
)

const notifySchema = `
CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS notify_prefs (
  user_id TEXT PRIMARY KEY REFERENCES users(id),
  topics TEXT NOT NULL,                 -- {"team":{"email":true,"sms":false},…}
  phone TEXT,                           -- confirmed, E.164
  phone_pending TEXT,
  code_hash TEXT,                       -- HMAC of the pending code, never the code
  code_expires INTEGER NOT NULL DEFAULT 0,
  code_tries INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS phone_sends (
  user_id TEXT NOT NULL,
  phone TEXT NOT NULL,
  ip TEXT NOT NULL,
  at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS phone_sends_at ON phone_sends(at);
CREATE TABLE IF NOT EXISTS notify_queue (
  id TEXT PRIMARY KEY,
  event_key TEXT NOT NULL UNIQUE,       -- (template, user, event, channel): retries never double-send
  user_id TEXT NOT NULL REFERENCES users(id),
  channel TEXT NOT NULL,
  template TEXT NOT NULL,
  data TEXT NOT NULL,                   -- template data; never codes or reset links (those are sent directly)
  not_before INTEGER NOT NULL,          -- quiet hours / retry backoff
  attempts INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  done_at INTEGER                       -- kept for a while so the event key can't be queued again
);
CREATE INDEX IF NOT EXISTS notify_queue_due ON notify_queue(not_before) WHERE done_at IS NULL;
CREATE TABLE IF NOT EXISTS outbox (
  id TEXT PRIMARY KEY,
  at INTEGER NOT NULL,
  channel TEXT NOT NULL,
  template TEXT NOT NULL,
  user_id TEXT,
  to_masked TEXT NOT NULL,
  subject TEXT,
  text TEXT NOT NULL,                   -- codes and links blanked
  status TEXT NOT NULL,                 -- sent | skipped | failed
  reason TEXT,
  provider_id TEXT
);
CREATE INDEX IF NOT EXISTS outbox_at ON outbox(at DESC);
CREATE TABLE IF NOT EXISTS email_suppressed (email TEXT PRIMARY KEY, reason TEXT NOT NULL, at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS webhook_events (event_id TEXT PRIMARY KEY, at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS password_resets (
  token_hash TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id),
  expires_at INTEGER NOT NULL,
  used_at INTEGER
);
`

// Secret returns the server's signing secret (unsubscribe links, phone-code hashes), creating it
// on first use. Set SKYVULT_SECRET to manage it yourself instead.
func (s *Store) Secret(ctx context.Context) (string, error) {
	var v string
	err := s.DB.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'secret'`).Scan(&v)
	if err == nil {
		return v, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	b := make([]byte, 32)
	rand.Read(b)
	v = hex.EncodeToString(b)
	if _, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO settings (key, value) VALUES ('secret', ?)`, v); err != nil {
		return "", err
	}
	return s.Secret(ctx)
}

// ── Preferences & phone ──────────────────────────────────────────────────

type Channels struct {
	Email bool `json:"email"`
	SMS   bool `json:"sms"`
}

type Prefs struct {
	Topics       map[string]Channels
	Phone        string
	PhonePending string
	CodeHash     string
	CodeExpires  int64
	CodeTries    int
}

// DefaultTopics: email on for things players asked for; SMS and news are opt-in.
func DefaultTopics() map[string]Channels {
	return map[string]Channels{
		"team": {Email: true}, "tournaments": {Email: true}, "daily": {}, "invites": {Email: true}, "news": {},
	}
}

func (s *Store) Prefs(ctx context.Context, userID string) (*Prefs, error) {
	p := &Prefs{Topics: DefaultTopics()}
	var topics string
	var phone, pending, hash sql.NullString
	err := s.DB.QueryRowContext(ctx, `SELECT topics, phone, phone_pending, code_hash, code_expires, code_tries FROM notify_prefs WHERE user_id = ?`, userID).
		Scan(&topics, &phone, &pending, &hash, &p.CodeExpires, &p.CodeTries)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	var saved map[string]Channels
	json.Unmarshal([]byte(topics), &saved)
	for k, v := range saved {
		if _, ok := p.Topics[k]; ok {
			p.Topics[k] = v
		}
	}
	p.Phone, p.PhonePending, p.CodeHash = phone.String, pending.String, hash.String
	return p, nil
}

func (s *Store) SavePrefs(ctx context.Context, userID string, p *Prefs) error {
	topics, _ := json.Marshal(p.Topics)
	null := func(v string) any {
		if v == "" {
			return nil
		}
		return v
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO notify_prefs (user_id, topics, phone, phone_pending, code_hash, code_expires, code_tries)
		VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(user_id) DO UPDATE SET topics = excluded.topics, phone = excluded.phone, phone_pending = excluded.phone_pending,
		  code_hash = excluded.code_hash, code_expires = excluded.code_expires, code_tries = excluded.code_tries`,
		userID, string(topics), null(p.Phone), null(p.PhonePending), null(p.CodeHash), p.CodeExpires, p.CodeTries)
	return err
}

type PhoneSendCounts struct {
	UserLast, PhoneLast             int64 // epoch ms of the last code to this account / this number (0: none)
	UserDay, PhoneDay, IPDay, CCDay int   // codes sent in the last 24 h
}

func (s *Store) PhoneSendCounts(ctx context.Context, userID, phone, ip, ccPrefix string, dayAgo int64) (PhoneSendCounts, error) {
	var c PhoneSendCounts
	err := s.DB.QueryRowContext(ctx, `SELECT
		COALESCE((SELECT MAX(at) FROM phone_sends WHERE user_id = ?), 0),
		COALESCE((SELECT MAX(at) FROM phone_sends WHERE phone = ?), 0),
		(SELECT COUNT(*) FROM phone_sends WHERE user_id = ? AND at >= ?),
		(SELECT COUNT(*) FROM phone_sends WHERE phone = ? AND at >= ?),
		(SELECT COUNT(*) FROM phone_sends WHERE ip = ? AND at >= ?),
		(SELECT COUNT(*) FROM phone_sends WHERE phone LIKE ? AND at >= ?)`,
		userID, phone, userID, dayAgo, phone, dayAgo, ip, dayAgo, ccPrefix+"%", dayAgo).
		Scan(&c.UserLast, &c.PhoneLast, &c.UserDay, &c.PhoneDay, &c.IPDay, &c.CCDay)
	return c, err
}

func (s *Store) RecordPhoneSend(ctx context.Context, userID, phone, ip string, at int64) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO phone_sends (user_id, phone, ip, at) VALUES (?,?,?,?)`, userID, phone, ip, at)
	return err
}

// ── Queue ────────────────────────────────────────────────────────────────

type Job struct {
	ID        string
	EventKey  string
	UserID    string
	Channel   string
	Template  string
	Data      []byte
	NotBefore int64
	Attempts  int
}

// Enqueue adds a job unless one with the same event key exists; reports whether it was added.
func (s *Store) Enqueue(ctx context.Context, j Job, now int64) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO notify_queue (id, event_key, user_id, channel, template, data, not_before, created_at)
		VALUES (?,?,?,?,?,?,?,?)`, NewID("j"), j.EventKey, j.UserID, j.Channel, j.Template, string(j.Data), j.NotBefore, now)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

func (s *Store) DueJobs(ctx context.Context, now int64, limit int) ([]Job, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, event_key, user_id, channel, template, data, not_before, attempts
		FROM notify_queue WHERE done_at IS NULL AND not_before <= ? ORDER BY not_before LIMIT ?`, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Job
	for rows.Next() {
		var j Job
		var data string
		if err := rows.Scan(&j.ID, &j.EventKey, &j.UserID, &j.Channel, &j.Template, &data, &j.NotBefore, &j.Attempts); err != nil {
			return nil, err
		}
		j.Data = []byte(data)
		out = append(out, j)
	}
	return out, rows.Err()
}

// FinishJob marks a job done (sent, skipped or given up). The row stays, so the same
// event can't be queued again; PruneJobs clears old ones.
func (s *Store) FinishJob(ctx context.Context, id string, now int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE notify_queue SET done_at = ? WHERE id = ?`, now, id)
	return err
}

func (s *Store) PruneJobs(ctx context.Context, before int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM notify_queue WHERE done_at IS NOT NULL AND done_at < ?`, before)
	return err
}

func (s *Store) RetryJob(ctx context.Context, id string, notBefore int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE notify_queue SET attempts = attempts + 1, not_before = ? WHERE id = ?`, notBefore, id)
	return err
}

// ── Outbox (what was sent, masked) ───────────────────────────────────────

type OutboxItem struct {
	ID         string
	At         int64
	Channel    string
	Template   string
	UserID     string
	To         string // masked
	Subject    string
	Text       string // codes and links blanked
	Status     string
	Reason     string
	ProviderID string
}

func (s *Store) AddOutbox(ctx context.Context, o *OutboxItem) error {
	if o.ID == "" {
		o.ID = NewID("n")
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO outbox (id, at, channel, template, user_id, to_masked, subject, text, status, reason, provider_id)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`, o.ID, o.At, o.Channel, o.Template, o.UserID, o.To, o.Subject, o.Text, o.Status, o.Reason, o.ProviderID)
	return err
}

func (s *Store) Outbox(ctx context.Context, limit int) ([]OutboxItem, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, at, channel, template, COALESCE(user_id, ''), to_masked, COALESCE(subject, ''), text, status, COALESCE(reason, ''), COALESCE(provider_id, '')
		FROM outbox ORDER BY at DESC, rowid DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OutboxItem{}
	for rows.Next() {
		var o OutboxItem
		if err := rows.Scan(&o.ID, &o.At, &o.Channel, &o.Template, &o.UserID, &o.To, &o.Subject, &o.Text, &o.Status, &o.Reason, &o.ProviderID); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// ── Bounces, complaints, webhooks ────────────────────────────────────────

func (s *Store) Suppress(ctx context.Context, email, reason string, now int64) error {
	_, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO email_suppressed (email, reason, at) VALUES (?,?,?)`, email, reason, now)
	return err
}

func (s *Store) Suppressed(ctx context.Context, email string) (bool, error) {
	var one int
	err := s.DB.QueryRowContext(ctx, `SELECT 1 FROM email_suppressed WHERE email = ?`, email).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// FirstSeen records a webhook event id; false if it was already handled.
func (s *Store) FirstSeen(ctx context.Context, eventID string, now int64) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO webhook_events (event_id, at) VALUES (?,?)`, eventID, now)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// ── Password resets: single use, short-lived, only the token's hash is stored ──

func (s *Store) CreateReset(ctx context.Context, userID string, expires int64) (string, error) {
	b := make([]byte, 32)
	rand.Read(b)
	token := hex.EncodeToString(b)
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		// A new link replaces any older unused one.
		if _, err := tx.ExecContext(ctx, `DELETE FROM password_resets WHERE user_id = ? AND used_at IS NULL`, userID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO password_resets (token_hash, user_id, expires_at) VALUES (?,?,?)`, hashToken(token), userID, expires)
		return err
	})
	return token, err
}

// UseReset sets a new password if the token is valid, unused and unexpired, and signs the
// player out everywhere. Returns ErrNotFound for a bad, used or expired token.
func (s *Store) UseReset(ctx context.Context, token, passHash string, now int64) (string, error) {
	var userID string
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `UPDATE password_resets SET used_at = ? WHERE token_hash = ? AND used_at IS NULL AND expires_at > ? RETURNING user_id`,
			now, hashToken(token), now).Scan(&userID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET pass_hash = ? WHERE id = ?`, passHash, userID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
		return err
	})
	return userID, err
}

// ── Who to tell ──────────────────────────────────────────────────────────

type Recipient struct {
	UserID string
	Name   string
	Email  string
}

// ActivePlayers lists every active player (announcements filter by prefs per player).
func (s *Store) ActivePlayers(ctx context.Context) ([]Recipient, error) {
	return s.recipients(ctx, `SELECT id, name, email FROM users WHERE status = 'active'`)
}

// DailyReady lists active players whose daily points became claimable in (since, now].
func (s *Store) DailyReady(ctx context.Context, since, now int64) ([]Recipient, error) {
	return s.recipients(ctx, `SELECT id, name, email FROM users WHERE status = 'active' AND daily_available_at > ? AND daily_available_at <= ?`, since, now)
}

// TournamentPlayers lists the active players who joined a tournament.
func (s *Store) TournamentPlayers(ctx context.Context, tournamentID string) ([]Recipient, error) {
	return s.recipients(ctx, `SELECT u.id, u.name, u.email FROM tournament_players tp JOIN users u ON u.id = tp.user_id
		WHERE tp.tournament_id = ? AND u.status = 'active'`, tournamentID)
}

// StartingSoon lists tournaments that start in (from, to].
func (s *Store) StartingSoon(ctx context.Context, from, to int64) ([]*Tournament, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+tournamentCols+` FROM tournaments t WHERE t.starts_at > ? AND t.starts_at <= ?`, "", from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Tournament
	for rows.Next() {
		t, err := scanTournament(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) recipients(ctx context.Context, q string, args ...any) ([]Recipient, error) {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Recipient
	for rows.Next() {
		var r Recipient
		if err := rows.Scan(&r.UserID, &r.Name, &r.Email); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
