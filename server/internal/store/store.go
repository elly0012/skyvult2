// Package store keeps everything that must survive a restart: players, sessions, the points
// ledger, settled rounds and picks. SQLite (pure Go, no cgo) with one connection, so writes
// never race; inside a transaction always use the *sql.Tx, never s.DB.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Store has one connection for writes (SQLite allows one writer at a time) and a small pool
// for reads. In WAL mode readers never wait for the writer, so a busy round's writes don't
// hold up sign-ins, wallets or the leaderboard, and a slow read doesn't hold up the game.
type Store struct {
	DB *sql.DB // writes, and reads that must see the same transaction
	R  *sql.DB // read-only queries
}

const readers = 4

// Open opens (and creates or migrates) the database at path. ":memory:" works for tests.
func Open(path string) (*Store, error) {
	pragmas := "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", "file:"+path+pragmas)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{DB: db, R: db}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if path != ":memory:" { // each :memory: connection would be a separate, empty database
		r, err := sql.Open("sqlite", "file:"+path+pragmas+"&_pragma=query_only(1)")
		if err != nil {
			db.Close()
			return nil, err
		}
		r.SetMaxOpenConns(readers)
		r.SetMaxIdleConns(readers)
		s.R = r
	}
	return s, nil
}

func (s *Store) Close() error {
	if s.R != s.DB {
		s.R.Close()
	}
	return s.DB.Close()
}

// Points are stored as hundredths (0.60 pts = 60) so sums never drift.
const schema = `
CREATE TABLE IF NOT EXISTS users (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  email TEXT NOT NULL UNIQUE,
  pass_hash TEXT NOT NULL,
  points INTEGER NOT NULL DEFAULT 0 CHECK (points >= 0),
  role TEXT NOT NULL DEFAULT 'player',
  badges TEXT NOT NULL DEFAULT '[]',
  avatar TEXT NOT NULL DEFAULT 'avatars-cat',
  referral_code TEXT NOT NULL UNIQUE,
  referred_by TEXT REFERENCES users(id),
  referral_rewarded INTEGER NOT NULL DEFAULT 0,
  status TEXT NOT NULL DEFAULT 'active',
  country TEXT,
  daily_available_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
  token_hash TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS sessions_user ON sessions(user_id);
CREATE TABLE IF NOT EXISTS ledger (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id),
  at INTEGER NOT NULL,
  kind TEXT NOT NULL,
  label TEXT NOT NULL,
  amount INTEGER NOT NULL,
  balance INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS ledger_user ON ledger(user_id, at DESC);
CREATE TABLE IF NOT EXISTS rooms (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  chart_name TEXT NOT NULL,
  stake INTEGER NOT NULL,
  rounds_per_session INTEGER NOT NULL,
  volatility REAL NOT NULL,
  paused INTEGER NOT NULL DEFAULT 0,
  sort INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS rounds (
  id TEXT PRIMARY KEY,
  room_id TEXT NOT NULL REFERENCES rooms(id),
  round_index INTEGER NOT NULL,
  open_value REAL NOT NULL,
  close_value REAL NOT NULL,
  outcome TEXT NOT NULL,
  up INTEGER NOT NULL,
  down INTEGER NOT NULL,
  locked_at INTEGER NOT NULL,
  settled_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS rounds_room ON rounds(room_id, settled_at DESC);
CREATE TABLE IF NOT EXISTS predictions (
  round_id TEXT NOT NULL,
  user_id TEXT NOT NULL REFERENCES users(id),
  room_id TEXT NOT NULL REFERENCES rooms(id),
  pick TEXT NOT NULL,
  stake INTEGER NOT NULL,
  delta INTEGER NOT NULL DEFAULT 0,
  at INTEGER NOT NULL,
  settled INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (round_id, user_id)
);
CREATE INDEX IF NOT EXISTS predictions_user ON predictions(user_id, at DESC);
CREATE INDEX IF NOT EXISTS predictions_open ON predictions(settled) WHERE settled = 0;
`

