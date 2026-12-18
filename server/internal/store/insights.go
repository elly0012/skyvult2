package store

import (
	"context"
	"database/sql"
)

// Player activity for the admin Insights page.
//
// A visit is a stretch of time with the app open: from the first live connection until the
// last one closed (short drops, such as a page reload, don't split it). Only the player, the
// start and the end are kept: no address, device or page. A player is "active" on a day
// (GMT) if a visit started that day or they made a pick.
const insightsSchema = `
CREATE TABLE IF NOT EXISTS visits (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  started_at INTEGER NOT NULL,
  ended_at INTEGER NOT NULL,
  PRIMARY KEY (user_id, started_at)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS visits_started ON visits(started_at);
`

// Visit is one stretch of app time; SaveVisits writes it again as it grows.
type Visit struct {
	UserID           string
	StartedAt, EndAt int64
}

// SaveVisits records visits, updating the end of ones already saved.
func (s *Store) SaveVisits(ctx context.Context, vs []Visit) error {
	if len(vs) == 0 {
		return nil
	}
	return s.Tx(ctx, func(tx *sql.Tx) error {
		st, err := tx.PrepareContext(ctx, `INSERT INTO visits (user_id, started_at, ended_at) VALUES (?, ?, ?)
			ON CONFLICT (user_id, started_at) DO UPDATE SET ended_at = MAX(ended_at, excluded.ended_at)`)
		if err != nil {
			return err
		}
		defer st.Close()
		for _, v := range vs {
			if _, err := st.ExecContext(ctx, v.UserID, v.StartedAt, v.EndAt); err != nil {
				return err
			}
		}
		return nil
	})
}

// activeDays is every (player, GMT day) with a visit or a pick, from day `from` on.
const activeDays = `SELECT user_id, started_at / 86400000 AS day FROM visits WHERE started_at >= ? * 86400000
	UNION SELECT user_id, bucket FROM scores WHERE period = 'd' AND bucket >= ?`

type DayActivity struct {
	Day       int64 // days since 1970-01-01 (GMT)
	Active    int   // players active that day
	New       int   // of them, players who joined that day
	Rounds    int   // up/down picks settled that day
	AppMillis int64 // time with the app open, over visits that started that day
}

type RetentionCohort struct {
	WeekStart int64      // day number of the Monday the cohort joined in
	Size      int        // players who joined that week
	Weeks     []*float64 // share active in week 1..7 after joining; nil while that week isn't over
}

type Rate struct {
	Rate float64
	Of   int // players it's measured over (old enough)
}

type FunnelStep struct {
	Step  string
	Count int
}

type PickBehaviour struct {
	Sample      int     // picks looked at
	Up          int     //
	Down        int     //
	Pass        int     //
	LastSecond  float64 // share of up/down picks made in the last 2 seconds of the open window
	DecisionSec float64 // average seconds from the round opening to an up/down pick
	WinRate     float64 // of up/down picks
	// Share of picks followed by a pick in the same room's next round, by how the pick went.
	AgainAfterWin, AgainAfterLoss, AgainAfterPass float64
}

type VisitStats struct {
	Visits         int
	Players        int
	AvgMinutes     float64 // per active player per day, over the last 7 days
	MedianVisitSec float64
	Lengths        []int // visits by length: <1 min, 1–5, 5–15, 15–30, 30–60, 60+
}

type RoomActivity struct {
	RoomID, Name string
	Rounds       int // rounds with at least one up/down pick
	Picks        int // up/down picks
}

type PlayerFlag struct {
	ID, Name   string
	ActiveDays int   // in the last 30 days
	LastActive int64 // epoch ms (start of the last active day, or the last visit's end)
	Minutes    int   // for "long play today": minutes with the app open today
}

type Insights struct {
	Today       int64 // GMT day number
	Active1     int   // active today
	Active7     int   // in the last 7 days
	Active30    int   // in the last 30 days
	Daily       []DayActivity
	D1, D7, D30 Rate
	Cohorts     []RetentionCohort
	Funnel      []FunnelStep // players who joined in the last 30 days
	Hours       [7][24]int   // up/down picks by GMT weekday (0 = Monday) and hour, last 28 days
	Picks       PickBehaviour
	Visits      VisitStats
	OutOfPoints int // active in the last 7 days, balance below the cheapest stake
	Rooms       []RoomActivity
	Slipping    []PlayerFlag // were regulars, gone quiet
	LongPlay    []PlayerFlag // more than LongPlayMinutes with the app open today
	Progress    ProgressInsights
}

