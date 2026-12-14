package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"

	"github.com/elly0012/skyvult2/server/internal/notify"

	"github.com/elly0012/skyvult2/server/internal/store"
)

const (
	cookieName      = "skyvult_session"
	sessionLifetime = 30 * 24 * time.Hour

	startingPoints = 10000 // 100 pts
	friendBonus    = 1000  // +10 pts for joining with an invite code
)

var (
	emailRe = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	codeRe  = regexp.MustCompile(`^[A-Z]{1,4}-[A-Z0-9]{4}$`)
)

// ── Passwords: argon2id (OWASP minimum: 19 MiB, 2 passes, 1 thread) ──

const (
	argonTime    = 2
	argonMemory  = 19 * 1024
	argonThreads = 1
	argonKeyLen  = 32
)

func hashPassword(pw string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	key := argonKey([]byte(pw), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads, b64.EncodeToString(salt), b64.EncodeToString(key))
}

func argonKey(pw, salt []byte, t, m uint32, p uint8, n uint32) []byte {
	return argon2.IDKey(pw, salt, t, m, p, n)
}

// hashSlots caps how many password hashes (sign-up, sign-in, new password) run at once: each
// takes ~19 MB and ~25 ms of a core on purpose. In a load-test sign-up rush (50 a second on
// 2 cores) unlimited hashing used 2.4 GB and froze the live rounds; one slot per core still
// froze them at the peak. Half the cores keeps the game smooth for people already playing,
// and sign-ups queue instead.
var hashSlots = make(chan struct{}, max(1, runtime.GOMAXPROCS(0)/2))

const hashWait = 8 * time.Second

// hashSlot waits for a hashing slot. If the visitor leaves, or the queue is longer than
// hashWait, it answers 503 and returns ok=false; otherwise call release when done.
func (s *Server) hashSlot(w http.ResponseWriter, r *http.Request) (release func(), ok bool) {
	t := time.NewTimer(hashWait)
	defer t.Stop()
	select {
	case hashSlots <- struct{}{}:
		return func() { <-hashSlots }, true
	case <-r.Context().Done():
		return nil, false // nobody is waiting for the answer
	case <-t.C:
		w.Header().Set("Retry-After", "10")
		writeError(w, http.StatusServiceUnavailable, "Lots of people are joining right now. Please try again in a moment")
		return nil, false
	}
}

func checkPassword(pw, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var m uint32
	var t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false
	}
	b64 := base64.RawStdEncoding
	salt, err1 := b64.DecodeString(parts[4])
	want, err2 := b64.DecodeString(parts[5])
	// Refuse anything this server wouldn't have written: an empty key would match every password,
	// zero rounds or threads make argon2 panic, and a huge memory setting could exhaust the machine.
	if err1 != nil || err2 != nil || len(salt) < 8 || len(want) < 16 || len(want) > 64 || t < 1 || t > 10 || p < 1 || m < 8*1024 || m > 256*1024 {
		return false
	}
	got := argonKey([]byte(pw), salt, t, m, p, uint32(len(want))) // #nosec G115 -- 16..64, checked above
	return subtle.ConstantTimeCompare(got, want) == 1
}

// Compared against when the email is unknown, so a wrong email takes as long as a wrong password.
var dummyHash = hashPassword("not-a-real-password")

// ── Sessions ─────────────────────────────────────────────────────────────

func (s *Server) currentUser(r *http.Request) (*store.User, error) {
	c, err := r.Cookie(cookieName)
	if err != nil || c.Value == "" {
		return nil, store.ErrNotFound
	}
	return s.store.UserBySession(r.Context(), c.Value, s.now().UnixMilli())
}

// auth wraps a handler that needs a signed-in player.
func (s *Server) auth(h func(http.ResponseWriter, *http.Request, *store.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := s.currentUser(r)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "Please sign in")
			return
		}
		if err != nil {
			s.internal(w, r, err)
			return
		}
		h(w, r, u)
	}
}

