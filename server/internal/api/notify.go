package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/elly0012/skyvult2/server/internal/notify"
	"github.com/elly0012/skyvult2/server/internal/store"
)

// NotifyConfig holds the provider settings. A nil Email or SMS means that channel isn't set up:
// messages for it are written to the outbox as "skipped" instead of being sent.
type NotifyConfig struct {
	Email         *notify.EmailConfig
	SMS           *notify.BMSConfig
	WebhookSecret string // EMAILIT_WEBHOOK_SECRET
	Secret        string // signs unsubscribe links and phone codes (from SKYVULT_SECRET or the database)
	Dev           bool   // dev only: print phone codes / reset links to the server log when SMS / email isn't set up
	// SkipTestAddresses never emails reserved test domains (example.com, *.test, *.example, …),
	// such as load-test accounts: those can only bounce. On in the real server, off in tests.
	SkipTestAddresses bool
}

const (
	codeTTL       = 10 * time.Minute
	codeTries     = 5
	resetTTL      = 30 * time.Minute
	maxAttempts   = 6
	quietFromHour = 21 // no non-account texts 21:00–08:00 (GMT: Ghana, Senegal and Côte d'Ivoire)
	quietToHour   = 8
	ccDailyCap    = 300 // phone codes a day to one country prefix (SMS pumping guard)
)

// ── Rendering and delivery ───────────────────────────────────────────────

func (s *Server) appURL() string {
	if s.cfg.PublicURL != "" {
		return strings.TrimRight(s.cfg.PublicURL, "/")
	}
	return "http://localhost:5173"
}

// unsubscribeToken is a signed, per-user, per-topic token for one-click unsubscribe.
func (s *Server) unsubscribeToken(userID string, topic notify.Topic) string {
	mac := hmac.New(sha256.New, []byte(s.cfg.Notify.Secret))
	fmt.Fprintf(mac, "unsubscribe|%s|%s", userID, topic)
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:18])
	return base64.RawURLEncoding.EncodeToString([]byte(userID+"|"+string(topic))) + "." + sig
}

func (s *Server) checkUnsubscribeToken(token string) (userID string, topic notify.Topic, ok bool) {
	payload, _, found := strings.Cut(token, ".")
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if !found || err != nil {
		return "", "", false
	}
	userID, t, found := strings.Cut(string(raw), "|")
	if !found || !hmac.Equal([]byte(s.unsubscribeToken(userID, notify.Topic(t))), []byte(token)) {
		return "", "", false
	}
	return userID, notify.Topic(t), true
}

type delivery struct {
	userID   string
	channel  string // email | sms
	template string
	to       string // email address or E.164 phone
	data     notify.Data
	eventKey string
}

