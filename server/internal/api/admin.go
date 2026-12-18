package api

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/elly0012/skyvult2/server/internal/store"
)

const maxAdjust = 1_000_000 // 10,000 pts in one adjustment

func (s *Server) adminOverview(w http.ResponseWriter, r *http.Request, _ *store.User) {
	now := s.now()
	o, err := s.store.Overview(r.Context(), now.Add(-24*time.Hour).UnixMilli(), now.Add(-7*24*time.Hour).UnixMilli())
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, 200, struct {
		Players             int     `json:"players"`
		ActiveNow           int     `json:"activeNow"`
		SignupsToday        int     `json:"signupsToday"`
		RoundsToday         int     `json:"roundsToday"`
		PointsInCirculation float64 `json:"pointsInCirculation"`
		OpenThreads         int     `json:"openThreads"`
		ReferralsThisWeek   int     `json:"referralsThisWeek"`
		OpenReports         int     `json:"openReports"` // not in types.ts yet: reported community messages still up
	}{o.Players, s.engine.ActiveNow(), o.SignupsToday, o.RoundsToday, pts(o.PointsInCirculation), o.OpenThreads, o.ReferralsThisWeek, o.OpenReports})
}

func (s *Server) adminPlayers(w http.ResponseWriter, r *http.Request, _ *store.User) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(q) > 100 {
		q = string([]rune(q)[:100])
	}
	ps, err := s.store.Players(r.Context(), q, 200)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	type player struct {
		ID       string  `json:"id"`
		Name     string  `json:"name"`
		Email    string  `json:"email"`
		Points   float64 `json:"points"`
		Rounds   int     `json:"rounds"`
		Status   string  `json:"status"`
		JoinedAt int64   `json:"joinedAt"`
	}
	out := make([]player, len(ps))
	for i, p := range ps {
		out[i] = player{p.ID, p.Name, p.Email, pts(p.Points), p.Rounds, p.Status, p.JoinedAt}
	}
	writeJSON(w, 200, out)
}

