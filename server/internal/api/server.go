// Package api serves the JSON API under /api and the live sockets under /ws,
// as described in frontend/API.md (types in frontend/src/api/types.ts).
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/elly0012/skyvult2/server/internal/game"
	"github.com/elly0012/skyvult2/server/internal/google"
	"github.com/elly0012/skyvult2/server/internal/notify"
	"github.com/elly0012/skyvult2/server/internal/store"
)

type Config struct {
	// SecureCookies sets Secure on the session cookie. Turn off only for plain-http dev on a LAN.
	SecureCookies bool
	// AdminEmails get role "admin" when they sign up or sign in.
	AdminEmails map[string]bool
	// TrustedOrigins may call the API cross-origin (e.g. a separate front-end host).
	TrustedOrigins []string
	// LeaderboardTTL is how long a leaderboard is reused before it's recomputed (0: never reused).
	LeaderboardTTL time.Duration
	// Google verifies Google Sign-In tokens; nil turns Google sign-in off.
	Google *google.Verifier
	// Notify holds the email/SMS provider settings.
	Notify NotifyConfig
	// PublicURL is where players open the app, for invite links (e.g. https://skyvult.example).
	PublicURL string
	// TrustProxy reads the client IP from X-Forwarded-For (only behind your own proxy).
	TrustProxy bool
	// Alerts sends team alerts to Telegram; nil turns them off.
	Alerts *notify.TelegramConfig
	// DBPath is the SQLite file, for the System dashboard (size, disk, backups next to it).
	DBPath string
}

type Server struct {
	boards   boardCache
	insights insightsCache
	visits   *presence
	alerts   *alerts
	cfg      Config
	store    *store.Store
	engine   *game.Engine
	log      *slog.Logger
	users    *userHub
	limits   *limiter
	gate     *gate
	metrics  *metrics
	now      func() time.Time

	chat      chatFeed
	community communityFeed
	reactions reactionFeeds
}

