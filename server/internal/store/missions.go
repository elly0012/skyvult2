package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Daily missions: three a day, the same for everyone, new at 00:00 GMT. They reward XP only
// (never points) and nothing is lost by skipping a day: there's no mission streak to break.
// Some of them practise the game's two skills: reading the pull toward the middle, and
// spotting when the crowd has it wrong.
const (
	MissionXP         = 25
	FullSetBadge      = "Daily set"       // first day with all three done
	MissionsBadge     = "Mission regular" // all three done on MissionsBadgeDays days, any days
	MissionsBadgeDays = 10
)

// CallInfo is what a settled pick needs for missions.
type CallInfo struct {
	Choice    string // up | down | pass
	Result    int    // +1 right, -1 wrong, 0 flat (or a pass)
	Minority  bool   // picked the side fewer players picked
	TowardFar bool   // picked toward the middle line while the chart was far from it
	Streak    int    // right calls in a row after this one
}

type Mission struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Goal   int    `json:"goal"`
	count  func(CallInfo) int
}

var missionPool = map[string]Mission{
	"calls": {ID: "calls", Title: "Make 10 calls", Detail: "Pick Up or Down in 10 rounds, in any room.", Goal: 10,
		count: func(c CallInfo) int { return b2i(c.Choice != "pass") }},
	"right": {ID: "right", Title: "Get 5 calls right", Detail: "Five right calls today, in any room.", Goal: 5,
		count: func(c CallInfo) int { return b2i(c.Result > 0) }},
	"middle": {ID: "middle", Title: "Read the pull", Detail: "Three times, pick toward the middle line while the chart is far from it.", Goal: 3,
		count: func(c CallInfo) int { return b2i(c.TowardFar) }},
	"crowd": {ID: "crowd", Title: "Beat the crowd", Detail: "Win a call on the side fewer players picked.", Goal: 1,
		count: func(c CallInfo) int { return b2i(c.Result > 0 && c.Minority) }},
	"run": {ID: "run", Title: "Three in a row", Detail: "Get three calls right in a row.", Goal: 1,
		count: func(c CallInfo) int { return b2i(c.Streak >= 3 && c.Result > 0) }},
	"pass": {ID: "pass", Title: "Sit one out", Detail: "Pass on a round you're not sure about. Passing is free.", Goal: 1,
		count: func(c CallInfo) int { return b2i(c.Choice == "pass") }},
}

// Every day has "Make 10 calls" plus a pair that rotates.
var missionPairs = [][2]string{{"middle", "right"}, {"crowd", "pass"}, {"middle", "run"}, {"right", "crowd"}, {"middle", "pass"}, {"run", "crowd"}}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// MissionDay is the GMT day number for a time in ms.
func MissionDay(now int64) int64 { return now / 86_400_000 }

// MissionsFor lists a day's missions.
func MissionsFor(day int64) []Mission {
	p := missionPairs[int(day%int64(len(missionPairs)))]
	return []Mission{missionPool["calls"], missionPool[p[0]], missionPool[p[1]]}
}

// MissionDone is a mission finished by a call.
type MissionDone struct {
	Title string
	Badge string // a badge earned with it, or ""
}

// ProgressMissions counts a settled pick toward today's missions. Each finished one adds
// MissionXP; finishing all three can earn the mission badges.
func ProgressMissions(ctx context.Context, tx *sql.Tx, userID string, c CallInfo, now int64) ([]MissionDone, error) {
	day := MissionDay(now)
	var done []MissionDone
	for _, m := range MissionsFor(day) {
		n := min(m.count(c), m.Goal)
		if n == 0 {
			continue
		}
		var progress int
		err := tx.QueryRowContext(ctx, `INSERT INTO missions (user_id, day, mission, progress, done) VALUES (?1, ?2, ?3, ?4, ?4 >= ?5)
			ON CONFLICT (user_id, day, mission) DO UPDATE SET progress = MIN(progress + excluded.progress, ?5), done = MIN(progress + excluded.progress, ?5) >= ?5
			  WHERE done = 0
			RETURNING progress`, userID, day, m.ID, n, m.Goal).Scan(&progress)
		if errors.Is(err, sql.ErrNoRows) { // finished earlier today
			continue
		}
		if err != nil {
			return done, fmt.Errorf("mission %s: %w", m.ID, err)
		}
		if progress < m.Goal {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE users SET xp = xp + ? WHERE id = ?`, MissionXP, userID); err != nil {
			return done, err
		}
		done = append(done, MissionDone{Title: m.Title})
	}
	if len(done) == 0 {
		return nil, nil
	}
	var today, fullDays int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM missions WHERE user_id = ? AND day = ? AND done = 1`, userID, day).Scan(&today); err != nil {
		return done, err
	}
	if today < len(MissionsFor(day)) {
		return done, nil
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT day FROM missions WHERE user_id = ? AND done = 1 GROUP BY day HAVING COUNT(*) >= 3)`, userID).Scan(&fullDays); err != nil {
		return done, err
	}
	for _, b := range []struct {
		title string
		ok    bool
	}{{FullSetBadge, true}, {MissionsBadge, fullDays >= MissionsBadgeDays}} {
		if !b.ok {
			continue
		}
		if added, err := AddBadge(ctx, tx, userID, b.title); err != nil {
			return done, err
		} else if added {
			done[len(done)-1].Badge = b.title
		}
	}
	return done, nil
}

// MissionState is a mission with a player's progress, for the app.
type MissionState struct {
	Mission
	Progress int  `json:"progress"`
	Done     bool `json:"done"`
	XP       int  `json:"xp"`
}

// MissionsToday lists today's missions with the player's progress.
func (s *Store) MissionsToday(ctx context.Context, userID string, now int64) ([]MissionState, error) {
	day := MissionDay(now)
	got := map[string]int{}
	rows, err := s.R.QueryContext(ctx, `SELECT mission, progress FROM missions WHERE user_id = ? AND day = ?`, userID, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var p int
		if err := rows.Scan(&id, &p); err != nil {
			return nil, err
		}
		got[id] = p
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []MissionState
	for _, m := range MissionsFor(day) {
		out = append(out, MissionState{Mission: m, Progress: got[m.ID], Done: got[m.ID] >= m.Goal, XP: MissionXP})
	}
	return out, nil
}

const missionsSchema = `
CREATE TABLE IF NOT EXISTS missions (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  day INTEGER NOT NULL,
  mission TEXT NOT NULL,
  progress INTEGER NOT NULL,
  done INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (user_id, day, mission)
);`