func (s *Server) setSession(w http.ResponseWriter, r *http.Request, userID string) error {
	now := s.now()
	token, err := s.store.CreateSession(r.Context(), userID, now.UnixMilli(), now.Add(sessionLifetime).UnixMilli())
	if err != nil {
		return err
	}
	// #nosec G124 -- Secure is on unless SKYVULT_DEV=1 (plain-http localhost)
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: token, Path: "/", HttpOnly: true, Secure: s.cfg.SecureCookies,
		SameSite: http.SameSiteLaxMode, MaxAge: int(sessionLifetime.Seconds()),
	})
	return nil
}

func (s *Server) clearCookie(w http.ResponseWriter) {
	// #nosec G124 -- as above
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", HttpOnly: true, Secure: s.cfg.SecureCookies, SameSite: http.SameSiteLaxMode, MaxAge: -1})
}

// ── Handlers ─────────────────────────────────────────────────────────────

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	u, err := s.currentUser(r)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusUnauthorized, "Signed out")
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, 200, userJSON(u))
}

func cleanName(name string) (string, bool) {
	name = strings.Join(strings.Fields(name), " ")
	if utf8.RuneCountInString(name) < 2 {
		return "", false
	}
	if r := []rune(name); len(r) > 24 {
		name = string(r[:24])
	}
	return name, true
}

