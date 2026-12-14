package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/elly0012/skyvult2/server/internal/game"
	"github.com/elly0012/skyvult2/server/internal/store"
)

const (
	leaderboardSize = 100
	// Finished tournaments stay listed this long.
	showFinishedFor = 7 * 24 * time.Hour
	// Prizes wait for the last picks of the window to settle.
	awardDelay = game.OpenFor + game.LockedFor + 5*time.Second
)

type leaderEntry struct {
	Rank    int     `json:"rank"`
	UserID  string  `json:"userId"`
	Name    string  `json:"name"`
	Score   float64 `json:"score"`
	WinRate float64 `json:"winRate"`
	Rounds  int     `json:"rounds"`
	IsMe    bool    `json:"isMe"`
	Country string  `json:"country,omitempty"`
}

func better(a, b store.Score) bool {
	if a.Net != b.Net {
		return a.Net > b.Net
	}
	return a.Rounds > b.Rounds
}

// rank numbers the rows and keeps the top `size` plus the caller, wherever they are.
func rank(rows []store.Score, meID string, size int) []leaderEntry {
	out := []leaderEntry{}
	for i, r := range rows {
		isMe := meID != "" && r.UserID == meID
		if i >= size && !isMe {
			continue
		}
		var rate float64
		if r.Rounds > 0 {
			rate = float64(r.Wins) / float64(r.Rounds)
		}
		out = append(out, leaderEntry{Rank: i + 1, UserID: r.UserID, Name: r.Name, Score: pts(r.Net), WinRate: rate, Rounds: r.Rounds, IsMe: isMe, Country: r.Country})
	}
	return out
}

// withPlayer puts the caller in the list (with their zero score) if they haven't played in the window.
func withPlayer(rows []store.Score, me store.Score) []store.Score {
	for _, r := range rows {
		if r.UserID == me.UserID {
			return rows
		}
	}
	at := len(rows)
	for i, r := range rows {
		if better(me, r) {
			at = i
			break
		}
	}
	return slices.Insert(rows, at, me)
}

// GET /api/leaderboard?period=day|week|all — net points won over the last 24 h / 7 days / ever.
// Works signed out; signed in, the caller is always included with isMe.
func (s *Server) leaderboard(w http.ResponseWriter, r *http.Request) {
	now := s.now().UnixMilli()
	window := r.URL.Query().Get("period")
	switch window {
	case "day", "week", "all":
	case "":
		window = "all"
	default:
		writeError(w, 400, "Period must be day, week or all")
		return
	}
	rows, err := s.boards.get(r.Context(), window, s.now(), func() ([]store.Score, error) {
		return s.store.Leaderboard(r.Context(), window, now)
	})
	if err != nil {
		s.internal(w, r, err)
		return
	}
	var meID string
	if u, err := s.currentUser(r); err == nil && u.Status == "active" {
		meID = u.ID
		me, err := s.store.PlayerScore(r.Context(), u.ID, window, now) // always fresh: your own line
		if err != nil {
			s.internal(w, r, err)
			return
		}
		rows = withPlayer(rows, me)
	}
	writeJSON(w, 200, rank(rows, meID, leaderboardSize))
}

// boardCache keeps each leaderboard window for a few seconds: one query serves everyone
// asking in that time, and only one request recomputes it (the others wait for that result).
type boardCache struct {
	ttl time.Duration
	mu  sync.Mutex
	by  map[string]*boardEntry
}

type boardEntry struct {
	mu   sync.Mutex
	at   time.Time
	rows []store.Score
}

func (c *boardCache) get(ctx context.Context, window string, now time.Time, load func() ([]store.Score, error)) ([]store.Score, error) {
	if c.ttl <= 0 {
		return load()
	}
	c.mu.Lock()
	if c.by == nil {
		c.by = map[string]*boardEntry{}
	}
	e := c.by[window]
	if e == nil {
		e = &boardEntry{}
		c.by[window] = e
	}
	c.mu.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.rows != nil && now.Sub(e.at) < c.ttl {
		return e.rows, nil
	}
	rows, err := load()
	if err != nil {
		return nil, err
	}
	e.rows, e.at = rows, now
	return rows, nil
}