// deliver renders and sends one message now and writes the outbox row (masked, codes and links
// blanked). It returns the row and, for a provider failure, the error (to decide on a retry).
func (s *Server) deliver(ctx context.Context, d delivery) (*store.OutboxItem, error) {
	tpl, _ := notify.TemplateByID(d.template)
	app := s.appURL()
	d.data.AppURL, d.data.PrefsURL = app, app+"/#/profile"
	if tpl.Topic != notify.TopicAccount {
		d.data.UnsubscribeURL = app + "/api/notifications/unsubscribe?t=" + s.unsubscribeToken(d.userID, tpl.Topic)
	}
	item := &store.OutboxItem{At: s.now().UnixMilli(), Channel: d.channel, Template: d.template, UserID: d.userID, Status: "sent"}
	redact := func(t string) string {
		if d.data.Code != "" {
			t = strings.ReplaceAll(t, d.data.Code, "••••••")
		}
		if d.data.Link != "" {
			t = strings.ReplaceAll(t, d.data.Link, "[reset link]")
		}
		return t
	}

	var sendErr error
	if d.channel == "email" {
		item.To = notify.MaskEmail(d.to)
		m := notify.RenderEmail(d.template, d.data)
		item.Subject, item.Text = m.Subject, redact(m.Text)
		suppressed, err := s.store.Suppressed(ctx, d.to)
		switch {
		case err != nil:
			return nil, err
		case suppressed:
			item.Status, item.Reason = "skipped", "address bounced or complained"
		case s.cfg.Notify.SkipTestAddresses && notify.IsTestAddress(d.to):
			item.Status, item.Reason = "skipped", "test address (example or test domain)"
		case s.cfg.Notify.Email == nil:
			item.Status, item.Reason = "skipped", "email isn't set up on this server"
			if s.cfg.Notify.Dev && d.template == "password-reset" {
				// Dev only, as with phone codes below: the link can't arrive any other way.
				s.log.Warn("DEV: email not set up; reset link shown here instead of emailed", "user", d.userID, "link", d.data.Link)
			}
		default:
			unsub := ""
			if tpl.Topic != notify.TopicAccount {
				unsub = d.data.UnsubscribeURL
			}
			item.ProviderID, sendErr = notify.SendEmail(ctx, *s.cfg.Notify.Email, notify.OutgoingEmail{
				To: d.to, Subject: m.Subject, HTML: m.HTML, Text: m.Text, IdempotencyKey: d.eventKey, UnsubscribeURL: unsub,
				Meta: map[string]string{"template": d.template},
			})
		}
	} else {
		item.To = notify.MaskPhone(d.to)
		m := notify.RenderSMS(d.template, d.data)
		item.Text = redact(m.Text)
		if s.cfg.Notify.SMS == nil {
			item.Status, item.Reason = "skipped", "SMS isn't set up on this server"
			if s.cfg.Notify.Dev && d.template == "phone-code" {
				// Dev only, and only when no SMS provider is configured: there is no other way to see the code.
				s.log.Warn("DEV: SMS not set up; phone code shown here instead of texted", "user", d.userID, "code", d.data.Code)
			}
		} else {
			item.ProviderID, sendErr = notify.SendSMS(ctx, *s.cfg.Notify.SMS, d.to, m.Text, d.template == "phone-code")
		}
	}
	if sendErr != nil {
		item.Status, item.Reason = "failed", sendErr.Error()
	}
	if err := s.store.AddOutbox(ctx, item); err != nil {
		return nil, err
	}
	return item, sendErr
}

// ── Who gets what ────────────────────────────────────────────────────────

func inQuietHours(t time.Time) bool {
	h := t.UTC().Hour()
	return h >= quietFromHour || h < quietToHour
}

// quietEnd is the next 08:00 GMT after t.
func quietEnd(t time.Time) time.Time {
	t = t.UTC()
	end := time.Date(t.Year(), t.Month(), t.Day(), quietToHour, 0, 0, 0, time.UTC)
	if !t.Before(end) {
		end = end.Add(24 * time.Hour)
	}
	return end
}

// notifyUser queues a templated message for a player on every channel their settings allow.
// Account messages go by email only and always. eventKey makes a repeat of the same event a no-op.
func (s *Server) notifyUser(ctx context.Context, userID, template string, data notify.Data, eventKey string) {
	tpl, ok := notify.TemplateByID(template)
	if !ok {
		s.log.Error("unknown template", "template", template)
		return
	}
	channels := []string{"email"}
	if tpl.Topic != notify.TopicAccount {
		prefs, err := s.store.Prefs(ctx, userID)
		if err != nil {
			s.log.Error("load prefs", "err", err)
			return
		}
		ch := prefs.Topics[string(tpl.Topic)]
		channels = nil
		if ch.Email {
			channels = append(channels, "email")
		}
		if ch.SMS && tpl.SMS && prefs.Phone != "" {
			channels = append(channels, "sms")
		}
	}
	raw, _ := json.Marshal(data)
	now := s.now()
	for _, c := range channels {
		notBefore := now
		if c == "sms" && tpl.Topic != notify.TopicAccount && inQuietHours(now) {
			notBefore = quietEnd(now)
		}
		if _, err := s.store.Enqueue(ctx, store.Job{EventKey: eventKey + ":" + c, UserID: userID, Channel: c, Template: template, Data: raw, NotBefore: notBefore.UnixMilli()}, now.UnixMilli()); err != nil {
			s.log.Error("enqueue", "template", template, "err", err)
		}
	}
}

// RunNotifications sends queued messages and fires the timed reminders until ctx ends.
func (s *Server) RunNotifications(ctx context.Context) {
	send := time.NewTicker(2 * time.Second)
	scan := time.NewTicker(time.Minute)
	defer send.Stop()
	defer scan.Stop()
	s.scanReminders(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-send.C:
			if err := s.SendDue(ctx); err != nil && ctx.Err() == nil {
				s.log.Error("send queued notifications", "err", err)
			}
		case <-scan.C:
			s.scanReminders(ctx)
		}
	}
}