func (s *Server) signUp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name, Email, Password string
		ReferralCode          string `json:"referralCode"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ip := s.clientIP(r)
	if !s.limits.allow("signup:ip:"+ip, 5, time.Hour) {
		writeError(w, http.StatusTooManyRequests, "Too many sign-ups from here — try again later")
		return
	}
	name, ok := cleanName(in.Name)
	email := strings.ToLower(strings.TrimSpace(in.Email))
	code := strings.ToUpper(strings.TrimSpace(in.ReferralCode))
	switch {
	case !ok:
		writeError(w, 400, "Pick a name with at least 2 letters")
		return
	case !emailRe.MatchString(email) || len(email) > 254:
		writeError(w, 400, "That email doesn't look right")
		return
	case len(in.Password) < 8:
		writeError(w, 400, "Use at least 8 characters for your password")
		return
	case len(in.Password) > 200:
		writeError(w, 400, "That password is too long")
		return
	}

	inviter, ok := s.inviterFor(w, r, code)
	if !ok {
		return
	}
	release, ok := s.hashSlot(w, r)
	if !ok {
		return
	}
	hash := hashPassword(in.Password)
	release()
	u, err := s.createAccount(r.Context(), name, email, hash, "", inviter, code)
	if errors.Is(err, store.ErrDuplicate) {
		writeError(w, http.StatusConflict, "There's already an account with that email — sign in instead")
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	if err := s.setSession(w, r, u.ID); err != nil {
		s.internal(w, r, err)
		return
	}
	s.respondUser(w, r, u.ID)
}

// inviterFor looks up an invite code ("" = none). On a bad code it writes the error and returns ok=false.
func (s *Server) inviterFor(w http.ResponseWriter, r *http.Request, code string) (*store.User, bool) {
	if code == "" {
		return nil, true
	}
	if !codeRe.MatchString(code) {
		writeError(w, 400, "That invite code doesn't look right")
		return nil, false
	}
	inviter, err := s.store.UserByReferralCode(r.Context(), code)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, 400, "That invite code doesn't look right")
		return nil, false
	}
	if err != nil {
		s.internal(w, r, err)
		return nil, false
	}
	return inviter, true
}

// createAccount adds a player with the welcome points (+ invite bonus) and queues the welcome
// email. passHash is "" for Google-only accounts (password sign-in then never matches).
// Returns store.ErrDuplicate if the email is taken.
func (s *Server) createAccount(ctx context.Context, name, email, passHash, googleSub string, inviter *store.User, code string) (*store.User, error) {
	now := s.now().UnixMilli()
	u := &store.User{
		ID: store.NewID("u"), Name: name, Email: email, PassHash: passHash, GoogleSub: googleSub,
		Role: "player", Badges: []string{"Early bird"}, Avatar: "avatars-cat", CreatedAt: now,
	}
	if s.cfg.AdminEmails[email] {
		u.Role = "admin"
	}
	if inviter != nil {
		u.ReferredBy = inviter.ID
	}
	err := s.store.Tx(ctx, func(tx *sql.Tx) error {
		// A referral code clash is very unlikely; retry a few times with a new one.
		for try := 0; ; try++ {
			u.ReferralCode = referralCodeFor(name)
			err := store.InsertUser(ctx, tx, u)
			if errors.Is(err, store.ErrDuplicate) && try < 5 {
				var taken int
				if tx.QueryRowContext(ctx, `SELECT 1 FROM users WHERE email = ?`, email).Scan(&taken) == nil {
					return err // the email, not the code
				}
				continue
			}
			if err != nil {
				return err
			}
			break
		}
		if _, err := store.Credit(ctx, tx, u.ID, startingPoints, "signup", "Welcome points", now); err != nil {
			return err
		}
		if inviter != nil {
			if _, err := store.Credit(ctx, tx, u.ID, friendBonus, "referral", "Invite bonus · "+code, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.notifyUser(ctx, u.ID, "welcome", notify.Data{Name: u.Name}, "welcome:"+u.ID)
	s.log.Info("signup", "user", u.ID, "referred", inviter != nil, "google", googleSub != "")
	return u, nil
}

func (s *Server) signIn(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Password string }
	if !readJSON(w, r, &in) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	ip := s.clientIP(r)
	if !s.limits.allow("signin:ip:"+ip, 20, 15*time.Minute) || !s.limits.allow("signin:email:"+email, 10, 15*time.Minute) {
		writeError(w, http.StatusTooManyRequests, "Too many tries — wait a few minutes and try again")
		return
	}
	u, err := s.store.UserByEmail(r.Context(), email)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.internal(w, r, err)
		return
	}
	release, ok := s.hashSlot(w, r)
	if !ok {
		return
	}
	hash := dummyHash // an unknown email takes as long as a wrong password
	if u != nil {
		hash = u.PassHash
	}
	match := checkPassword(in.Password, hash)
	release()
	if u == nil || !match {
		writeError(w, http.StatusUnauthorized, "Wrong email or password")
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

func (s *Server) signOut(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil && c.Value != "" {
		if err := s.store.DeleteSession(r.Context(), c.Value); err != nil {
			s.internal(w, r, err)
			return
		}
	}
	s.clearCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// Always 204: never reveal whether an account exists.
func (s *Server) passwordReset(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email string }
	if !readJSON(w, r, &in) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if !emailRe.MatchString(email) {
		writeError(w, 400, "That email doesn't look right")
		return
	}
	if !s.limits.allow("reset:ip:"+s.clientIP(r), 5, time.Hour) || !s.limits.allow("reset:email:"+email, 3, time.Hour) {
		writeError(w, http.StatusTooManyRequests, "Too many requests — try again later")
		return
	}
	// The email (only for an existing account) goes out in the background, so the answer and its
	// timing are the same either way.
	go s.sendPasswordReset(email)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) respondUser(w http.ResponseWriter, r *http.Request, id string) {
	u, err := s.store.UserByID(r.Context(), id)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, 200, userJSON(u))
}

const codeAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// referralCodeFor makes codes like "MIKA-7Q2F" (the format the sign-up form accepts).
func referralCodeFor(name string) string {
	var letters []rune
	for _, c := range strings.ToUpper(name) {
		if c >= 'A' && c <= 'Z' {
			letters = append(letters, c)
			if len(letters) == 4 {
				break
			}
		}
	}
	prefix := string(letters)
	if prefix == "" {
		prefix = "PLAY"
	}
	b := make([]byte, 4)
	for i := range b {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(codeAlphabet))))
		b[i] = codeAlphabet[n.Int64()]
	}
	return prefix + "-" + string(b)
}