// ── Tournaments: free entry, badge prizes only (API.md) ──────────────────

type tournamentOut struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Status      string   `json:"status"`
	StartsAt    int64    `json:"startsAt"`
	EndsAt      int64    `json:"endsAt"`
	RoomID      string   `json:"roomId"`
	Players     int      `json:"players"`
	MaxPlayers  int      `json:"maxPlayers"`
	Joined      bool     `json:"joined"`
	Prizes      []string `json:"prizes"`
}

func statusAt(t *store.Tournament, now int64) string {
	switch {
	case now < t.StartsAt:
		return "upcoming"
	case now < t.EndsAt:
		return "live"
	default:
		return "finished"
	}
}

func tournamentJSON(t *store.Tournament, now int64) tournamentOut {
	return tournamentOut{t.ID, t.Name, t.Description, statusAt(t, now), t.StartsAt, t.EndsAt, t.RoomID, t.Players, t.MaxPlayers, t.Joined, t.Prizes}
}

func (s *Server) callerID(r *http.Request) string {
	if u, err := s.currentUser(r); err == nil {
		return u.ID
	}
	return ""
}

// Live first, then upcoming (soonest first), then recently finished (latest first).
func (s *Server) listTournaments(w http.ResponseWriter, r *http.Request) {
	now := s.now()
	list, err := s.store.Tournaments(r.Context(), s.callerID(r), now.Add(-showFinishedFor).UnixMilli())
	if err != nil {
		s.internal(w, r, err)
		return
	}
	ms := now.UnixMilli()
	order := map[string]int{"live": 0, "upcoming": 1, "finished": 2}
	slices.SortStableFunc(list, func(a, b *store.Tournament) int {
		sa, sb := statusAt(a, ms), statusAt(b, ms)
		if sa != sb {
			return order[sa] - order[sb]
		}
		if sa == "finished" {
			return int(b.EndsAt - a.EndsAt)
		}
		return int(a.StartsAt - b.StartsAt)
	})
	out := make([]tournamentOut, len(list))
	for i, t := range list {
		out[i] = tournamentJSON(t, ms)
	}
	writeJSON(w, 200, out)
}

