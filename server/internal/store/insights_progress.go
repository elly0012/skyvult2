package store

import (
	"context"
	"strconv"
)

// Progress insights: XP and levels, streaks, daily missions and weekly leagues.

type CountBy struct {
	Label   string
	Players int
}

type MissionDayStat struct {
	Day      int64 // GMT day number
	Any, All int   // players who finished at least one mission / all of the day's missions
}

type MissionStat struct {
	ID, Title string
	Days      int // days it was set, in the window
	Tried     int // player-days with any progress
	Done      int // player-days finished
}

type LeagueTierStat struct {
	Tier     string
	Players  int // players at this tier (anyone who has made a call)
	ThisWeek int // of them, in this week's league
}

type ProgressInsights struct {
	Players      int       // players who have made at least one call
	Levels       []CountBy // players by level band
	StreakBadges []CountBy // players holding each streak badge
	CappedToday  int       // reached the daily XP cap today: a long-play signal
	MissionDays  []MissionDayStat
	Missions     []MissionStat
	FullSetDays  int // player-days with all missions done, in the window
	Tiers        []LeagueTierStat
	LeagueGroups int    // groups this week
	LastWeek     [3]int // last week's moves: up, stay, down
}

const missionWindow = 14 // days

var levelBands = []struct {
	Label  string
	Lo, Hi int
}{{"1", 1, 1}, {"2–3", 2, 3}, {"4–6", 4, 6}, {"7–10", 7, 10}, {"11–20", 11, 20}, {"21+", 21, 1 << 30}}

func (s *Store) insightsProgress(ctx context.Context, in *Insights, now int64) error {
	p := &in.Progress
	today := now / dayMs

	// Levels come from XP, worked out here (the curve is in Go, not SQL).
	for _, b := range levelBands {
		p.Levels = append(p.Levels, CountBy{Label: b.Label})
	}
	rows, err := s.R.QueryContext(ctx, `SELECT xp, xp_day, xp_today FROM users WHERE xp > 0`)
	if err != nil {
		return err
	}
	err = scanEach(rows, func() error {
		var xp, day, xpToday int64
		if err := rows.Scan(&xp, &day, &xpToday); err != nil {
			return err
		}
		p.Players++
		lv, _, _ := Level(xp)
		for i, b := range levelBands {
			if lv >= b.Lo && lv <= b.Hi {
				p.Levels[i].Players++
			}
		}
		if day == today && xpToday >= XPDailyCap {
			p.CappedToday++
		}
		return nil
	})
	if err != nil {
		return err
	}

	for _, b := range StreakBadges {
		var n int
		if err := s.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM users u WHERE EXISTS (SELECT 1 FROM json_each(u.badges) WHERE value = ?)`, b.Title).Scan(&n); err != nil {
			return err
		}
		p.StreakBadges = append(p.StreakBadges, CountBy{Label: b.Title, Players: n})
	}

	// Missions, last missionWindow days (today included).
	from := today - missionWindow + 1
	byDay := map[int64]*MissionDayStat{}
	for d := from; d <= today; d++ {
		p.MissionDays = append(p.MissionDays, MissionDayStat{Day: d})
	}
	for i := range p.MissionDays {
		byDay[p.MissionDays[i].Day] = &p.MissionDays[i]
	}
	stats := map[string]*MissionStat{}
	var order []string
	for d := from; d <= today; d++ {
		for _, m := range MissionsFor(d) {
			if stats[m.ID] == nil {
				stats[m.ID] = &MissionStat{ID: m.ID, Title: m.Title}
				order = append(order, m.ID)
			}
			stats[m.ID].Days++
		}
	}
	rows, err = s.R.QueryContext(ctx, `SELECT day, mission, COUNT(*), SUM(done) FROM missions WHERE day >= ? GROUP BY day, mission`, from)
	if err != nil {
		return err
	}
	err = scanEach(rows, func() error {
		var day int64
		var id string
		var tried, done int
		if err := rows.Scan(&day, &id, &tried, &done); err != nil {
			return err
		}
		if st := stats[id]; st != nil {
			st.Tried += tried
			st.Done += done
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, id := range order {
		p.Missions = append(p.Missions, *stats[id])
	}
	rows, err = s.R.QueryContext(ctx, `SELECT day, COUNT(*), SUM(n >= 3) FROM
		  (SELECT day, user_id, COUNT(*) AS n FROM missions WHERE day >= ? AND done = 1 GROUP BY day, user_id)
		GROUP BY day`, from)
	if err != nil {
		return err
	}
	err = scanEach(rows, func() error {
		var day int64
		var anyN, all int
		if err := rows.Scan(&day, &anyN, &all); err != nil {
			return err
		}
		if d := byDay[day]; d != nil {
			d.Any, d.All = anyN, all
			p.FullSetDays += all
		}
		return nil
	})
	if err != nil {
		return err
	}

	// Leagues.
	week := LeagueWeek(now)
	for _, t := range LeagueTiers {
		p.Tiers = append(p.Tiers, LeagueTierStat{Tier: t})
	}
	rows, err = s.R.QueryContext(ctx, `SELECT u.league_tier, COUNT(*), COUNT(m.user_id) FROM users u
		LEFT JOIN league_members m ON m.user_id = u.id AND m.week = ?
		WHERE u.xp > 0 GROUP BY u.league_tier`, week)
	if err != nil {
		return err
	}
	err = scanEach(rows, func() error {
		var tier, n, thisWeek int
		if err := rows.Scan(&tier, &n, &thisWeek); err != nil {
			return err
		}
		if tier >= 0 && tier < len(p.Tiers) {
			p.Tiers[tier].Players, p.Tiers[tier].ThisWeek = n, thisWeek
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := s.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT DISTINCT tier, grp FROM league_members WHERE week = ?)`, week).Scan(&p.LeagueGroups); err != nil {
		return err
	}
	rows, err = s.R.QueryContext(ctx, `SELECT move, COUNT(*) FROM league_members WHERE week = ? AND move IS NOT NULL GROUP BY move`, week-1)
	if err != nil {
		return err
	}
	return scanEach(rows, func() error {
		var move string
		var n int
		if err := rows.Scan(&move, &n); err != nil {
			return err
		}
		switch move {
		case "up":
			p.LastWeek[0] = n
		case "stay":
			p.LastWeek[1] = n
		case "down":
			p.LastWeek[2] = n
		}
		return nil
	})
}