func New(cfg Config, st *store.Store, eng *game.Engine, log *slog.Logger) *Server {
	s := &Server{cfg: cfg, boards: boardCache{ttl: cfg.LeaderboardTTL}, store: st, engine: eng, log: log, users: newUserHub(), visits: newPresence(), alerts: newAlerts(cfg.Alerts), limits: newLimiter(), gate: newGate(20, 400, 100, 60), metrics: newMetrics(time.Now()), now: time.Now,
		chat: chatFeed{newFeed()}, community: communityFeed{newFeed()}}
	eng.UsersChanged = s.pushUsers
	eng.InviteRewarded = s.inviteRewarded
	eng.Problem = func(msg string) { s.alert("engine", 10*time.Minute, "⚠️ "+msg) }
	return s
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]bool{"ok": true}) })

	// Auth
	mux.HandleFunc("GET /api/auth/session", s.getSession)
	mux.HandleFunc("POST /api/auth/signup", s.signUp)
	mux.HandleFunc("POST /api/auth/signin", s.signIn)
	mux.HandleFunc("POST /api/auth/signout", s.signOut)
	mux.HandleFunc("POST /api/auth/password-reset", s.passwordReset)
	mux.HandleFunc("POST /api/auth/password-reset/confirm", s.confirmPasswordReset)
	mux.HandleFunc("POST /api/auth/google", s.googleSignIn)

	// Player
	mux.HandleFunc("GET /api/me", s.auth(s.getMe))
	mux.HandleFunc("GET /api/missions", s.auth(s.getMissions))
	mux.HandleFunc("GET /api/league", s.auth(s.getLeague))
	mux.HandleFunc("PATCH /api/me", s.auth(s.patchMe))
	mux.HandleFunc("GET /api/rooms", s.listRooms)
	mux.HandleFunc("GET /api/history", s.auth(s.history))
	mux.HandleFunc("GET /api/rooms/{roomId}/rounds", s.roundLog)
	mux.HandleFunc("POST /api/rooms/{roomId}/rounds/{roundId}/prediction", s.auth(s.predict))
	mux.HandleFunc("GET /api/wallet", s.auth(s.wallet))
	mux.HandleFunc("POST /api/wallet/daily", s.auth(s.claimDaily))

	// Leaderboard & tournaments
	mux.HandleFunc("GET /api/leaderboard", s.leaderboard)
	mux.HandleFunc("GET /api/tournaments", s.listTournaments)
	mux.HandleFunc("POST /api/tournaments/{id}/join", s.auth(s.joinTournament))
	mux.HandleFunc("GET /api/tournaments/{id}/standings", s.standings)
	mux.HandleFunc("POST /api/admin/tournaments", s.admin(s.createTournament))

	// Shop & invites
	mux.HandleFunc("GET /api/shop", s.auth(s.listShop))
	mux.HandleFunc("POST /api/shop/{id}/buy", s.auth(s.buyItem))
	mux.HandleFunc("POST /api/shop/{id}/equip", s.auth(s.equipItem))
	mux.HandleFunc("GET /api/referral", s.auth(s.referral))

	// Team chat & community chat
	mux.HandleFunc("GET /api/chat", s.auth(s.myThread))
	mux.HandleFunc("POST /api/chat", s.auth(s.sendToTeam))
	mux.HandleFunc("GET /api/admin/chat", s.admin(s.listThreads))
	mux.HandleFunc("GET /api/admin/chat/{threadId}", s.admin(s.adminThread))
	mux.HandleFunc("POST /api/admin/chat/{threadId}", s.admin(s.replyToThread))
	mux.HandleFunc("GET /api/community", s.auth(s.getCommunity))
	mux.HandleFunc("POST /api/community", s.auth(s.postCommunity))
	mux.HandleFunc("POST /api/community/{id}/report", s.auth(s.reportCommunity))
	mux.HandleFunc("DELETE /api/admin/community/{id}", s.admin(s.removeCommunity))

	// Sticker reactions
	mux.HandleFunc("POST /api/rooms/{roomId}/reactions", s.auth(s.sendReaction))

	// Admin (every one checks the role on the server) & investors
	mux.HandleFunc("GET /api/admin/overview", s.admin(s.adminOverview))
	mux.HandleFunc("GET /api/admin/players", s.admin(s.adminPlayers))
	mux.HandleFunc("GET /api/admin/players/{id}/activity", s.admin(s.adminPlayerActivity))
	mux.HandleFunc("GET /api/admin/insights", s.admin(s.adminInsights))
	mux.HandleFunc("GET /api/admin/system", s.admin(s.adminSystem))
	mux.HandleFunc("POST /api/admin/players/{id}/points", s.admin(s.adminAdjustPoints))
	mux.HandleFunc("POST /api/admin/players/{id}/status", s.admin(s.adminSetStatus))
	mux.HandleFunc("GET /api/admin/rooms", s.admin(s.adminRooms))
	mux.HandleFunc("POST /api/admin/rooms/{id}/paused", s.admin(s.adminPauseRoom))
	mux.HandleFunc("GET /api/admin/investor-leads", s.admin(s.adminInvestorLeads))
	mux.HandleFunc("POST /api/investors/interest", s.investorInterest)

	// Notifications
	mux.HandleFunc("GET /api/me/notifications", s.auth(s.getPrefs))
	mux.HandleFunc("PATCH /api/me/notifications", s.auth(s.patchPrefs))
	mux.HandleFunc("POST /api/me/phone", s.auth(s.startPhoneCheck))
	mux.HandleFunc("POST /api/me/phone/confirm", s.auth(s.confirmPhone))
	mux.HandleFunc("DELETE /api/me/phone", s.auth(s.removePhone))
	mux.HandleFunc("POST /api/admin/notifications/test", s.admin(s.testNotification))
	mux.HandleFunc("POST /api/admin/notifications/announce", s.admin(s.announce))
	mux.HandleFunc("GET /api/admin/notifications/outbox", s.admin(s.listOutbox))
	mux.HandleFunc("GET /api/notifications/unsubscribe", s.unsubscribe)
	mux.HandleFunc("POST /api/notifications/unsubscribe", s.unsubscribe)
	mux.HandleFunc("POST /api/webhooks/emailit", s.emailitWebhook)

	// Live
	mux.HandleFunc("GET /ws/rooms/{roomId}", s.wsRoom)
	mux.HandleFunc("GET /ws/me", s.wsMe)
	mux.HandleFunc("GET /ws/chat", s.wsChat)
	mux.HandleFunc("GET /ws/community", s.wsCommunity)
	mux.HandleFunc("GET /ws/rooms/{roomId}/reactions", s.wsReactions)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { writeError(w, http.StatusNotFound, "Not found") })
	mux.HandleFunc("/ws/", func(w http.ResponseWriter, r *http.Request) { writeError(w, http.StatusNotFound, "Not found") })

	// CSRF: refuse cross-site POST/PATCH/DELETE using the browser's Sec-Fetch-Site / Origin headers.
	cop := http.NewCrossOriginProtection()
	for _, o := range s.cfg.TrustedOrigins {
		if err := cop.AddTrustedOrigin(o); err != nil {
			s.log.Error("bad trusted origin", "origin", o, "err", err)
		}
	}
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusForbidden, "Cross-site request refused")
	}))
	return s.recoverer(s.logRequests(s.gateRequests(cop.Handler(limitBody(mux)))))
}