func (s *Server) joinTournament(w http.ResponseWriter, r *http.Request, u *store.User) {
	if u.Status != "active" {
		writeError(w, 403, "Your account is suspended")
		return
	}
	t, err := s.store.TournamentByID(r.Context(), r.PathValue("id"), u.ID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, 404, "Tournament not found")
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	now := s.now().UnixMilli()
	if statusAt(t, now) == "finished" {
		writeError(w, 409, "This tournament has finished")
		return
	}
	switch err := s.store.JoinTournament(r.Context(), t.ID, u.ID, now); {
	case errors.Is(err, store.ErrFull):
		writeError(w, 409, "This tournament is full")
	case err != nil:
		s.internal(w, r, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) standings(w http.ResponseWriter, r *http.Request) {
	meID := s.callerID(r)
	t, err := s.store.TournamentByID(r.Context(), r.PathValue("id"), meID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, 404, "Tournament not found")
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	rows, err := s.store.Standings(r.Context(), t)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, 200, rank(rows, meID, leaderboardSize))
}

// POST /api/admin/tournaments
func (s *Server) createTournament(w http.ResponseWriter, r *http.Request, admin *store.User) {
	var in struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		RoomID      string   `json:"roomId"`
		StartsAt    int64    `json:"startsAt"`
		EndsAt      int64    `json:"endsAt"`
		MaxPlayers  int      `json:"maxPlayers"`
		Prizes      []string `json:"prizes"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	desc := strings.TrimSpace(in.Description)
	var prizes []string
	for _, p := range in.Prizes {
		if p = strings.TrimSpace(p); p != "" {
			prizes = append(prizes, p)
		}
	}
	tooLong := slices.ContainsFunc(prizes, func(p string) bool { return utf8.RuneCountInString(p) > 40 })
	switch {
	case utf8.RuneCountInString(name) < 3:
		writeError(w, 400, "Give the tournament a name")
		return
	case utf8.RuneCountInString(name) > 60:
		writeError(w, 400, "Keep the name under 60 characters")
		return
	case utf8.RuneCountInString(desc) > 300:
		writeError(w, 400, "Keep the description under 300 characters")
		return
	case !s.engine.HasRoom(in.RoomID):
		writeError(w, 400, "Pick a room")
		return
	case in.StartsAt <= 0 || !(in.EndsAt > in.StartsAt):
		writeError(w, 400, "The end must be after the start")
		return
	case in.EndsAt-in.StartsAt > (31 * 24 * time.Hour).Milliseconds():
		writeError(w, 400, "A tournament can last at most a month")
		return
	case in.EndsAt <= s.now().UnixMilli():
		writeError(w, 400, "That tournament would already be over")
		return
	case in.MaxPlayers < 2:
		writeError(w, 400, "Allow at least 2 players")
		return
	case in.MaxPlayers > 100000:
		writeError(w, 400, "That's too many players")
		return
	case len(prizes) > 10 || tooLong:
		writeError(w, 400, "Up to 10 prize badges, 40 characters each")
		return
	}
	if prizes == nil {
		prizes = []string{}
	}
	t := &store.Tournament{ID: store.NewID("t"), Name: name, Description: desc, RoomID: in.RoomID,
		StartsAt: in.StartsAt, EndsAt: in.EndsAt, MaxPlayers: in.MaxPlayers, Prizes: prizes}
	if err := s.store.CreateTournament(r.Context(), t, admin.ID, s.now().UnixMilli()); err != nil {
		s.internal(w, r, err)
		return
	}
	s.audit(admin, "create tournament", t.ID)
	w.WriteHeader(http.StatusNoContent)
}

// RunAwards gives finished tournaments' badge prizes (1st, 2nd, 3rd…) until ctx ends.
func (s *Server) RunAwards(ctx context.Context) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		if err := s.AwardFinished(ctx); err != nil && ctx.Err() == nil {
			s.log.Error("award tournaments", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// AwardFinished awards every tournament that has ended and whose last rounds have settled.
// Only players who played at least one round in it can win a badge.
func (s *Server) AwardFinished(ctx context.Context) error {
	list, err := s.store.TournamentsToAward(ctx, s.now().Add(-awardDelay).UnixMilli())
	if err != nil {
		return err
	}
	for _, t := range list {
		rows, err := s.store.Standings(ctx, t)
		if err != nil {
			return err
		}
		winners := map[string]string{}
		var ids []string
		for _, row := range rows {
			if len(winners) == len(t.Prizes) {
				break
			}
			if row.Rounds == 0 {
				continue
			}
			winners[row.UserID] = t.Prizes[len(winners)]
			ids = append(ids, row.UserID)
		}
		if err := s.store.AwardTournament(ctx, t.ID, winners); err != nil {
			return err
		}
		s.log.Info("tournament awarded", "tournament", t.ID, "winners", len(winners))
		s.pushUsers(ids)
	}
	return nil
}

// ── Admin ────────────────────────────────────────────────────────────────

// admin wraps a handler that only admins may call. The role is checked here on the server,
// whatever the UI shows.
func (s *Server) admin(h func(http.ResponseWriter, *http.Request, *store.User)) http.HandlerFunc {
	return s.auth(func(w http.ResponseWriter, r *http.Request, u *store.User) {
		if u.Role != "admin" || u.Status != "active" {
			s.log.Warn("admin endpoint refused", "user", u.ID, "path", r.URL.Path)
			writeError(w, http.StatusForbidden, "Admins only")
			return
		}
		h(w, r, u)
	})
}

// audit records who did what (API.md: "log who did what").
func (s *Server) audit(admin *store.User, action, target string) {
	s.log.Info("admin action", "admin", admin.ID, "action", action, "target", target)
}