func (s *Server) adminAdjustPoints(w http.ResponseWriter, r *http.Request, admin *store.User) {
	var in struct {
		Amount float64 `json:"amount"`
		Reason string  `json:"reason"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	cents := int64(math.Round(in.Amount * 100))
	reason := cleanText(in.Reason, true)
	switch {
	case math.IsNaN(in.Amount) || cents == 0:
		writeError(w, 400, "Enter an amount other than 0")
		return
	case cents > maxAdjust || cents < -maxAdjust:
		writeError(w, 400, "Adjust at most 10,000 points at a time")
		return
	case reason == "":
		writeError(w, 400, "Add a reason — it is shown in the player's wallet")
		return
	case utf8.RuneCountInString(reason) > 80:
		writeError(w, 400, "Keep the reason under 80 characters")
		return
	}
	id := r.PathValue("id")
	switch err := s.store.AdjustPoints(r.Context(), id, cents, reason, s.now().UnixMilli()); {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, 404, "Player not found")
	case errors.Is(err, store.ErrNotEnough):
		writeError(w, 400, "Balance can't go below 0")
	case err != nil:
		s.internal(w, r, err)
	default:
		s.log.Info("admin action", "admin", admin.ID, "action", "adjust points", "target", id, "amount", pts(cents), "reason", reason)
		s.pushUsers([]string{id})
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) adminSetStatus(w http.ResponseWriter, r *http.Request, admin *store.User) {
	var in struct{ Status string }
	if !readJSON(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	switch {
	case in.Status != "active" && in.Status != "suspended":
		writeError(w, 400, "Status must be active or suspended")
		return
	case id == admin.ID:
		writeError(w, 400, "You can't suspend yourself")
		return
	}
	switch err := s.store.SetStatus(r.Context(), id, in.Status); {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, 404, "Player not found")
	case err != nil:
		s.internal(w, r, err)
	default:
		s.audit(admin, "set status "+in.Status, id)
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) adminRooms(w http.ResponseWriter, r *http.Request, _ *store.User) {
	type room struct {
		roomOut
		Paused bool `json:"paused"`
	}
	out := []room{}
	for _, rm := range s.engine.Rooms() {
		out = append(out, room{roomOut{rm.ID, rm.Name, rm.ChartName, pts(rm.Stake), rm.Participants, rm.RoundsPerSession}, rm.Paused})
	}
	writeJSON(w, 200, out)
}

// Pausing lets the round in play finish, then stops the room.
func (s *Server) adminPauseRoom(w http.ResponseWriter, r *http.Request, admin *store.User) {
	var in struct{ Paused *bool }
	if !readJSON(w, r, &in) {
		return
	}
	if in.Paused == nil {
		writeError(w, 400, "Say whether the room is paused")
		return
	}
	id := r.PathValue("id")
	if !s.engine.HasRoom(id) {
		writeError(w, 404, "Room not found")
		return
	}
	if err := s.store.SetRoomPaused(r.Context(), id, *in.Paused); err != nil {
		s.internal(w, r, err)
		return
	}
	s.engine.SetPaused(id, *in.Paused)
	action := "resume room"
	if *in.Paused {
		action = "pause room"
	}
	s.audit(admin, action, id)
	w.WriteHeader(http.StatusNoContent)
}

// ── Investors ────────────────────────────────────────────────────────────

// POST /api/investors/interest is public (no sign-in), so it is rate-limited per IP and per email.
func (s *Server) investorInterest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name, Email, Firm, Message string
	}
	if !readJSON(w, r, &in) {
		return
	}
	name := cleanText(in.Name, true)
	email := strings.ToLower(strings.TrimSpace(in.Email))
	firm := cleanText(in.Firm, true)
	msg := cleanText(in.Message, false)
	switch {
	case utf8.RuneCountInString(name) < 2 || utf8.RuneCountInString(name) > 100:
		writeError(w, 400, "Please add your name")
		return
	case !emailRe.MatchString(email) || len(email) > 254:
		writeError(w, 400, "That email doesn't look right")
		return
	case utf8.RuneCountInString(firm) > 100:
		writeError(w, 400, "Keep the firm name under 100 characters")
		return
	case utf8.RuneCountInString(msg) < 10:
		writeError(w, 400, "Tell us a little more (10+ characters)")
		return
	case utf8.RuneCountInString(msg) > 2000:
		writeError(w, 400, "Keep the message under 2,000 characters")
		return
	}
	if !s.limits.allow("investor:ip:"+s.clientIP(r), 3, time.Hour) || !s.limits.allow("investor:email:"+email, 2, 24*time.Hour) {
		writeError(w, 429, "Thanks — we already have your message. We'll be in touch.")
		return
	}
	lead := store.InvestorLead{ID: store.NewID("lead"), Name: name, Email: email, Firm: firm, Message: msg, At: s.now().UnixMilli()}
	if err := s.store.AddInvestorLead(r.Context(), lead); err != nil {
		s.internal(w, r, err)
		return
	}
	s.log.Info("investor lead", "lead", lead.ID)
	who := lead.Name
	if lead.Firm != "" {
		who += " (" + lead.Firm + ")"
	}
	s.alert("lead:"+lead.ID, 0, fmt.Sprintf("📈 Investor enquiry from %s\n“%s”%s", who, preview(lead.Message, 400), s.adminLink("investors")))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) adminInvestorLeads(w http.ResponseWriter, r *http.Request, _ *store.User) {
	leads, err := s.store.InvestorLeads(r.Context(), 500)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	type lead struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Email   string `json:"email"`
		Firm    string `json:"firm,omitempty"`
		Message string `json:"message"`
		At      int64  `json:"at"`
	}
	out := make([]lead, len(leads))
	for i, l := range leads {
		out[i] = lead{l.ID, l.Name, l.Email, l.Firm, l.Message, l.At}
	}
	writeJSON(w, 200, out)
}