// ── Helpers ──────────────────────────────────────────────────────────────

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// Errors are { "error": "…" }; the front end shows the text as-is.
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) internal(w http.ResponseWriter, r *http.Request, err error) {
	s.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	s.alert("error", 10*time.Minute, fmt.Sprintf("⚠️ Server error on %s %s\n%s", r.Method, r.URL.Path, preview(err.Error(), 300)))
	writeError(w, http.StatusInternalServerError, "Something went wrong on our side — please try again")
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "The request wasn't valid JSON")
		return false
	}
	return true
}

func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := int64(64 << 10)
		if r.URL.Path == "/api/webhooks/emailit" {
			limit = 1 << 20 // batches of up to 100 events
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int)        { w.status = code; w.ResponseWriter.WriteHeader(code) }
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Logs method, path (never the query or body: they can carry emails and codes), status and time.
func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(sw, r)
		if strings.HasPrefix(r.URL.Path, "/ws/") {
			return // long-lived; logged by the socket handlers
		}
		if s.metrics != nil {
			s.metrics.record(start, sw.status, time.Since(start))
		}
		s.log.Info("http", "method", r.Method, "path", r.URL.Path, "status", sw.status, "ms", time.Since(start).Milliseconds())
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil && v != http.ErrAbortHandler {
				s.log.Error("panic", "path", r.URL.Path, "panic", v, "stack", string(debug.Stack()))
				writeError(w, http.StatusInternalServerError, "Something went wrong on our side — please try again")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) clientIP(r *http.Request) string {
	if s.cfg.TrustProxy {
		// Behind exactly one proxy (Caddy): the LAST entry is the address it saw. Earlier entries
		// come from the client and can say anything, so trusting them would let anyone dodge
		// the per-IP rate limits by sending a different made-up address each time.
		if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
			parts := strings.Split(xff[len(xff)-1], ",")
			if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// pushUsers sends the fresh User to every /ws/me socket of these players.
func (s *Server) pushUsers(ids []string) {
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] || !s.users.has(id) {
			continue
		}
		seen[id] = true
		u, err := s.store.UserByID(context.Background(), id)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				s.log.Error("load user for push", "err", err)
			}
			continue
		}
		s.users.send(id, userJSON(u))
	}
}