const (
	LongPlayMinutes = 180
	behaviourSample = 100_000
)

// monday is the day number of the Monday on or before day (1970-01-01 was a Thursday).
func monday(day int64) int64 { return day - (day+3)%7 }

// Insights gathers the admin activity figures. It reads only through the read pool, so it
// never holds up the game, but it's heavy: callers cache it.
func (s *Store) Insights(ctx context.Context, now int64) (Insights, error) {
	in := Insights{Today: now / dayMs}
	today := in.Today
	err := s.insightsActive(ctx, &in, today)
	if err == nil {
		err = s.insightsRetention(ctx, &in, now)
	}
	if err == nil {
		err = s.insightsHours(ctx, &in, now)
	}
	if err == nil {
		err = s.insightsPicks(ctx, &in, now)
	}
	if err == nil {
		err = s.insightsVisits(ctx, &in, now)
	}
	if err == nil {
		err = s.insightsRooms(ctx, &in, now)
	}
	if err == nil {
		err = s.insightsFlags(ctx, &in, now)
	}
	if err == nil {
		err = s.insightsProgress(ctx, &in, now)
	}
	return in, err
}

func (s *Store) insightsActive(ctx context.Context, in *Insights, today int64) error {
	from := today - 29
	err := s.R.QueryRowContext(ctx, `WITH a AS (`+activeDays+`) SELECT
		(SELECT COUNT(DISTINCT user_id) FROM a WHERE day = ?),
		(SELECT COUNT(DISTINCT user_id) FROM a WHERE day >= ?),
		(SELECT COUNT(DISTINCT user_id) FROM a)`, from, from, today, today-6).Scan(&in.Active1, &in.Active7, &in.Active30)
	if err != nil {
		return err
	}
	byDay := map[int64]*DayActivity{}
	in.Daily = make([]DayActivity, 30)
	for i := range in.Daily {
		in.Daily[i].Day = from + int64(i)
		byDay[from+int64(i)] = &in.Daily[i]
	}
	rows, err := s.R.QueryContext(ctx, `WITH a AS (`+activeDays+`)
		SELECT a.day, COUNT(*), SUM(u.created_at / 86400000 = a.day) FROM a JOIN users u ON u.id = a.user_id GROUP BY a.day`, from, from)
	if err != nil {
		return err
	}
	err = scanEach(rows, func() error {
		var d DayActivity
		if err := rows.Scan(&d.Day, &d.Active, &d.New); err != nil {
			return err
		}
		if p := byDay[d.Day]; p != nil {
			p.Active, p.New = d.Active, d.New
		}
		return nil
	})
	if err != nil {
		return err
	}
	rows, err = s.R.QueryContext(ctx, `SELECT bucket, SUM(rounds) FROM scores WHERE period = 'd' AND bucket >= ? GROUP BY bucket`, from)
	if err != nil {
		return err
	}
	err = scanEach(rows, func() error {
		var day int64
		var n int
		if err := rows.Scan(&day, &n); err != nil {
			return err
		}
		if p := byDay[day]; p != nil {
			p.Rounds = n
		}
		return nil
	})
	if err != nil {
		return err
	}
	rows, err = s.R.QueryContext(ctx, `SELECT started_at / 86400000, SUM(ended_at - started_at) FROM visits WHERE started_at >= ? GROUP BY 1`, from*dayMs)
	if err != nil {
		return err
	}
	return scanEach(rows, func() error {
		var day, ms int64
		if err := rows.Scan(&day, &ms); err != nil {
			return err
		}
		if p := byDay[day]; p != nil {
			p.AppMillis = ms
		}
		return nil
	})
}

