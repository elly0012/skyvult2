package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"
)

// XP and levels. XP has no value: it can't be spent and never becomes points.
// A call (an up/down pick that settles) earns XPPerCall, plus XPPerWin when right. Only the
// first XPDailyCap XP of each GMT day count, so marathon sessions don't race ahead.
// Reaching level n+1 from n takes 50·n^1.5 XP: level 10 is about a month of casual play
// (15 calls a day) or a week of regular play (60 a day).
const (
	XPPerCall  = 10
	XPPerWin   = 5
	XPDailyCap = 1500 // about 100 calls
)

// StreakBadges are earned for right calls in a row. A flat round neither breaks nor extends
// a streak; passing doesn't touch it.
var StreakBadges = []struct {
	N     int
	Title string
}{{3, "3 in a row"}, {5, "5 in a row"}, {7, "7 in a row"}, {10, "10 in a row"}}

// XPToNext is the XP needed to go from level n to n+1.
func XPToNext(n int) int64 { return int64(math.Round(50 * math.Pow(float64(n), 1.5))) }

// Level works out the level for a total of XP, the XP into it, and the XP it takes.
func Level(xp int64) (level int, into, need int64) {
	level, into = 1, xp
	for into >= XPToNext(level) {
		into -= XPToNext(level)
		level++
	}
	return level, into, XPToNext(level)
}

// Call is one settled up/down pick: result is +1 right, -1 wrong, 0 flat.
type Call struct {
	XP        int64 // XP gained (after the daily cap)
	Streak    int
	NewBadges []string
	LevelUp   int // the new level, or 0
}

// RecordCall adds a settled call's XP and updates the right-calls streak and its badges.
func RecordCall(ctx context.Context, tx *sql.Tx, userID string, result int, now int64) (Call, error) {
	var xp, xpDay, xpToday int64
	var streak, best int
	if err := tx.QueryRowContext(ctx, `SELECT xp, xp_day, xp_today, streak, best_streak FROM users WHERE id = ?`, userID).
		Scan(&xp, &xpDay, &xpToday, &streak, &best); err != nil {
		return Call{}, fmt.Errorf("record call %s: %w", userID, err)
	}
	day := now / 86_400_000
	if xpDay != day {
		xpDay, xpToday = day, 0
	}
	gain := int64(XPPerCall)
	if result > 0 {
		gain += XPPerWin
	}
	gain = max(0, min(gain, XPDailyCap-xpToday))
	before, _, _ := Level(xp)
	xp += gain
	xpToday += gain
	switch {
	case result > 0:
		streak++
	case result < 0:
		streak = 0
	}
	best = max(best, streak)
	if _, err := tx.ExecContext(ctx, `UPDATE users SET xp = ?, xp_day = ?, xp_today = ?, streak = ?, best_streak = ? WHERE id = ?`,
		xp, xpDay, xpToday, streak, best, userID); err != nil {
		return Call{}, err
	}
	c := Call{XP: gain, Streak: streak}
	if after, _, _ := Level(xp); after > before {
		c.LevelUp = after
	}
	for _, b := range StreakBadges {
		if streak == b.N {
			if added, err := AddBadge(ctx, tx, userID, b.Title); err != nil {
				return c, err
			} else if added {
				c.NewBadges = append(c.NewBadges, b.Title)
			}
		}
	}
	return c, nil
}
