package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/elly0012/skyvult2/server/internal/game"
	"github.com/elly0012/skyvult2/server/internal/store"
)

const dailyPoints = 2000 // 20 pts, once per 24 h

func pts(c int64) float64 { return float64(c) / 100 }

type userOut struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Email        string   `json:"email"`
	Points       float64  `json:"points"`
	Role         string   `json:"role"`
	Badges       []string `json:"badges"`
	Avatar       string   `json:"avatar"`
	ReferralCode string   `json:"referralCode"`
	XP           xpOut    `json:"xp"`
}

// xpOut: XP and level (no value: never spent, never points). See store/xp.go.
type xpOut struct {
	Total      int64 `json:"total"`
	Level      int   `json:"level"`
	Into       int64 `json:"into"` // XP into this level
	Need       int64 `json:"need"` // XP this level takes
	Streak     int   `json:"streak"`
	BestStreak int   `json:"bestStreak"`
}

func userJSON(u *store.User) userOut {
	lv, into, need := store.Level(u.XP)
	return userOut{ID: u.ID, Name: u.Name, Email: u.Email, Points: pts(u.Points), Role: u.Role, Badges: u.Badges, Avatar: u.Avatar, ReferralCode: u.ReferralCode,
		XP: xpOut{Total: u.XP, Level: lv, Into: into, Need: need, Streak: u.Streak, BestStreak: u.BestStreak}}
}

func (s *Server) getMe(w http.ResponseWriter, r *http.Request, u *store.User) {
	writeJSON(w, 200, userJSON(u))
}

func (s *Server) patchMe(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct{ Name *string }
	if !readJSON(w, r, &in) {
		return
	}
	if in.Name != nil {
		name, ok := cleanName(*in.Name)
		if !ok {
			writeError(w, 400, "Pick a name with at least 2 letters")
			return
		}
		if err := s.store.SetName(r.Context(), u.ID, name); err != nil {
			s.internal(w, r, err)
			return
		}
		s.pushUsers([]string{u.ID})
	}
	s.respondUser(w, r, u.ID)
}

type roomOut struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	ChartName        string  `json:"chartName"`
	Stake            float64 `json:"stake"`
	Participants     int     `json:"participants"`
	RoundsPerSession int     `json:"roundsPerSession"`
}

// Paused rooms are hidden from players (as in the mock).
func (s *Server) listRooms(w http.ResponseWriter, r *http.Request) {
	out := []roomOut{}
	for _, rm := range s.engine.Rooms() {
		if rm.Paused {
			continue
		}
		out = append(out, roomOut{ID: rm.ID, Name: rm.Name, ChartName: rm.ChartName, Stake: pts(rm.Stake), Participants: rm.Participants, RoundsPerSession: rm.RoundsPerSession})
	}
	writeJSON(w, 200, out)
}

func (s *Server) history(w http.ResponseWriter, r *http.Request, u *store.User) {
	rows, err := s.store.History(r.Context(), u.ID, 500)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	type entry struct {
		RoundID    string  `json:"roundId"`
		RoomName   string  `json:"roomName"`
		At         int64   `json:"at"`
		Pick       string  `json:"pick"`
		Outcome    string  `json:"outcome"`
		OpenValue  float64 `json:"openValue"`
		CloseValue float64 `json:"closeValue"`
		Delta      float64 `json:"delta"`
	}
	out := make([]entry, len(rows))
	for i, h := range rows {
		out[i] = entry{h.RoundID, h.RoomName, h.At, h.Pick, h.Outcome, h.OpenValue, h.CloseValue, pts(h.Delta)}
	}
	writeJSON(w, 200, out)
}