// insightsRetention works from players who joined in the last 60 days and the days they were
// active since.
func (s *Store) insightsRetention(ctx context.Context, in *Insights, now int64) error {
	today := now / dayMs
	from := today - 59
	joined := map[string]int64{}
	rows, err := s.R.QueryContext(ctx, `SELECT id, created_at / 86400000 FROM users WHERE created_at >= ?`, from*dayMs)
	if err != nil {
		return err
	}
	err = scanEach(rows, func() error {
		var id string
		var d int64
		err := rows.Scan(&id, &d)
		joined[id] = d
		return err
	})
	if err != nil {
		return err
	}
	days := map[string]map[int64]bool{}
	rows, err = s.R.QueryContext(ctx, `WITH a AS (`+activeDays+`) SELECT a.user_id, a.day FROM a JOIN users u ON u.id = a.user_id
		WHERE u.created_at >= ?`, from, from, from*dayMs)
	if err != nil {
		return err
	}
	err = scanEach(rows, func() error {
		var id string
		var d int64
		if err := rows.Scan(&id, &d); err != nil {
			return err
		}
		if days[id] == nil {
			days[id] = map[int64]bool{}
		}
		days[id][d] = true
		return nil
	})
	if err != nil {
		return err
	}
	rounds := map[string]int{}
	rows, err = s.R.QueryContext(ctx, `SELECT s.user_id, s.rounds FROM scores s JOIN users u ON u.id = s.user_id
		WHERE s.period = 'a' AND u.created_at >= ?`, from*dayMs)
	if err != nil {
		return err
	}
	err = scanEach(rows, func() error {
		var id string
		var n int
		err := rows.Scan(&id, &n)
		rounds[id] = n
		return err
	})
	if err != nil {
		return err
	}

	// Came back exactly N days after joining.
	dayN := func(n int64) Rate {
		var r Rate
		back := 0
		for id, d0 := range joined {
			if d0+n > today {
				continue // too new to tell
			}
			r.Of++
			if days[id][d0+n] {
				back++
			}
		}
		if r.Of > 0 {
			r.Rate = float64(back) / float64(r.Of)
		}
		return r
	}
	in.D1, in.D7, in.D30 = dayN(1), dayN(7), dayN(30)

	// Weekly cohorts: the last 8 sign-up weeks, newest first.
	thisWeek := monday(today)
	for w := 0; w < 8; w++ {
		start := thisWeek - int64(7*w)
		c := RetentionCohort{WeekStart: start, Weeks: make([]*float64, 7)}
		var members []string
		for id, d0 := range joined {
			if d0 >= start && d0 < start+7 {
				members = append(members, id)
			}
		}
		c.Size = len(members)
		for k := int64(1); k <= 7; k++ {
			if c.Size == 0 {
				break
			}
			back, ready := 0, true
			for _, id := range members {
				lo := joined[id] + 7*k
				if lo+6 > today {
					ready = false // someone's week k isn't over yet
					break
				}
				for d := lo; d <= lo+6; d++ {
					if days[id][d] {
						back++
						break
					}
				}
			}
			if ready {
				v := float64(back) / float64(c.Size)
				c.Weeks[k-1] = &v
			}
		}
		in.Cohorts = append(in.Cohorts, c)
	}

	// Funnel for players who joined in the last 30 days.
	steps := []FunnelStep{{"Signed up", 0}, {"Made a pick", 0}, {"Played 4+ rounds", 0}, {"Came back another day", 0}, {"Active on 7+ days", 0}}
	for id, d0 := range joined {
		if d0 < today-29 {
			continue
		}
		steps[0].Count++
		if rounds[id] >= 1 {
			steps[1].Count++
		}
		if rounds[id] >= 4 {
			steps[2].Count++
		}
		later := 0
		for d := range days[id] {
			if d > d0 {
				later++
			}
		}
		if later >= 1 {
			steps[3].Count++
		}
		if len(days[id]) >= 7 {
			steps[4].Count++
		}
	}
	in.Funnel = steps
	return nil
}

func (s *Store) insightsHours(ctx context.Context, in *Insights, now int64) error {
	rows, err := s.R.QueryContext(ctx, `SELECT bucket, SUM(rounds) FROM scores WHERE period = 'h' AND bucket >= ? GROUP BY bucket`, now/hourMs-28*24+1)
	if err != nil {
		return err
	}
	return scanEach(rows, func() error {
		var hour int64
		var n int
		if err := rows.Scan(&hour, &n); err != nil {
			return err
		}
		day := hour / 24
		in.Hours[(day+3)%7][hour%24] += n
		return nil
	})
}

