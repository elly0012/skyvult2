package api

import (
	"context"
	"errors"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/elly0012/skyvult2/server/internal/store"
)

// ── Visits ──────────────────────────────────────────────────────────────
// The app keeps /ws/me open while a signed-in player has it open, so a visit runs from the
// first of their connections to the last one closing. A gap shorter than visitGap (a page
// reload, a flaky network) doesn't split it. Visits are written once a minute: one small
// transaction, never per connection.

const (
	visitGap   = 5 * time.Minute
	visitFlush = time.Minute
)

type presence struct {
	mu   sync.Mutex
	open map[string]*openVisit
}

type openVisit struct {
	start    int64
	lastSeen int64 // when the last connection closed
	conns    int
	dirty    bool
}

func newPresence() *presence { return &presence{open: map[string]*openVisit{}} }

func (p *presence) connect(userID string, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	v := p.open[userID]
	if v == nil {
		v = &openVisit{start: now.UnixMilli()}
		p.open[userID] = v
	}
	v.conns++
	v.dirty = true
}

// online is how many players have a live connection right now.
func (p *presence) online() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, v := range p.open {
		if v.conns > 0 {
			n++
		}
	}
	return n
}

func (p *presence) disconnect(userID string, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if v := p.open[userID]; v != nil && v.conns > 0 {
		v.conns--
		v.lastSeen = now.UnixMilli()
		v.dirty = true
	}
}

// take returns the visits to write now, and forgets ones that have ended. final ends them all.
func (p *presence) take(now time.Time, final bool) []store.Visit {
	p.mu.Lock()
	defer p.mu.Unlock()
	ms := now.UnixMilli()
	var out []store.Visit
	for id, v := range p.open {
		end := v.lastSeen
		if v.conns > 0 {
			end = ms
		}
		if v.conns > 0 || v.dirty {
			out = append(out, store.Visit{UserID: id, StartedAt: v.start, EndAt: max(end, v.start)})
			v.dirty = false
		}
		if final || (v.conns == 0 && ms-v.lastSeen >= visitGap.Milliseconds()) {
			delete(p.open, id)
		}
	}
	return out
}

// RunVisits writes visits once a minute until ctx ends, then writes the last of them.
func (s *Server) RunVisits(ctx context.Context) {
	t := time.NewTicker(visitFlush)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			// Shutting down: everyone's visit ends now.
			done, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			if err := s.store.SaveVisits(done, s.visits.take(s.now(), true)); err != nil {
				s.log.Error("save visits", "err", err)
			}
			cancel()
			return
		case <-t.C:
			if err := s.store.SaveVisits(ctx, s.visits.take(s.now(), false)); err != nil {
				s.log.Error("save visits", "err", err)
			}
		}
	}
}

// ── Insights ────────────────────────────────────────────────────────────

const insightsTTL = time.Minute

type insightsCache struct {
	mu  sync.Mutex
	at  time.Time
	out *insightsOut
}

type rateOut struct {
	Rate float64 `json:"rate"`
	Of   int     `json:"of"`
}

type dayOut struct {
	Day        int64   `json:"day"` // epoch ms, midnight GMT
	Active     int     `json:"active"`
	New        int     `json:"new"`
	Rounds     int     `json:"rounds"`
	AppMinutes float64 `json:"appMinutes"`
}

type cohortOut struct {
	WeekStart int64      `json:"weekStart"`
	Size      int        `json:"size"`
	Weeks     []*float64 `json:"weeks"` // null while that week isn't over
}

type funnelOut struct {
	Step  string `json:"step"`
	Count int    `json:"count"`
}

type roomUseOut struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Rounds int    `json:"rounds"`
	Picks  int    `json:"picks"`
}

type flagOut struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	ActiveDays int    `json:"activeDays,omitempty"`
	LastActive int64  `json:"lastActive"`
	Minutes    int    `json:"minutes,omitempty"`
}

type insightsOut struct {
	GeneratedAt int64 `json:"generatedAt"`
	Active      struct {
		Today      int     `json:"today"`
		Week       int     `json:"week"`
		Month      int     `json:"month"`
		Stickiness float64 `json:"stickiness"` // average daily active ÷ monthly active
	} `json:"active"`
	Daily     []dayOut `json:"daily"`
	Retention struct {
		D1      rateOut     `json:"d1"`
		D7      rateOut     `json:"d7"`
		D30     rateOut     `json:"d30"`
		Cohorts []cohortOut `json:"cohorts"`
	} `json:"retention"`
	Funnel    []funnelOut `json:"funnel"`
	Hours     [7][24]int  `json:"hours"`
	Behaviour struct {
		Sample         int     `json:"sample"`
		Up             int     `json:"up"`
		Down           int     `json:"down"`
		Pass           int     `json:"pass"`
		LastSecond     float64 `json:"lastSecond"`
		DecisionSec    float64 `json:"decisionSec"`
		WinRate        float64 `json:"winRate"`
		AgainAfterWin  float64 `json:"againAfterWin"`
		AgainAfterLoss float64 `json:"againAfterLoss"`
		AgainAfterPass float64 `json:"againAfterPass"`
	} `json:"behaviour"`
	Time struct {
		Visits          int     `json:"visits"`
		Players         int     `json:"players"`
		MinutesPerDay   float64 `json:"minutesPerDay"`
		MedianVisitMins float64 `json:"medianVisitMinutes"`
		Lengths         []int   `json:"lengths"`
	} `json:"time"`
	OutOfPoints int          `json:"outOfPoints"`
	Rooms       []roomUseOut `json:"rooms"`
	Slipping    []flagOut    `json:"slipping"`
	LongPlay    []flagOut    `json:"longPlay"`
	Progress    progressOut  `json:"progress"`
}