// SendDue sends every queued message that is due, re-checking the player's settings at send time.
func (s *Server) SendDue(ctx context.Context) error {
	now := s.now()
	jobs, err := s.store.DueJobs(ctx, now.UnixMilli(), 50)
	if err != nil {
		return err
	}
	for _, j := range jobs {
		if err := s.sendJob(ctx, j); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) sendJob(ctx context.Context, j store.Job) error {
	now := s.now()
	tpl, _ := notify.TemplateByID(j.Template)
	skip := func(to, reason string) error {
		item := &store.OutboxItem{At: now.UnixMilli(), Channel: j.Channel, Template: j.Template, UserID: j.UserID, To: to, Text: "", Status: "skipped", Reason: reason}
		if err := s.store.AddOutbox(ctx, item); err != nil {
			return err
		}
		return s.store.FinishJob(ctx, j.ID, now.UnixMilli())
	}
	var data notify.Data
	if err := json.Unmarshal(j.Data, &data); err != nil {
		// Never send a message with blanks where its details should be.
		s.log.Error("notification job has unreadable data", "job", j.ID, "template", j.Template, "err", err)
		return skip("", "message data was unreadable")
	}
	u, err := s.store.UserByID(ctx, j.UserID)
	if errors.Is(err, store.ErrNotFound) {
		return s.store.FinishJob(ctx, j.ID, now.UnixMilli())
	}
	if err != nil {
		return err
	}
	if u.Status != "active" {
		return skip(notify.MaskEmail(u.Email), "account suspended")
	}
	prefs, err := s.store.Prefs(ctx, u.ID)
	if err != nil {
		return err
	}
	if tpl.Topic != notify.TopicAccount {
		ch := prefs.Topics[string(tpl.Topic)]
		if (j.Channel == "email" && !ch.Email) || (j.Channel == "sms" && !ch.SMS) {
			return skip(notify.MaskEmail(u.Email), "opted out")
		}
	}
	to := u.Email
	if j.Channel == "sms" {
		if prefs.Phone == "" {
			return skip("—", "no confirmed phone")
		}
		to = prefs.Phone
		if tpl.Topic != notify.TopicAccount && inQuietHours(now) {
			return s.store.RetryJob(ctx, j.ID, quietEnd(now).UnixMilli())
		}
	}
	data.Name = u.Name
	_, sendErr := s.deliver(ctx, delivery{userID: u.ID, channel: j.Channel, template: j.Template, to: to, data: data, eventKey: j.EventKey})
	var pe *notify.ProviderError
	if errors.As(sendErr, &pe) && pe.Retryable && j.Attempts+1 < maxAttempts {
		wait := pe.RetryAfter
		if wait <= 0 {
			wait = time.Duration(1<<j.Attempts) * time.Minute // 1, 2, 4, 8, 16 min
		}
		return s.store.RetryJob(ctx, j.ID, now.Add(wait).UnixMilli())
	}
	if j.Channel == "email" && s.cfg.Notify.Email != nil {
		time.Sleep(550 * time.Millisecond) // Emailit and Resend both allow 2 a second by default
	}
	return s.store.FinishJob(ctx, j.ID, now.UnixMilli())
}

// scanReminders queues "daily points ready" and "tournament starting" messages.
func (s *Server) scanReminders(ctx context.Context) {
	now := s.now()
	ms := now.UnixMilli()
	day := now.UTC().Format("2006-01-02")

	ready, err := s.store.DailyReady(ctx, now.Add(-5*time.Minute).UnixMilli(), ms)
	if err != nil {
		s.log.Error("daily-ready scan", "err", err)
	}
	for _, r := range ready {
		// At most once a day per player.
		s.notifyUser(ctx, r.UserID, "daily-ready", notify.Data{Name: r.Name, Points: int(dailyPoints / 100)}, "daily-ready:"+r.UserID+":"+day)
	}

	soon, err := s.store.StartingSoon(ctx, ms, now.Add(10*time.Minute).UnixMilli())
	if err != nil {
		s.log.Error("tournament reminder scan", "err", err)
	}
	for _, t := range soon {
		players, err := s.store.TournamentPlayers(ctx, t.ID)
		if err != nil {
			s.log.Error("tournament players", "err", err)
			continue
		}
		at := time.UnixMilli(t.StartsAt).UTC().Format("15:04") + " GMT"
		for _, p := range players {
			s.notifyUser(ctx, p.UserID, "tournament-starting", notify.Data{Name: p.Name, Tournament: t.Name, StartsAt: at}, "tournament-starting:"+t.ID+":"+p.UserID)
		}
	}
	if err := s.store.PruneJobs(ctx, now.Add(-30*24*time.Hour).UnixMilli()); err != nil {
		s.log.Error("prune queue", "err", err)
	}
}

// inviteRewarded is called by the round engine when an invited friend qualifies.
func (s *Server) inviteRewarded(inviterID, friendID, friendName string) {
	s.notifyUser(context.Background(), inviterID, "invite-reward", notify.Data{Friend: friendName, Points: 20}, "invite-reward:"+inviterID+":"+friendID)
}

// ── Password reset ───────────────────────────────────────────────────────

// sendPasswordReset emails a single-use link. Runs in the background so the response time is the
// same whether or not the account exists.
func (s *Server) sendPasswordReset(email string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	u, err := s.store.UserByEmail(ctx, email)
	if err != nil || u.Status != "active" {
		return
	}
	token, err := s.store.CreateReset(ctx, u.ID, s.now().Add(resetTTL).UnixMilli())
	if err != nil {
		s.log.Error("create reset", "err", err)
		return
	}
	link := s.appURL() + "/#/reset?token=" + token
	_, err = s.deliver(ctx, delivery{userID: u.ID, channel: "email", template: "password-reset", to: u.Email,
		data: notify.Data{Name: u.Name, Link: link, Minutes: int(resetTTL.Minutes())}, eventKey: "password-reset:" + token[:16]})
	if err != nil {
		s.log.Error("send reset email", "user", u.ID, "err", err)
	}
}

// POST /api/auth/password-reset/confirm { token, password } — not in API.md yet: the reset link's page.
func (s *Server) confirmPasswordReset(w http.ResponseWriter, r *http.Request) {
	var in struct{ Token, Password string }
	if !readJSON(w, r, &in) {
		return
	}
	if !s.limits.allow("reset-confirm:ip:"+s.clientIP(r), 10, time.Hour) {
		writeError(w, 429, "Too many tries — try again later")
		return
	}
	switch {
	case len(in.Password) < 8:
		writeError(w, 400, "Use at least 8 characters for your password")
		return
	case len(in.Password) > 200:
		writeError(w, 400, "That password is too long")
		return
	}
	release, ok := s.hashSlot(w, r)
	if !ok {
		return
	}
	hash := hashPassword(in.Password)
	release()
	userID, err := s.store.UseReset(r.Context(), in.Token, hash, s.now().UnixMilli())
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, 400, "That reset link has expired or was already used — ask for a new one")
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	s.log.Info("password reset", "user", userID)
	w.WriteHeader(http.StatusNoContent)
}

