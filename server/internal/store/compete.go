package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

const competeSchema = `
CREATE TABLE IF NOT EXISTS tournaments (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  description TEXT NOT NULL,
  room_id TEXT NOT NULL REFERENCES rooms(id),
  starts_at INTEGER NOT NULL,
  ends_at INTEGER NOT NULL,
  max_players INTEGER NOT NULL,
  prizes TEXT NOT NULL DEFAULT '[]',
  created_by TEXT NOT NULL REFERENCES users(id),
  created_at INTEGER NOT NULL,
  awarded INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS tournaments_ends ON tournaments(ends_at);
CREATE TABLE IF NOT EXISTS tournament_players (
  tournament_id TEXT NOT NULL REFERENCES tournaments(id),
  user_id TEXT NOT NULL REFERENCES users(id),
  joined_at INTEGER NOT NULL,
  PRIMARY KEY (tournament_id, user_id)
);
CREATE INDEX IF NOT EXISTS predictions_room_at ON predictions(room_id, at);
CREATE INDEX IF NOT EXISTS predictions_at ON predictions(at);
`

// Score is one player's net result over some window. Only settled up/down picks count;
// passes are neither rounds nor wins.
type Score struct {
	UserID  string
	Name    string
	Country string
	Net     int64
	Rounds  int
	Wins    int
}

// Leaderboard ranks active players by net points from picks made at or after since,
// best first (ties: more rounds first, then name).
// Leaderboard ranks active players over a window ("day" = the last 24 hours, "week" = the
// last 7 days, "all"), from the running score tables: a few rows per player, however many
// picks there were.
func (s *Store) Leaderboard(ctx context.Context, window string, now int64) ([]Score, error) {
	period, from, err := scoreWindow(window, now)
	if err != nil {
		return nil, err
	}
	return queryScores(ctx, s.R, `SELECT u.id, u.name, COALESCE(u.country, ''), SUM(sc.net), SUM(sc.rounds), SUM(sc.wins)
		FROM scores sc JOIN users u ON u.id = sc.user_id
		WHERE sc.period = ? AND sc.bucket >= ? AND u.status = 'active'
		GROUP BY u.id
		ORDER BY SUM(sc.net) DESC, SUM(sc.rounds) DESC, u.name`, period, from)
}

// PlayerScore is one player's line for the same window (zero if they didn't play).
func (s *Store) PlayerScore(ctx context.Context, userID, window string, now int64) (Score, error) {
	period, from, err := scoreWindow(window, now)
	if err != nil {
		return Score{}, err
	}
	sc := Score{UserID: userID}
	err = s.R.QueryRowContext(ctx, `SELECT u.name, COALESCE(u.country, ''),
		COALESCE(SUM(sc.net), 0), COALESCE(SUM(sc.rounds), 0), COALESCE(SUM(sc.wins), 0)
		FROM users u LEFT JOIN scores sc ON sc.user_id = u.id AND sc.period = ? AND sc.bucket >= ?
		WHERE u.id = ? GROUP BY u.id`, period, from, userID).Scan(&sc.Name, &sc.Country, &sc.Net, &sc.Rounds, &sc.Wins)
	if errors.Is(err, sql.ErrNoRows) {
		return sc, ErrNotFound
	}
	return sc, err
}

type Tournament struct {
	ID          string
	Name        string
	Description string
	RoomID      string
	StartsAt    int64
	EndsAt      int64
	MaxPlayers  int
	Prizes      []string
	Players     int
	Joined      bool // for the caller
	Awarded     bool
}

const tournamentCols = `t.id, t.name, t.description, t.room_id, t.starts_at, t.ends_at, t.max_players, t.prizes, t.awarded,
  (SELECT COUNT(*) FROM tournament_players tp WHERE tp.tournament_id = t.id),
  EXISTS (SELECT 1 FROM tournament_players tp WHERE tp.tournament_id = t.id AND tp.user_id = ?)`

func scanTournament(row scanner) (*Tournament, error) {
	var t Tournament
	var prizes string
	err := row.Scan(&t.ID, &t.Name, &t.Description, &t.RoomID, &t.StartsAt, &t.EndsAt, &t.MaxPlayers, &prizes, &t.Awarded, &t.Players, &t.Joined)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal([]byte(prizes), &t.Prizes) != nil || t.Prizes == nil {
		t.Prizes = []string{}
	}
	return &t, nil
}