// insightsPicks looks at the latest settled picks of the last 7 days (at most behaviourSample).
// Picks from the last 40 s are left out: their next round hasn't been played yet.
func (s *Store) insightsPicks(ctx context.Context, in *Insights, now int64) error {
	openMs := int64(10_000) // game.OpenFor; the store can't import game
	rows, err := s.R.QueryContext(ctx, `WITH p AS (
		  SELECT p.user_id, p.room_id, p.pick, p.delta, p.at, r.locked_at FROM predictions p JOIN rounds r ON r.id = p.round_id
		  WHERE p.settled = 1 AND p.at >= ? AND p.at < ? ORDER BY p.at DESC LIMIT ?),
		n AS (SELECT *, LEAD(at) OVER (PARTITION BY user_id, room_id ORDER BY at) AS next_at FROM p)
		SELECT pick, CASE WHEN pick = 'pass' THEN 'pass' WHEN delta > 0 THEN 'win' WHEN delta < 0 THEN 'loss' ELSE 'even' END,
		  COUNT(*), SUM(next_at IS NOT NULL AND next_at - at < 40000), SUM(locked_at - at <= 2000), SUM(? - (locked_at - at))
		FROM n GROUP BY 1, 2`, now-7*dayMs, now-40_000, behaviourSample, openMs)
	if err != nil {
		return err
	}
	b := &in.Picks
	var again, of = map[string]int{}, map[string]int{}
	var lastSecond, decisionMs, wins, played int64
	err = scanEach(rows, func() error {
		var pick, how string
		var n, nextN, lastN int
		var dec int64
		if err := rows.Scan(&pick, &how, &n, &nextN, &lastN, &dec); err != nil {
			return err
		}
		b.Sample += n
		switch pick {
		case "up":
			b.Up += n
		case "down":
			b.Down += n
		default:
			b.Pass += n
		}
		if pick != "pass" {
			played += int64(n)
			lastSecond += int64(lastN)
			decisionMs += dec
			if how == "win" {
				wins += int64(n)
			}
		}
		again[how] += nextN
		of[how] += n
		return nil
	})
	if err != nil {
		return err
	}
	share := func(a, b int64) float64 {
		if b == 0 {
			return 0
		}
		return float64(a) / float64(b)
	}
	b.LastSecond = share(lastSecond, played)
	b.DecisionSec = share(decisionMs, played) / 1000
	b.WinRate = share(wins, played)
	b.AgainAfterWin = share(int64(again["win"]), int64(of["win"]))
	b.AgainAfterLoss = share(int64(again["loss"]), int64(of["loss"]))
	b.AgainAfterPass = share(int64(again["pass"]), int64(of["pass"]))
	return nil
}