// ── Player settings ──────────────────────────────────────────────────────

type prefsOut struct {
	Email        string                    `json:"email"`
	Phone        *string                   `json:"phone"`
	PhonePending *string                   `json:"phonePending"`
	Topics       map[string]store.Channels `json:"topics"`
}

func prefsJSON(u *store.User, p *store.Prefs) prefsOut {
	out := prefsOut{Email: u.Email, Topics: p.Topics}
	if p.Phone != "" {
		out.Phone = &p.Phone
	}
	if p.PhonePending != "" {
		out.PhonePending = &p.PhonePending
	}
	return out
}

func (s *Server) getPrefs(w http.ResponseWriter, r *http.Request, u *store.User) {
	p, err := s.store.Prefs(r.Context(), u.ID)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, 200, prefsJSON(u, p))
}

// PATCH /api/me/notifications { topics: { team: { email, sms }, … } } — SMS stays off without a confirmed phone.
func (s *Server) patchPrefs(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct {
		Topics map[string]*store.Channels `json:"topics"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	p, err := s.store.Prefs(r.Context(), u.ID)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	for t, ch := range in.Topics {
		if _, known := p.Topics[t]; !known || ch == nil {
			continue
		}
		p.Topics[t] = store.Channels{Email: ch.Email, SMS: ch.SMS && p.Phone != ""}
	}
	if err := s.store.SavePrefs(r.Context(), u.ID, p); err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, 200, prefsJSON(u, p))
}

var (
	phoneJunk = regexp.MustCompile(`[\s().-]`)
	nonDigit  = regexp.MustCompile(`\D`)
	addrRe    = regexp.MustCompile(`[^\s<>@"]+@[^\s<>@"]+\.[^\s<>@"]+`)
)
var phoneRe = regexp.MustCompile(`^\+[1-9]\d{7,14}$`)

func normalisePhone(raw string) string {
	p := phoneJunk.ReplaceAllString(strings.TrimSpace(raw), "")
	if strings.HasPrefix(p, "00") {
		p = "+" + p[2:]
	}
	if !phoneRe.MatchString(p) {
		return ""
	}
	return p
}

func (s *Server) codeHash(userID, phone, code string) string {
	mac := hmac.New(sha256.New, []byte(s.cfg.Notify.Secret))
	fmt.Fprintf(mac, "phone-code|%s|%s|%s", userID, phone, code)
	return hex.EncodeToString(mac.Sum(nil))
}

// POST /api/me/phone { phone } — texts a 6-digit code. One per 60 s and 5 a day per account and
// per number, plus caps per IP and per country prefix (SMS pumping is the main abuse). Never returns the code.
func (s *Server) startPhoneCheck(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct{ Phone string }
	if !readJSON(w, r, &in) {
		return
	}
	phone := normalisePhone(in.Phone)
	if phone == "" {
		writeError(w, 400, "Enter the number with its country code, like +233 20 123 4567")
		return
	}
	cc := notify.ToBMSNumber(phone)
	if cc == "" {
		writeError(w, 422, "Texts can reach numbers in Ghana, Senegal and Côte d'Ivoire for now")
		return
	}
	now := s.now()
	ip := s.clientIP(r)
	c, err := s.store.PhoneSendCounts(r.Context(), u.ID, phone, ip, phone[:4], now.Add(-24*time.Hour).UnixMilli())
	if err != nil {
		s.internal(w, r, err)
		return
	}
	last := max(c.UserLast, c.PhoneLast)
	switch wait := time.Minute - now.Sub(time.UnixMilli(last)); {
	case last > 0 && wait > 0:
		writeError(w, 429, fmt.Sprintf("Wait %d s before asking for another code", int(wait.Seconds()+0.999)))
		return
	case c.UserDay >= 5 || c.PhoneDay >= 5:
		writeError(w, 429, "Too many codes today. Try again tomorrow")
		return
	case c.IPDay >= 10 || c.CCDay >= ccDailyCap:
		writeError(w, 429, "We can't send more codes right now. Try again later")
		return
	}
	n, _ := rand.Int(rand.Reader, big.NewInt(1_000_000))
	code := fmt.Sprintf("%06d", n.Int64())
	p, err := s.store.Prefs(r.Context(), u.ID)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	p.PhonePending, p.CodeHash, p.CodeExpires, p.CodeTries = phone, s.codeHash(u.ID, phone, code), now.Add(codeTTL).UnixMilli(), 0
	if err := s.store.SavePrefs(r.Context(), u.ID, p); err != nil {
		s.internal(w, r, err)
		return
	}
	if err := s.store.RecordPhoneSend(r.Context(), u.ID, phone, ip, now.UnixMilli()); err != nil {
		s.internal(w, r, err)
		return
	}
	_, err = s.deliver(r.Context(), delivery{userID: u.ID, channel: "sms", template: "phone-code", to: phone,
		data: notify.Data{Name: u.Name, Code: code, Minutes: int(codeTTL.Minutes())}, eventKey: "phone-code:" + u.ID + ":" + fmt.Sprint(now.UnixMilli())})
	var pe *notify.ProviderError
	if errors.As(err, &pe) {
		writeError(w, 502, "We couldn't send the text just now — try again in a minute")
		return
	}
	if err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, 200, struct{}{})
}

// POST /api/me/phone/confirm { code } — 10 minutes, 5 tries.
func (s *Server) confirmPhone(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct{ Code string }
	if !readJSON(w, r, &in) {
		return
	}
	p, err := s.store.Prefs(r.Context(), u.ID)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	now := s.now().UnixMilli()
	code := nonDigit.ReplaceAllString(in.Code, "")
	switch {
	case p.PhonePending == "" || p.CodeHash == "":
		writeError(w, 400, "Ask for a code first")
		return
	case now > p.CodeExpires:
		p.CodeHash, p.CodeExpires = "", 0
		if err := s.store.SavePrefs(r.Context(), u.ID, p); err != nil {
			s.log.Error("clear expired phone code", "user", u.ID, "err", err)
		}
		writeError(w, 400, "That code expired. Ask for a new one")
		return
	case p.CodeTries >= codeTries:
		writeError(w, 400, "Too many tries. Ask for a new code")
		return
	case !hmac.Equal([]byte(s.codeHash(u.ID, p.PhonePending, code)), []byte(p.CodeHash)):
		p.CodeTries++
		if err := s.store.SavePrefs(r.Context(), u.ID, p); err != nil {
			s.internal(w, r, err)
			return
		}
		writeError(w, 400, fmt.Sprintf("That code isn't right (%d tries left)", codeTries-p.CodeTries))
		return
	}
	p.Phone, p.PhonePending, p.CodeHash, p.CodeExpires, p.CodeTries = p.PhonePending, "", "", 0, 0
	if err := s.store.SavePrefs(r.Context(), u.ID, p); err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, 200, prefsJSON(u, p))
}