type countOut struct {
	Label   string `json:"label"`
	Players int    `json:"players"`
}

type missionDayOut struct {
	Day int64 `json:"day"` // epoch ms
	Any int   `json:"any"` // players who finished at least one mission
	All int   `json:"all"` // ... all of them
}

type missionOut struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Days  int    `json:"days"`  // days it was set
	Tried int    `json:"tried"` // player-days with progress
	Done  int    `json:"done"`  // player-days finished
}

type tierOut struct {
	Tier     string `json:"tier"`
	Players  int    `json:"players"`
	ThisWeek int    `json:"thisWeek"`
}

type movesOut struct {
	Up   int `json:"up"`
	Stay int `json:"stay"`
	Down int `json:"down"`
}

// progressOut: XP and levels, streaks, daily missions and weekly leagues.
type progressOut struct {
	Players      int             `json:"players"` // have made at least one call
	Levels       []countOut      `json:"levels"`
	StreakBadges []countOut      `json:"streakBadges"`
	CappedToday  int             `json:"cappedToday"` // reached the daily XP cap today
	MissionDays  []missionDayOut `json:"missionDays"`
	Missions     []missionOut    `json:"missions"`
	FullSetDays  int             `json:"fullSetDays"`
	Tiers        []tierOut       `json:"tiers"`
	LeagueGroups int             `json:"leagueGroups"`
	LastWeek     movesOut        `json:"lastWeek"`
}