// Tournaments lists everything not finished, plus those that ended at or after finishedSince.
func (s *Store) Tournaments(ctx context.Context, userID string, finishedSince int64) ([]*Tournament, error) {
	rows, err := s.R.QueryContext(ctx, `SELECT `+tournamentCols+` FROM tournaments t WHERE t.ends_at >= ? ORDER BY t.starts_at`, userID, finishedSince)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Tournament{}
	for rows.Next() {
		t, err := scanTournament(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) TournamentByID(ctx context.Context, id, userID string) (*Tournament, error) {
	return scanTournament(s.DB.QueryRowContext(ctx, `SELECT `+tournamentCols+` FROM tournaments t WHERE t.id = ?`, userID, id))
}

func (s *Store) CreateTournament(ctx context.Context, t *Tournament, createdBy string, now int64) error {
	prizes, _ := json.Marshal(t.Prizes)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO tournaments (id, name, description, room_id, starts_at, ends_at, max_players, prizes, created_by, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?)`, t.ID, t.Name, t.Description, t.RoomID, t.StartsAt, t.EndsAt, t.MaxPlayers, string(prizes), createdBy, now)
	return err
}

var ErrFull = errors.New("tournament full")

// JoinTournament adds the player unless the tournament is full. Joining twice is not an error.
// The capacity check and the insert are one statement, so two last-seat joins can't both win.
func (s *Store) JoinTournament(ctx context.Context, tournamentID, userID string, now int64) error {
	res, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO tournament_players (tournament_id, user_id, joined_at)
		SELECT ?, ?, ? FROM tournaments t
		WHERE t.id = ? AND (SELECT COUNT(*) FROM tournament_players WHERE tournament_id = t.id) < t.max_players`,
		tournamentID, userID, now, tournamentID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 1 {
		return nil
	}
	var already int
	if s.DB.QueryRowContext(ctx, `SELECT 1 FROM tournament_players WHERE tournament_id = ? AND user_id = ?`, tournamentID, userID).Scan(&already) == nil {
		return nil
	}
	return ErrFull
}

// Standings: every joined (active) player's net in the tournament's room during its window,
// including those who haven't played yet, best first.
func (s *Store) Standings(ctx context.Context, t *Tournament) ([]Score, error) {
	return queryScores(ctx, s.R, `SELECT u.id, u.name, COALESCE(u.country, ''),
		COALESCE(SUM(p.delta), 0), COUNT(p.round_id), COALESCE(SUM(p.delta > 0), 0)
		FROM tournament_players tp JOIN users u ON u.id = tp.user_id
		LEFT JOIN predictions p ON p.user_id = tp.user_id AND p.room_id = ? AND p.settled = 1 AND p.pick != 'pass'
		  AND p.at >= ? AND p.at < ?
		WHERE tp.tournament_id = ? AND u.status = 'active'
		GROUP BY u.id
		ORDER BY COALESCE(SUM(p.delta), 0) DESC, COUNT(p.round_id) DESC, MIN(tp.joined_at)`,
		t.RoomID, t.StartsAt, t.EndsAt, t.ID)
}

// TournamentsToAward are finished tournaments whose prizes haven't been given yet.
// settledBy leaves time for the last round in the window to settle.
func (s *Store) TournamentsToAward(ctx context.Context, settledBy int64) ([]*Tournament, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+tournamentCols+` FROM tournaments t WHERE t.awarded = 0 AND t.ends_at <= ?`, "", settledBy)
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

// AwardTournament gives each winner their badge and marks the tournament done, once.
func (s *Store) AwardTournament(ctx context.Context, id string, winners map[string]string) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE tournaments SET awarded = 1 WHERE id = ? AND awarded = 0`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return nil // already done
		}
		for userID, badge := range winners {
			if _, err := AddBadge(ctx, tx, userID, badge); err != nil {
				return err
			}
		}
		return nil
	})
}

func queryScores(ctx context.Context, db *sql.DB, q string, args ...any) ([]Score, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Score{}
	for rows.Next() {
		var sc Score
		if err := rows.Scan(&sc.UserID, &sc.Name, &sc.Country, &sc.Net, &sc.Rounds, &sc.Wins); err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}