// DELETE /api/me/phone — forgets the number and turns every SMS topic off.
func (s *Server) removePhone(w http.ResponseWriter, r *http.Request, u *store.User) {
	p, err := s.store.Prefs(r.Context(), u.ID)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	p.Phone, p.PhonePending, p.CodeHash, p.CodeExpires, p.CodeTries = "", "", "", 0, 0
	for t, ch := range p.Topics {
		ch.SMS = false
		p.Topics[t] = ch
	}
	if err := s.store.SavePrefs(r.Context(), u.ID, p); err != nil {
		s.internal(w, r, err)
		return
	}
	writeJSON(w, 200, prefsJSON(u, p))
}

// ── One-click unsubscribe (List-Unsubscribe) ─────────────────────────────

const unsubPage = `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Skyvult</title></head>
<body style="margin:0;background:#10132A;color:#F8FAFC;font:16px/1.5 Inter,Segoe UI,Arial,sans-serif"><div style="max-width:440px;margin:60px auto;padding:24px">%s</div></body></html>`

// GET shows a confirm button (so link scanners that open URLs can't unsubscribe anyone);
// POST (the button, or the mail app's one-click) turns that topic's email off.
func (s *Server) unsubscribe(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("t")
	userID, topic, ok := s.checkUnsubscribeToken(token)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	what := map[notify.Topic]string{notify.TopicTeam: "replies from the team", notify.TopicTournaments: "tournament reminders",
		notify.TopicDaily: "daily points reminders", notify.TopicInvites: "invite updates", notify.TopicNews: "Skyvult news"}[topic]
	if !ok || what == "" {
		w.WriteHeader(400)
		fmt.Fprintf(w, unsubPage, `<h1>That link doesn't work</h1><p>Change what you get in Profile → Notifications.</p>`)
		return
	}
	if r.Method == http.MethodGet {
		fmt.Fprintf(w, unsubPage, `<h1>Stop emails about `+html.EscapeString(what)+`?</h1>
<form method="post" action="?t=`+html.EscapeString(token)+`"><button style="padding:12px 20px;border:0;border-radius:12px;background:#C1F162;color:#10132A;font-weight:800;font-size:16px">Unsubscribe</button></form>`)
		return
	}
	p, err := s.store.Prefs(r.Context(), userID)
	if err != nil {
		s.internal(w, r, err)
		return
	}
	ch := p.Topics[string(topic)]
	ch.Email = false
	p.Topics[string(topic)] = ch
	if err := s.store.SavePrefs(r.Context(), userID, p); err != nil {
		s.internal(w, r, err)
		return
	}
	s.log.Info("unsubscribed", "user", userID, "topic", topic)
	fmt.Fprintf(w, unsubPage, `<h1>Done</h1><p>You won't get emails about `+html.EscapeString(what)+` any more. Change it any time in Profile → Notifications.</p>`)
}