// The four rooms the front end was designed with (see frontend/src/api/mock.ts).
var seedRooms = []Room{
	{ID: "demo", Name: "Demo Chart", ChartName: "Fictional chart · Demo", Stake: 60, RoundsPerSession: 4, Volatility: 0.35},
	{ID: "calm", Name: "Calm Waters", ChartName: "Fictional chart · Low swing", Stake: 100, RoundsPerSession: 4, Volatility: 0.15},
	{ID: "storm", Name: "Storm Front", ChartName: "Fictional chart · High swing", Stake: 250, RoundsPerSession: 6, Volatility: 0.8},
	{ID: "cup", Name: "Cup Arena", ChartName: "Fictional chart · Tournament", Stake: 100, RoundsPerSession: 8, Volatility: 0.45},
}

func (s *Store) migrate(ctx context.Context) error {
	for _, part := range []string{schema, competeSchema, shopSchema, chatSchema, adminSchema, notifySchema, scoresSchema, insightsSchema, missionsSchema, leaguesSchema} {
		if _, err := s.DB.ExecContext(ctx, part); err != nil {
			return err
		}
	}
	// Columns added after the first release (SQLite can't ADD COLUMN IF NOT EXISTS).
	if err := s.addColumn(ctx, "users", "google_sub", "TEXT"); err != nil {
		return err
	}
	for _, c := range []string{"xp", "xp_day", "xp_today", "streak", "best_streak", "league_tier"} {
		if err := s.addColumn(ctx, "users", c, "INTEGER NOT NULL DEFAULT 0"); err != nil {
			return err
		}
	}
	if _, err := s.DB.ExecContext(ctx, `CREATE UNIQUE INDEX IF NOT EXISTS users_google ON users(google_sub) WHERE google_sub IS NOT NULL`); err != nil {
		return err
	}
	if err := s.backfillScores(ctx); err != nil {
		return err
	}
	for i, r := range seedRooms {
		if _, err := s.DB.ExecContext(ctx,
			`INSERT OR IGNORE INTO rooms (id, name, chart_name, stake, rounds_per_session, volatility, sort) VALUES (?,?,?,?,?,?,?)`,
			r.ID, r.Name, r.ChartName, r.Stake, r.RoundsPerSession, r.Volatility, i); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) addColumn(ctx context.Context, table, column, decl string) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		if name == column {
			return nil
		}
	}
	rows.Close()
	_, err = s.DB.ExecContext(ctx, `ALTER TABLE `+table+` ADD COLUMN `+column+` `+decl)
	return err
}

// Backup writes a consistent copy of the live database to path (which must not exist yet),
// without stopping the server: VACUUM INTO reads one snapshot, WAL included.
func (s *Store) Backup(ctx context.Context, path string) error {
	_, err := s.DB.ExecContext(ctx, `VACUUM INTO ?`, path)
	return err
}

// NewID returns a random id with a short prefix, e.g. "u_k3j…".
func NewID(prefix string) string {
	b := make([]byte, 10)
	rand.Read(b)
	return prefix + "_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

func Now() int64 { return time.Now().UnixMilli() }

var (
	ErrNotFound      = errors.New("not found")
	ErrNotEnough     = errors.New("not enough points")
	ErrDuplicate     = errors.New("already exists")
	ErrAlreadyPicked = errors.New("already picked")
)

// Tx runs fn in a transaction and commits if it returns nil.
func (s *Store) Tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Credit changes a balance and writes the ledger row with the balance after it. A debit that
// would take the balance below zero returns ErrNotEnough and changes nothing.
func Credit(ctx context.Context, tx *sql.Tx, userID string, amount int64, kind, label string, at int64) (int64, error) {
	var balance int64
	err := tx.QueryRowContext(ctx,
		`UPDATE users SET points = points + ? WHERE id = ? AND points + ? >= 0 RETURNING points`,
		amount, userID, amount).Scan(&balance)
	if errors.Is(err, sql.ErrNoRows) {
		var exists int
		if tx.QueryRowContext(ctx, `SELECT 1 FROM users WHERE id = ?`, userID).Scan(&exists) != nil {
			return 0, ErrNotFound
		}
		return 0, ErrNotEnough
	}
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO ledger (id, user_id, at, kind, label, amount, balance) VALUES (?,?,?,?,?,?,?)`,
		NewID("l"), userID, at, kind, label, amount, balance)
	return balance, err
}