func progressJSON(p store.ProgressInsights) progressOut {
	const day = 86_400_000
	o := progressOut{Players: p.Players, CappedToday: p.CappedToday, FullSetDays: p.FullSetDays, LeagueGroups: p.LeagueGroups,
		Levels: []countOut{}, StreakBadges: []countOut{}, MissionDays: []missionDayOut{}, Missions: []missionOut{}, Tiers: []tierOut{},
		LastWeek: movesOut{p.LastWeek[0], p.LastWeek[1], p.LastWeek[2]}}
	for _, c := range p.Levels {
		o.Levels = append(o.Levels, countOut(c))
	}
	for _, c := range p.StreakBadges {
		o.StreakBadges = append(o.StreakBadges, countOut(c))
	}
	for _, d := range p.MissionDays {
		o.MissionDays = append(o.MissionDays, missionDayOut{d.Day * day, d.Any, d.All})
	}
	for _, m := range p.Missions {
		o.Missions = append(o.Missions, missionOut{m.ID, m.Title, m.Days, m.Tried, m.Done})
	}
	for _, t := range p.Tiers {
		o.Tiers = append(o.Tiers, tierOut{t.Tier, t.Players, t.ThisWeek})
	}
	return o
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round3(v float64) float64 { return math.Round(v*1000) / 1000 }

func (s *Server) adminInsights(w http.ResponseWriter, r *http.Request, _ *store.User) {
	c := &s.insights
	c.mu.Lock() // also makes concurrent requests share one computation
	defer c.mu.Unlock()
	now := s.now()
	if c.out == nil || now.Sub(c.at) >= insightsTTL || r.URL.Query().Has("fresh") {
		in, err := s.store.Insights(r.Context(), now.UnixMilli())
		if err != nil {
			s.internal(w, r, err)
			return
		}
		c.out, c.at = insightsJSON(in, now), now
	}
	writeJSON(w, 200, c.out)
}

func insightsJSON(in store.Insights, now time.Time) *insightsOut {
	const day = 86_400_000
	o := &insightsOut{GeneratedAt: now.UnixMilli(), Daily: []dayOut{}, Funnel: []funnelOut{}, Rooms: []roomUseOut{}}
	o.Retention.Cohorts = []cohortOut{}
	o.Active.Today, o.Active.Week, o.Active.Month = in.Active1, in.Active7, in.Active30
	var sum int
	for _, d := range in.Daily {
		sum += d.Active
		o.Daily = append(o.Daily, dayOut{d.Day * day, d.Active, d.New, d.Rounds, round1(float64(d.AppMillis) / 60_000)})
	}
	if in.Active30 > 0 {
		o.Active.Stickiness = round3(float64(sum) / float64(len(in.Daily)) / float64(in.Active30))
	}
	rate := func(r store.Rate) rateOut { return rateOut{round3(r.Rate), r.Of} }
	o.Retention.D1, o.Retention.D7, o.Retention.D30 = rate(in.D1), rate(in.D7), rate(in.D30)
	for _, c := range in.Cohorts {
		weeks := make([]*float64, len(c.Weeks))
		for i, w := range c.Weeks {
			if w != nil {
				v := round3(*w)
				weeks[i] = &v
			}
		}
		o.Retention.Cohorts = append(o.Retention.Cohorts, cohortOut{c.WeekStart * day, c.Size, weeks})
	}
	for _, f := range in.Funnel {
		o.Funnel = append(o.Funnel, funnelOut{f.Step, f.Count})
	}
	o.Hours = in.Hours
	b, p := &o.Behaviour, in.Picks
	b.Sample, b.Up, b.Down, b.Pass = p.Sample, p.Up, p.Down, p.Pass
	b.LastSecond, b.DecisionSec, b.WinRate = round3(p.LastSecond), round1(p.DecisionSec), round3(p.WinRate)
	b.AgainAfterWin, b.AgainAfterLoss, b.AgainAfterPass = round3(p.AgainAfterWin), round3(p.AgainAfterLoss), round3(p.AgainAfterPass)
	t := &o.Time
	t.Visits, t.Players, t.Lengths = in.Visits.Visits, in.Visits.Players, in.Visits.Lengths
	t.MinutesPerDay, t.MedianVisitMins = round1(in.Visits.AvgMinutes), round1(in.Visits.MedianVisitSec/60)
	o.OutOfPoints = in.OutOfPoints
	for _, r := range in.Rooms {
		o.Rooms = append(o.Rooms, roomUseOut{r.RoomID, r.Name, r.Rounds, r.Picks})
	}
	flags := func(fs []store.PlayerFlag) []flagOut {
		out := make([]flagOut, 0, len(fs))
		for _, f := range fs {
			out = append(out, flagOut{f.ID, f.Name, f.ActiveDays, f.LastActive, f.Minutes})
		}
		return out
	}
	o.Slipping, o.LongPlay = flags(in.Slipping), flags(in.LongPlay)
	o.Progress = progressJSON(in.Progress)
	return o
}

func (s *Server) adminPlayerActivity(w http.ResponseWriter, r *http.Request, _ *store.User) {
	const day = 86_400_000
	p, err := s.store.PlayerActivity(r.Context(), r.PathValue("id"), s.now().UnixMilli())
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, 404, "Player not found")
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	type playerDay struct {
		Day        int64   `json:"day"`
		Rounds     int     `json:"rounds"`
		Net        float64 `json:"net"`
		AppMinutes float64 `json:"appMinutes"`
	}
	days := make([]playerDay, len(p.Days))
	for i, d := range p.Days {
		days[i] = playerDay{d.Day * day, d.Rounds, pts(d.Net), round1(float64(d.AppMillis) / 60_000)}
	}
	pr, err := s.store.PlayerProgress(r.Context(), p.ID, s.now().UnixMilli())
	if err != nil {
		s.internal(w, r, err)
		return
	}
	winRate := 0.0
	if p.Rounds > 0 {
		winRate = round3(float64(p.Wins) / float64(p.Rounds))
	}
	writeJSON(w, 200, map[string]any{
		"id": p.ID, "name": p.Name, "email": p.Email, "status": p.Status, "points": pts(p.Points),
		"joinedAt": p.JoinedAt, "lastActiveAt": p.LastActiveAt, "days": days,
		"activeDays": p.ActiveDays, "visits": p.Visits, "avgVisitMinutes": round1(p.AvgVisitSec / 60),
		"rounds": p.Rounds, "winRate": winRate, "net": pts(p.Net),
		"picks":      map[string]int{"up": p.Up, "down": p.Down, "pass": p.Pass},
		"lastSecond": round3(p.LastSecond), "favouriteRoom": p.FavouriteRoom,
		"invitedBy": p.InvitedBy, "invited": p.Invited, "invitedPlayed": p.InvitedPlayed, "dailyClaims": p.DailyClaims,
		"progress": map[string]any{
			"xp": pr.XP, "xpToday": pr.XPToday, "level": pr.Level, "streak": pr.Streak, "bestStreak": pr.BestStreak,
			"tier": pr.Tier, "leagueRank": pr.LeagueRank, "leagueSize": pr.LeagueN, "leagueScore": round1(pr.LeagueScore * 100),
			"missionsDone7": pr.MissionsDone7, "fullSetDays": pr.FullSetDays,
		},
	})
}