// ── Emailit webhook: bounces and complaints stop email to that address ───

func (s *Server) emailitWebhook(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Notify.WebhookSecret == "" {
		writeError(w, 503, "Webhook not set up")
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, 400, "Body too large")
		return
	}
	if !notify.VerifyEmailitWebhook(raw, r.Header.Get("X-Emailit-Signature"), r.Header.Get("X-Emailit-Timestamp"), s.cfg.Notify.WebhookSecret, s.now()) {
		writeError(w, 401, "Bad signature")
		return
	}
	var events []map[string]any
	if err := json.Unmarshal(raw, &events); err != nil {
		var one map[string]any // tolerate a single event object too
		if json.Unmarshal(raw, &one) != nil {
			writeError(w, 400, "Bad payload")
			return
		}
		events = []map[string]any{one}
	}
	now := s.now().UnixMilli()
	for _, ev := range events {
		id, _ := ev["event_id"].(string)
		typ, _ := ev["type"].(string)
		if id != "" {
			first, err := s.store.FirstSeen(r.Context(), id, now)
			if err != nil {
				s.internal(w, r, err)
				return
			}
			if !first {
				continue
			}
		}
		if notify.EmailEventAction(typ) != "stop-address" {
			continue
		}
		for _, addr := range eventAddresses(ev) {
			if err := s.store.Suppress(r.Context(), addr, typ, now); err != nil {
				s.internal(w, r, err)
				return
			}
			s.log.Info("email address suppressed", "to", notify.MaskEmail(addr), "event", typ)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// eventAddresses finds the recipient in a webhook event. Emailit's exact payload isn't in our
// notes, so the usual places are all checked: to / recipient / email, at the top or under data.
func eventAddresses(ev map[string]any) []string {
	var out []string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case string: // "a@b.c" or "Name <a@b.c>"
			if a := addrRe.FindString(x); a != "" {
				out = append(out, strings.ToLower(a))
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			walk(x["email"])
			walk(x["address"])
		}
	}
	for _, m := range []any{ev, ev["data"]} {
		if mm, ok := m.(map[string]any); ok {
			for _, k := range []string{"to", "recipient", "email"} {
				walk(mm[k])
			}
		}
	}
	return out
}

// ── Admin tools ──────────────────────────────────────────────────────────

type outboxOut struct {
	ID       string `json:"id"`
	At       int64  `json:"at"`
	Channel  string `json:"channel"`
	Template string `json:"template"`
	To       string `json:"to"`
	Subject  string `json:"subject,omitempty"`
	Text     string `json:"text"`
	Status   string `json:"status"`
	Reason   string `json:"reason,omitempty"`
}

func outboxJSON(o *store.OutboxItem) outboxOut {
	return outboxOut{o.ID, o.At, o.Channel, o.Template, o.To, o.Subject, o.Text, o.Status, o.Reason}
}

// POST /api/admin/notifications/test { template, channel } — to the admin's own email or phone only.
func (s *Server) testNotification(w http.ResponseWriter, r *http.Request, admin *store.User) {
	var in struct{ Template, Channel string }
	if !readJSON(w, r, &in) {
		return
	}
	tpl, ok := notify.TemplateByID(in.Template)
	switch {
	case !ok:
		writeError(w, 400, "Unknown template")
		return
	case in.Channel != "email" && in.Channel != "sms":
		writeError(w, 400, "Pick email or SMS")
		return
	case in.Channel == "sms" && !tpl.SMS:
		writeError(w, 400, "This message is email only")
		return
	}
	if !s.limits.allow("notify-test:"+admin.ID, 10, 10*time.Minute) {
		writeError(w, 429, "That's a lot of tests — wait a few minutes")
		return
	}
	to := admin.Email
	if in.Channel == "sms" {
		p, err := s.store.Prefs(r.Context(), admin.ID)
		if err != nil {
			s.internal(w, r, err)
			return
		}
		if p.Phone == "" {
			writeError(w, 400, "Add and confirm your phone number in Profile first")
			return
		}
		to = p.Phone
	}
	data := notify.Data{Name: admin.Name, Link: s.appURL() + "/#/reset", Code: "000000", Minutes: 30, Tournament: "Hourly Sprint",
		StartsAt: "in 10 min", Points: 20, Friend: "Ama", Subject: "Test announcement", Text: "This is a test announcement from the Skyvult team."}
	item, err := s.deliver(r.Context(), delivery{userID: admin.ID, channel: in.Channel, template: tpl.ID, to: to, data: data,
		eventKey: "test:" + admin.ID + ":" + fmt.Sprint(s.now().UnixNano())})
	var pe *notify.ProviderError
	if err != nil && !errors.As(err, &pe) {
		s.internal(w, r, err)
		return
	}
	s.audit(admin, "send test "+in.Channel, tpl.ID)
	writeJSON(w, 200, outboxJSON(item))
}

var (
	linkLike  = regexp.MustCompile(`(?i)https?://|www\.`)
	moneyLike = regexp.MustCompile(`(?i)\b(cash|money|prizes?|bonus|jackpot|payout|withdraw|deposit|cedis?|ghs|fcfa|cfa|xof|usd|naira)\b|[$€£₵₦]|\bfree points\b|\bwin\b`)
)

// POST /api/admin/notifications/announce { subject, text, channels } — topic "news", opted-in players only.
// sent: messages queued; skipped: opted-in players we can't reach on that channel (bounced address).
func (s *Server) announce(w http.ResponseWriter, r *http.Request, admin *store.User) {
	var in struct {
		Subject  string   `json:"subject"`
		Text     string   `json:"text"`
		Channels []string `json:"channels"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	subject, text := cleanText(in.Subject, true), cleanText(in.Text, false)
	sms, email := false, false
	for _, c := range in.Channels {
		sms = sms || c == "sms"
		email = email || c == "email"
	}
	switch {
	case utf8.RuneCountInString(subject) < 3 || utf8.RuneCountInString(subject) > 120:
		writeError(w, 400, "Add a subject (3–120 characters)")
		return
	case utf8.RuneCountInString(text) < 5:
		writeError(w, 400, "Write the message")
		return
	case utf8.RuneCountInString(text) > 2000:
		writeError(w, 400, "Keep the message under 2,000 characters")
		return
	case sms && utf8.RuneCountInString(text) > 120:
		writeError(w, 400, fmt.Sprintf("Keep SMS announcements to 120 characters (yours: %d)", utf8.RuneCountInString(text)))
		return
	case linkLike.MatchString(text):
		writeError(w, 400, "No links in announcements: they look like phishing in a text message")
		return
	case moneyLike.MatchString(subject + " " + text):
		writeError(w, 400, "Announcements can't mention money, prizes or points offers")
		return
	case !sms && !email:
		writeError(w, 400, "Pick email, SMS or both")
		return
	}
	players, err := s.store.ActivePlayers(r.Context())
	if err != nil {
		s.internal(w, r, err)
		return
	}
	id := store.NewID("a")
	data, _ := json.Marshal(notify.Data{Subject: subject, Text: text})
	now := s.now()
	sent, skipped := 0, 0
	for _, p := range players {
		prefs, err := s.store.Prefs(r.Context(), p.UserID)
		if err != nil {
			s.internal(w, r, err)
			return
		}
		news := prefs.Topics[string(notify.TopicNews)]
		queue := func(channel string, notBefore time.Time) error {
			ok, err := s.store.Enqueue(r.Context(), store.Job{EventKey: "announcement:" + id + ":" + p.UserID + ":" + channel, UserID: p.UserID,
				Channel: channel, Template: "announcement", Data: data, NotBefore: notBefore.UnixMilli()}, now.UnixMilli())
			if ok {
				sent++
			}
			return err
		}
		if email && news.Email {
			if bad, err := s.store.Suppressed(r.Context(), p.Email); err != nil {
				s.internal(w, r, err)
				return
			} else if bad {
				skipped++
			} else if err := queue("email", now); err != nil {
				s.internal(w, r, err)
				return
			}
		}
		if sms && news.SMS {
			if prefs.Phone == "" {
				skipped++
				continue
			}
			at := now
			if inQuietHours(now) {
				at = quietEnd(now)
			}
			if err := queue("sms", at); err != nil {
				s.internal(w, r, err)
				return
			}
		}
	}
	s.log.Info("admin action", "admin", admin.ID, "action", "announcement", "target", id, "queued", sent, "skipped", skipped)
	writeJSON(w, 200, map[string]int{"sent": sent, "skipped": skipped})
}

func (s *Server) listOutbox(w http.ResponseWriter, r *http.Request, _ *store.User) {
	limit := 30
	fmt.Sscan(r.URL.Query().Get("limit"), &limit)
	items, err := s.store.Outbox(r.Context(), min(max(limit, 1), 50))
	if err != nil {
		s.internal(w, r, err)
		return
	}
	out := make([]outboxOut, len(items))
	for i := range items {
		out[i] = outboxJSON(&items[i])
	}
	writeJSON(w, 200, out)
}