func (s *Store) insightsVisits(ctx context.Context, in *Insights, now int64) error {
	from := now - 7*dayMs
	v := &in.Visits
	v.Lengths = make([]int, 6)
	var total int64
	var playerDays int
	err := s.R.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(DISTINCT user_id), COALESCE(SUM(ended_at - started_at), 0),
		  COUNT(DISTINCT user_id || ':' || (started_at / 86400000)),
		  SUM(d < 60000), SUM(d >= 60000 AND d < 300000), SUM(d >= 300000 AND d < 900000),
		  SUM(d >= 900000 AND d < 1800000), SUM(d >= 1800000 AND d < 3600000), SUM(d >= 3600000)
		FROM (SELECT user_id, started_at, ended_at, ended_at - started_at AS d FROM visits WHERE started_at >= ?)`, from).Scan(
		&v.Visits, &v.Players, &total, &playerDays,
		nullInt(&v.Lengths[0]), nullInt(&v.Lengths[1]), nullInt(&v.Lengths[2]), nullInt(&v.Lengths[3]), nullInt(&v.Lengths[4]), nullInt(&v.Lengths[5]))
	if err != nil {
		return err
	}
	if playerDays > 0 {
		v.AvgMinutes = float64(total) / float64(playerDays) / 60_000
	}
	if v.Visits > 0 {
		var ms int64
		if err := s.R.QueryRowContext(ctx, `SELECT ended_at - started_at AS d FROM visits WHERE started_at >= ? ORDER BY d LIMIT 1 OFFSET ?`,
			from, v.Visits/2).Scan(&ms); err != nil && err != sql.ErrNoRows {
			return err
		}
		v.MedianVisitSec = float64(ms) / 1000
	}
	return nil
}

func (s *Store) insightsRooms(ctx context.Context, in *Insights, now int64) error {
	rows, err := s.R.QueryContext(ctx, `SELECT r.id, r.name, COUNT(x.id), COALESCE(SUM(x.up + x.down), 0)
		FROM rooms r LEFT JOIN rounds x ON x.room_id = r.id AND x.settled_at >= ? AND x.up + x.down > 0
		GROUP BY r.id ORDER BY r.sort`, now-7*dayMs)
	if err != nil {
		return err
	}
	return scanEach(rows, func() error {
		var r RoomActivity
		err := rows.Scan(&r.RoomID, &r.Name, &r.Rounds, &r.Picks)
		in.Rooms = append(in.Rooms, r)
		return err
	})
}

func (s *Store) insightsFlags(ctx context.Context, in *Insights, now int64) error {
	today := now / dayMs
	err := s.R.QueryRowContext(ctx, `WITH a AS (`+activeDays+`) SELECT COUNT(*) FROM users
		WHERE points < (SELECT COALESCE(MIN(stake), 0) FROM rooms WHERE paused = 0)
		  AND id IN (SELECT user_id FROM a)`, today-6, today-6).Scan(&in.OutOfPoints)
	if err != nil {
		return err
	}
	// Regulars gone quiet: active on 3+ of the last 30 days, but not in the last 7.
	rows, err := s.R.QueryContext(ctx, `WITH a AS (`+activeDays+`)
		SELECT u.id, u.name, COUNT(*), MAX(a.day) FROM a JOIN users u ON u.id = a.user_id WHERE u.status = 'active'
		GROUP BY u.id HAVING COUNT(*) >= 3 AND MAX(a.day) < ? ORDER BY COUNT(*) DESC, MAX(a.day) DESC LIMIT 20`,
		today-29, today-29, today-6)
	if err != nil {
		return err
	}
	err = scanEach(rows, func() error {
		var f PlayerFlag
		var last int64
		err := rows.Scan(&f.ID, &f.Name, &f.ActiveDays, &last)
		f.LastActive = last * dayMs
		in.Slipping = append(in.Slipping, f)
		return err
	})
	if err != nil {
		return err
	}
	// Long play today: time with the app open since midnight GMT.
	start := today * dayMs
	rows, err = s.R.QueryContext(ctx, `SELECT u.id, u.name, SUM(MIN(v.ended_at, ?) - MAX(v.started_at, ?)) / 60000 AS m, MAX(v.ended_at)
		FROM visits v JOIN users u ON u.id = v.user_id WHERE v.ended_at > ? AND v.started_at >= ?
		GROUP BY u.id HAVING m >= ? ORDER BY m DESC LIMIT 20`, now, start, start, start-dayMs, LongPlayMinutes)
	if err != nil {
		return err
	}
	return scanEach(rows, func() error {
		var f PlayerFlag
		err := rows.Scan(&f.ID, &f.Name, &f.Minutes, &f.LastActive)
		in.LongPlay = append(in.LongPlay, f)
		return err
	})
}

// ── One player ──────────────────────────────────────────────────────────

type PlayerDay struct {
	Day       int64
	Rounds    int
	Net       int64
	AppMillis int64
}

type PlayerActivity struct {
	ID, Name, Email, Status string
	Points                  int64
	JoinedAt                int64
	LastActiveAt            int64       // latest visit end or pick; 0 if never
	Days                    []PlayerDay // last 30 days, oldest first
	ActiveDays              int         // of the last 30
	Visits                  int         // in the last 30 days
	AvgVisitSec             float64
	Rounds, Wins            int // all time, up/down picks
	Net                     int64
	Up, Down, Pass          int     // all time
	LastSecond              float64 // share of their up/down picks in the last 2 s
	FavouriteRoom           string  // room name with the most picks
	InvitedBy               string  // inviter's name
	Invited, InvitedPlayed  int     // friends invited; of them, ones who qualified
	DailyClaims             int     // daily points claimed in the last 30 days
}

func (s *Store) PlayerActivity(ctx context.Context, id string, now int64) (PlayerActivity, error) {
	var p PlayerActivity
	today := now / dayMs
	from := today - 29
	err := s.R.QueryRowContext(ctx, `SELECT u.id, u.name, u.email, u.status, u.points, u.created_at, COALESCE(i.name, ''),
		  (SELECT COUNT(*) FROM users f WHERE f.referred_by = u.id),
		  (SELECT COUNT(*) FROM users f WHERE f.referred_by = u.id AND f.referral_rewarded = 1),
		  COALESCE((SELECT rounds FROM scores WHERE period = 'a' AND bucket = 0 AND user_id = u.id), 0),
		  COALESCE((SELECT wins FROM scores WHERE period = 'a' AND bucket = 0 AND user_id = u.id), 0),
		  COALESCE((SELECT net FROM scores WHERE period = 'a' AND bucket = 0 AND user_id = u.id), 0),
		  MAX(COALESCE((SELECT MAX(ended_at) FROM visits WHERE user_id = u.id), 0),
		      COALESCE((SELECT MAX(at) FROM predictions WHERE user_id = u.id), 0)),
		  (SELECT COUNT(*) FROM ledger WHERE user_id = u.id AND kind = 'daily' AND at >= ?)
		FROM users u LEFT JOIN users i ON i.id = u.referred_by WHERE u.id = ?`, from*dayMs, id).Scan(
		&p.ID, &p.Name, &p.Email, &p.Status, &p.Points, &p.JoinedAt, &p.InvitedBy, &p.Invited, &p.InvitedPlayed,
		&p.Rounds, &p.Wins, &p.Net, &p.LastActiveAt, &p.DailyClaims)
	if err == sql.ErrNoRows {
		return p, ErrNotFound
	}
	if err != nil {
		return p, err
	}

	p.Days = make([]PlayerDay, 30)
	for i := range p.Days {
		p.Days[i].Day = from + int64(i)
	}
	at := func(day int64) *PlayerDay {
		if day < from || day > today {
			return nil
		}
		return &p.Days[day-from]
	}
	rows, err := s.R.QueryContext(ctx, `SELECT bucket, rounds, net FROM scores WHERE period = 'd' AND user_id = ? AND bucket >= ?`, id, from)
	if err != nil {
		return p, err
	}
	err = scanEach(rows, func() error {
		var d PlayerDay
		if err := rows.Scan(&d.Day, &d.Rounds, &d.Net); err != nil {
			return err
		}
		if x := at(d.Day); x != nil {
			x.Rounds, x.Net = d.Rounds, d.Net
		}
		return nil
	})
	if err != nil {
		return p, err
	}
	var visitMs int64
	rows, err = s.R.QueryContext(ctx, `SELECT started_at / 86400000, ended_at - started_at FROM visits WHERE user_id = ? AND started_at >= ?`, id, from*dayMs)
	if err != nil {
		return p, err
	}
	err = scanEach(rows, func() error {
		var day, ms int64
		if err := rows.Scan(&day, &ms); err != nil {
			return err
		}
		p.Visits++
		visitMs += ms
		if x := at(day); x != nil {
			x.AppMillis += ms
		}
		return nil
	})
	if err != nil {
		return p, err
	}
	if p.Visits > 0 {
		p.AvgVisitSec = float64(visitMs) / float64(p.Visits) / 1000
	}
	for _, d := range p.Days {
		if d.Rounds > 0 || d.AppMillis > 0 {
			p.ActiveDays++
		}
	}

	var played, last int
	err = s.R.QueryRowContext(ctx, `SELECT COALESCE(SUM(p.pick = 'up'), 0), COALESCE(SUM(p.pick = 'down'), 0), COALESCE(SUM(p.pick = 'pass'), 0),
		  COALESCE(SUM(p.pick != 'pass' AND r.locked_at - p.at <= 2000), 0)
		FROM predictions p JOIN rounds r ON r.id = p.round_id WHERE p.user_id = ? AND p.settled = 1`, id).Scan(&p.Up, &p.Down, &p.Pass, &last)
	if err != nil {
		return p, err
	}
	if played = p.Up + p.Down; played > 0 {
		p.LastSecond = float64(last) / float64(played)
	}
	err = s.R.QueryRowContext(ctx, `SELECT r.name FROM predictions p JOIN rooms r ON r.id = p.room_id
		WHERE p.user_id = ? AND p.pick != 'pass' GROUP BY r.id ORDER BY COUNT(*) DESC LIMIT 1`, id).Scan(&p.FavouriteRoom)
	if err != nil && err != sql.ErrNoRows {
		return p, err
	}
	return p, nil
}

// ── helpers ─────────────────────────────────────────────────────────────

func scanEach(rows *sql.Rows, fn func() error) error {
	defer rows.Close()
	for rows.Next() {
		if err := fn(); err != nil {
			return err
		}
	}
	return rows.Err()
}

// nullInt scans a SUM that is NULL over no rows as 0.
func nullInt(p *int) any { return &nullIntScanner{p} }

type nullIntScanner struct{ p *int }

func (n *nullIntScanner) Scan(v any) error {
	var x sql.NullInt64
	if err := x.Scan(v); err != nil {
		return err
	}
	*n.p = int(x.Int64)
	return nil
}