// The room's last settled rounds; works signed out too (myPick is then null).
func (s *Server) roundLog(w http.ResponseWriter, r *http.Request) {
	roomID := r.PathValue("roomId")
	if !s.engine.HasRoom(roomID) {
		writeError(w, 404, "Room not found")
		return
	}
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil {
		limit = 10
	}
	limit = min(max(limit, 1), 50)
	var userID string
	if u, err := s.currentUser(r); err == nil {
		userID = u.ID
	}
	rows, err := s.store.RoundLog(r.Context(), roomID, userID, limit)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	type picks struct {
		Up   int `json:"up"`
		Down int `json:"down"`
	}
	type entry struct {
		RoundID    string  `json:"roundId"`
		RoundIndex int     `json:"roundIndex"`
		At         int64   `json:"at"`
		OpenValue  float64 `json:"openValue"`
		CloseValue float64 `json:"closeValue"`
		Outcome    string  `json:"outcome"`
		Picks      picks   `json:"picks"`
		MyPick     *string `json:"myPick"`
		MyDelta    float64 `json:"myDelta"`
	}
	out := make([]entry, len(rows))
	for i, l := range rows {
		e := entry{l.ID, l.RoundIndex, l.SettledAt, l.OpenValue, l.CloseValue, l.Outcome, picks{l.Up, l.Down}, nil, pts(l.MyDelta)}
		if l.MyPick != "" {
			p := l.MyPick
			e.MyPick = &p
		}
		out[i] = e
	}
	writeJSON(w, 200, out)
}

func (s *Server) predict(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct{ Pick string }
	if !readJSON(w, r, &in) {
		return
	}
	err := s.engine.Predict(r.Context(), u, r.PathValue("roomId"), r.PathValue("roundId"), in.Pick, s.now())
	switch {
	case err == nil:
		s.pushUsers([]string{u.ID})
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, game.ErrNoRoom):
		writeError(w, 404, err.Error())
	case errors.Is(err, game.ErrSuspended):
		writeError(w, 403, err.Error())
	case errors.Is(err, game.ErrClosed), errors.Is(err, game.ErrPicked), errors.Is(err, game.ErrPaused):
		writeError(w, 409, err.Error())
	case errors.Is(err, game.ErrNotEnough), errors.Is(err, game.ErrBadPick):
		writeError(w, 400, err.Error())
	default:
		s.internal(w, r, err)
	}
}

// ── Wallet ───────────────────────────────────────────────────────────────

func (s *Server) wallet(w http.ResponseWriter, r *http.Request, u *store.User) {
	s.writeWallet(w, r, u.ID)
}

func (s *Server) claimDaily(w http.ResponseWriter, r *http.Request, u *store.User) {
	now := s.now()
	err := s.store.ClaimDaily(r.Context(), u.ID, dailyPoints, now.UnixMilli(), now.Add(24*time.Hour).UnixMilli())
	if errors.Is(err, store.ErrNotReady) {
		writeError(w, http.StatusConflict, "Your daily points aren't ready yet")
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	s.pushUsers([]string{u.ID})
	s.writeWallet(w, r, u.ID)
}

func (s *Server) writeWallet(w http.ResponseWriter, r *http.Request, userID string) {
	u, err := s.store.UserByID(r.Context(), userID)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	rows, err := s.store.Ledger(r.Context(), userID, 300)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	type entry struct {
		ID      string  `json:"id"`
		At      int64   `json:"at"`
		Kind    string  `json:"kind"`
		Label   string  `json:"label"`
		Amount  float64 `json:"amount"`
		Balance float64 `json:"balance"`
	}
	ledger := make([]entry, len(rows))
	for i, l := range rows {
		ledger[i] = entry{l.ID, l.At, l.Kind, l.Label, pts(l.Amount), pts(l.Balance)}
	}
	type daily struct {
		Amount      float64 `json:"amount"`
		AvailableAt int64   `json:"availableAt"`
	}
	writeJSON(w, 200, struct {
		Balance float64 `json:"balance"`
		Daily   daily   `json:"daily"`
		Ledger  []entry `json:"ledger"`
	}{pts(u.Points), daily{pts(dailyPoints), u.DailyAvailableAt}, ledger})
}

// getMissions: today's three missions with the player's progress. New at 00:00 GMT (endsAt).
func (s *Server) getMissions(w http.ResponseWriter, r *http.Request, u *store.User) {
	now := s.now().UnixMilli()
	ms, err := s.store.MissionsToday(r.Context(), u.ID, now)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"endsAt": (store.MissionDay(now) + 1) * 86_400_000, "missions": ms})
}
