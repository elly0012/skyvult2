package api

import (
	"context"
	"math"
	"net/http"
	"time"

	"github.com/elly0012/skyvult2/server/internal/store"
)

type leagueRowOut struct {
	Rank   int     `json:"rank"`
	UserID string  `json:"userId"`
	Name   string  `json:"name"`
	Avatar string  `json:"avatar"`
	Calls  int     `json:"calls"`
	Right  int     `json:"right"`
	Score  float64 `json:"score"` // 0–100, one decimal
	Zone   string  `json:"zone"`  // up | stay | down if the week ended now
	IsMe   bool    `json:"isMe"`
}

type leagueResultOut struct {
	Tier string `json:"tier"`
	Rank int    `json:"rank"`
	Size int    `json:"size"`
	Move string `json:"move"`
}

// getLeague: the player's league this week (or how to join it), and how last week went.
func (s *Server) getLeague(w http.ResponseWriter, r *http.Request, u *store.User) {
	ctx := r.Context()
	now := s.now().UnixMilli()
	week := store.LeagueWeek(now)
	group, err := s.store.LeagueFor(ctx, u.ID, week)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	tier, err := s.store.LeagueTier(ctx, u.ID)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	rows := []leagueRowOut{}
	if group != nil {
		tier = group.Tier
		for _, g := range group.Rows {
			rows = append(rows, leagueRowOut{Rank: g.Rank, UserID: g.UserID, Name: g.Name, Avatar: g.Avatar, Calls: g.Calls, Right: g.Right,
				Score: math.Round(g.Score*1000) / 10, Zone: g.Zone, IsMe: g.UserID == u.ID})
		}
	}
	var last *leagueResultOut
	if res, err := s.store.LastLeagueResult(ctx, u.ID); err != nil {
		s.internal(w, r, err)
		return
	} else if res != nil && res.Week == week-1 {
		last = &leagueResultOut{Tier: store.LeagueTiers[res.Tier], Rank: res.Rank, Size: res.Size, Move: res.Move}
	}
	writeJSON(w, 200, map[string]any{
		"endsAt":    store.LeagueWeekStart(week + 1),
		"tier":      store.LeagueTiers[tier],
		"tierIndex": tier,
		"tiers":     store.LeagueTiers,
		"joined":    group != nil,
		"minCalls":  store.LeagueMinCalls,
		"size":      store.LeagueSize,
		"rows":      rows,
		"last":      last,
	})
}

// RunLeagues closes each week's leagues shortly after Monday 00:00 GMT (and any missed while
// the server was down). It waits a minute so the week's last rounds have settled.
func (s *Server) RunLeagues(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		if n, err := s.store.CloseLeagueWeeks(ctx, s.now().Add(-time.Minute).UnixMilli()); err != nil && ctx.Err() == nil {
			s.log.Error("close leagues", "err", err)
		} else if n > 0 {
			s.log.Info("leagues closed", "weeks", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
