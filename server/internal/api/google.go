package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/elly0012/skyvult2/server/internal/store"
)

// POST /api/auth/google { credential, referralCode? } — the ID token from the Google button.
// Signs in the player with that Google account; links it to an existing account with the same
// (Google-verified) email; or creates a new account (the invite code applies only then).
func (s *Server) googleSignIn(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Google == nil {
		writeError(w, http.StatusServiceUnavailable, "Google sign-in isn't set up on this server")
		return
	}
	var in struct {
		Credential   string `json:"credential"`
		ReferralCode string `json:"referralCode"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !s.limits.allow("google:ip:"+s.clientIP(r), 20, 15*time.Minute) {
		writeError(w, http.StatusTooManyRequests, "Too many tries — wait a few minutes and try again")
		return
	}
	c, err := s.cfg.Google.Verify(r.Context(), in.Credential, s.now())
	if err != nil {
		s.log.Warn("google sign-in refused", "err", err)
		writeError(w, http.StatusUnauthorized, "Google sign-in didn't work — please try again")
		return
	}
	email := strings.ToLower(strings.TrimSpace(c.Email))
	if !c.EmailVerified || !emailRe.MatchString(email) {
		writeError(w, http.StatusBadRequest, "Your Google account's email isn't verified")
		return
	}

	u, err := s.store.UserByGoogleSub(r.Context(), c.Subject)
	if errors.Is(err, store.ErrNotFound) {
		u, err = s.store.UserByEmail(r.Context(), email)
		switch {
		case err == nil && u.GoogleSub != "":
			writeError(w, http.StatusConflict, "That email is already linked to a different Google account")
			return
		case err == nil:
			// Google has verified the address, so it's the same person: link the accounts.
			if err := s.store.LinkGoogle(r.Context(), u.ID, c.Subject); err != nil {
				s.internal(w, r, err)
				return
			}
			s.log.Info("google linked", "user", u.ID)
		case errors.Is(err, store.ErrNotFound):
			code := strings.ToUpper(strings.TrimSpace(in.ReferralCode))
			inviter, ok := s.inviterFor(w, r, code)
			if !ok {
				return
			}
			if !s.limits.allow("signup:ip:"+s.clientIP(r), 5, time.Hour) {
				writeError(w, http.StatusTooManyRequests, "Too many sign-ups from here — try again later")
				return
			}
			name, ok := cleanName(c.GivenName)
			if !ok {
				if name, ok = cleanName(c.Name); !ok {
					name = "Player"
				}
			}
			u, err = s.createAccount(r.Context(), name, email, "", c.Subject, inviter, code)
		}
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if u.Status == "suspended" {
		writeError(w, http.StatusForbidden, "Your account is suspended — message the team if you think this is a mistake")
		return
	}
	if s.cfg.AdminEmails[email] && u.Role != "admin" {
		if err := s.store.SetRole(r.Context(), u.ID, "admin"); err != nil {
			s.internal(w, r, err)
			return
		}
	}
	if err := s.setSession(w, r, u.ID); err != nil {
		s.internal(w, r, err)
		return
	}
	s.respondUser(w, r, u.ID)
}