// PlayerProgress is one player's XP, missions and league, for the admin player sheet.
type PlayerProgress struct {
	XP, XPToday         int64
	Level               int
	Streak, BestStreak  int
	Tier                string
	LeagueRank, LeagueN int // this week; 0 if not in it
	LeagueScore         float64
	MissionsDone7       int // missions finished in the last 7 days
	FullSetDays         int // all time
}

func (s *Store) PlayerProgress(ctx context.Context, id string, now int64) (PlayerProgress, error) {
	var p PlayerProgress
	var tier int
	var xpDay int64
	err := s.R.QueryRowContext(ctx, `SELECT xp, xp_day, xp_today, streak, best_streak, league_tier,
		  (SELECT COUNT(*) FROM missions WHERE user_id = u.id AND done = 1 AND day > ?),
		  (SELECT COUNT(*) FROM (SELECT day FROM missions WHERE user_id = u.id AND done = 1 GROUP BY day HAVING COUNT(*) >= 3))
		FROM users u WHERE id = ?`, now/dayMs-7, id).Scan(&p.XP, &xpDay, &p.XPToday, &p.Streak, &p.BestStreak, &tier, &p.MissionsDone7, &p.FullSetDays)
	if err != nil {
		return p, err
	}
	if xpDay != now/dayMs {
		p.XPToday = 0
	}
	p.Level, _, _ = Level(p.XP)
	if tier < 0 || tier >= len(LeagueTiers) {
		p.Tier = strconv.Itoa(tier)
	} else {
		p.Tier = LeagueTiers[tier]
	}
	g, err := s.LeagueFor(ctx, id, LeagueWeek(now))
	if err != nil || g == nil {
		return p, err
	}
	p.Tier, p.LeagueN = LeagueTiers[g.Tier], len(g.Rows)
	for _, r := range g.Rows {
		if r.UserID == id {
			p.LeagueRank, p.LeagueScore = r.Rank, r.Score
		}
	}
	return p, nil
}
