package store

import (
	"context"
	"database/sql"
	"errors"
)

const chatSchema = `
CREATE TABLE IF NOT EXISTS chat_messages (
  id TEXT PRIMARY KEY,
  thread_id TEXT NOT NULL REFERENCES users(id),  -- one private thread per player: the player's id
  author TEXT NOT NULL,                          -- 'player' | 'team'
  admin_id TEXT REFERENCES users(id),            -- who wrote a team reply (audit only, never shown)
  text TEXT NOT NULL,
  at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS chat_thread ON chat_messages(thread_id, at);
CREATE TABLE IF NOT EXISTS community_messages (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id),
  team INTEGER NOT NULL DEFAULT 0,               -- posted by an admin as "Skyvult team"
  text TEXT NOT NULL,
  at INTEGER NOT NULL,
  removed_by TEXT REFERENCES users(id),
  removed_at INTEGER
);
CREATE INDEX IF NOT EXISTS community_at ON community_messages(at);
CREATE TABLE IF NOT EXISTS community_reports (
  message_id TEXT NOT NULL REFERENCES community_messages(id),
  user_id TEXT NOT NULL REFERENCES users(id),
  at INTEGER NOT NULL,
  PRIMARY KEY (message_id, user_id)
);
`

// ── Team chat ────────────────────────────────────────────────────────────

type ChatMessage struct {
	ID       string
	ThreadID string
	Author   string
	Text     string
	At       int64
}

func (s *Store) AddChatMessage(ctx context.Context, m ChatMessage, adminID string) error {
	var admin any
	if adminID != "" {
		admin = adminID
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO chat_messages (id, thread_id, author, admin_id, text, at) VALUES (?,?,?,?,?,?)`,
		m.ID, m.ThreadID, m.Author, admin, m.Text, m.At)
	return err
}

// Thread returns the last `limit` messages of a thread, oldest first.
func (s *Store) Thread(ctx context.Context, threadID string, limit int) ([]ChatMessage, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, thread_id, author, text, at FROM (
		SELECT id, thread_id, author, text, at, rowid AS rid FROM chat_messages WHERE thread_id = ? ORDER BY at DESC, rowid DESC LIMIT ?
	) ORDER BY at, rid`, threadID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChatMessage{}
	for rows.Next() {
		var m ChatMessage
		if err := rows.Scan(&m.ID, &m.ThreadID, &m.Author, &m.Text, &m.At); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

type ChatThread struct {
	ID            string
	PlayerName    string
	LastText      string
	UpdatedAt     int64
	AwaitingReply bool
}

// Threads is the admin inbox: every thread with its latest message, waiting-for-reply first.
func (s *Store) Threads(ctx context.Context) ([]ChatThread, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT m.thread_id, u.name, m.text, m.at, m.author = 'player'
		FROM chat_messages m JOIN users u ON u.id = m.thread_id
		WHERE m.rowid = (SELECT rowid FROM chat_messages WHERE thread_id = m.thread_id ORDER BY at DESC, rowid DESC LIMIT 1)
		ORDER BY m.author = 'player' DESC, m.at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChatThread{}
	for rows.Next() {
		var t ChatThread
		if err := rows.Scan(&t.ID, &t.PlayerName, &t.LastText, &t.UpdatedAt, &t.AwaitingReply); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ── Community chat ───────────────────────────────────────────────────────

type CommunityMessage struct {
	ID     string
	UserID string // the author, never shown for team posts
	Name   string
	Avatar string
	Team   bool
	Text   string
	At     int64
}

func (s *Store) AddCommunityMessage(ctx context.Context, m CommunityMessage) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO community_messages (id, user_id, team, text, at) VALUES (?,?,?,?,?)`,
		m.ID, m.UserID, m.Team, m.Text, m.At)
	return err
}

// Community returns the latest `limit` messages that weren't removed, oldest first,
// with each author's current name and avatar.
func (s *Store) Community(ctx context.Context, limit int) ([]CommunityMessage, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, user_id, name, avatar, team, text, at FROM (
		SELECT c.id, c.user_id, u.name, u.avatar, c.team, c.text, c.at, c.rowid AS rid
		FROM community_messages c JOIN users u ON u.id = c.user_id
		WHERE c.removed_at IS NULL ORDER BY c.at DESC, c.rowid DESC LIMIT ?
	) ORDER BY at, rid`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CommunityMessage{}
	for rows.Next() {
		var m CommunityMessage
		if err := rows.Scan(&m.ID, &m.UserID, &m.Name, &m.Avatar, &m.Team, &m.Text, &m.At); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// CommunityAuthor returns who wrote a message that is still up (ErrNotFound if gone).
func (s *Store) CommunityAuthor(ctx context.Context, id string) (userID string, team bool, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT user_id, team FROM community_messages WHERE id = ? AND removed_at IS NULL`, id).Scan(&userID, &team)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, ErrNotFound
	}
	return userID, team, err
}

// ReportCommunity records a report once per player per message.
func (s *Store) ReportCommunity(ctx context.Context, messageID, userID string, now int64) error {
	_, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO community_reports (message_id, user_id, at) VALUES (?,?,?)`, messageID, userID, now)
	return err
}

// RemoveCommunity hides a message for everyone; reports whether it was still up.
func (s *Store) RemoveCommunity(ctx context.Context, id, adminID string, now int64) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE community_messages SET removed_by = ?, removed_at = ? WHERE id = ? AND removed_at IS NULL`, adminID, now, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// OpenReports counts community messages that were reported and are still up (for the admin overview).
func (s *Store) OpenReports(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(DISTINCT r.message_id) FROM community_reports r
		JOIN community_messages c ON c.id = r.message_id WHERE c.removed_at IS NULL`).Scan(&n)
	return n, err
}
