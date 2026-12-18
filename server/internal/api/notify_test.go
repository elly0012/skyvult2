package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/elly0012/skyvult2/server/internal/game"
	"github.com/elly0012/skyvult2/server/internal/notify"
	"github.com/elly0012/skyvult2/server/internal/store"
)

// fakeProviders stands in for Emailit and BMS and records what they were asked to send.
type fakeProviders struct {
	mu     sync.Mutex
	emails []map[string]any
	texts  []map[string]any
	srv    *httptest.Server
}

func newFakeProviders(t *testing.T) *fakeProviders {
	f := &fakeProviders{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.URL.Path {
		case "/emails":
			body["_idempotency"] = r.Header.Get("Idempotency-Key")
			f.emails = append(f.emails, body)
			io.WriteString(w, `{"id":"em_1","status":"accepted"}`)
		case "/sms/quick":
			f.texts = append(f.texts, body)
			io.WriteString(w, `{"status":"success","code":"2000","summary":{"_id":"camp_1","total_sent":1}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeProviders) sentEmails() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.emails...)
}

func (f *fakeProviders) sentTexts() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.texts...)
}

func newNotifyServer(t *testing.T, providers bool) (*httptest.Server, *Server, *fakeProviders) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := game.New(st, log)
	eng.Load(context.Background(), time.Now())
	fake := newFakeProviders(t)
	nc := NotifyConfig{Secret: "test-secret", WebhookSecret: "whsec_test"}
	if providers {
		nc.Email = &notify.EmailConfig{APIKey: "secret_x", From: "Skyvult <hello@mail.skyvult.test>", BaseURL: fake.srv.URL}
		nc.SMS = &notify.BMSConfig{APIKey: "bmskey", Sender: "Skyvult", BaseURL: fake.srv.URL}
	}
	srv := New(Config{AdminEmails: map[string]bool{"boss@skyvult.test": true}, PublicURL: "https://skyvult.test", Notify: nc}, st, eng, log)
	// Daytime by default, so quiet hours don't hold texts back.
	noon := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	srv.now = func() time.Time { return noon }
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() { ts.Close(); st.Close() })
	return ts, srv, fake
}

type prefsResp struct {
	Email        string                    `json:"email"`
	Phone        *string                   `json:"phone"`
	PhonePending *string                   `json:"phonePending"`
	Topics       map[string]store.Channels `json:"topics"`
	Error        string                    `json:"error"`
}

func TestPrefsAndPhone(t *testing.T) {
	ts, srv, fake := newNotifyServer(t, true)
	c := newClient(t, ts)
	u := signUp(t, c, "Kofi", "kofi@example.com")

	var p prefsResp
	c.do("GET", "/api/me/notifications", nil, &p)
	if p.Email != "kofi@example.com" || p.Phone != nil || !p.Topics["team"].Email || p.Topics["news"].Email || p.Topics["daily"].Email || p.Topics["team"].SMS {
		t.Fatalf("defaults: %+v", p)
	}
	c.do("PATCH", "/api/me/notifications", map[string]any{"topics": map[string]any{"news": map[string]bool{"email": true, "sms": true}, "bogus": map[string]bool{"email": true}}}, &p)
	if !p.Topics["news"].Email || p.Topics["news"].SMS || len(p.Topics) != 5 {
		t.Fatalf("SMS must stay off without a phone: %+v", p.Topics)
	}

	var e prefsResp
	if code := c.do("POST", "/api/me/phone", map[string]string{"phone": "12345"}, &e); code != 400 {
		t.Fatalf("bad number: %d", code)
	}
	if code := c.do("POST", "/api/me/phone", map[string]string{"phone": "+1 415 555 0100"}, &e); code != 422 {
		t.Fatalf("US number: %d", code)
	}
	var started map[string]any
	if code := c.do("POST", "/api/me/phone", map[string]string{"phone": "+233 (20) 123-4567"}, &started); code != 200 || len(started) != 0 {
		t.Fatalf("start: %d %v (the code must never come back)", code, started)
	}
	texts := fake.sentTexts()
	if len(texts) != 1 || texts[0]["sms_type"] != "otp" || texts[0]["recipient"].([]any)[0] != "233201234567" {
		t.Fatalf("code text: %v", texts)
	}
	code := regexp.MustCompile(`^(\d{6}) is your Skyvult code`).FindStringSubmatch(texts[0]["message"].(string))
	if code == nil {
		t.Fatalf("message: %q", texts[0]["message"])
	}
	if c.do("POST", "/api/me/phone", map[string]string{"phone": "+233201234567"}, &e); e.Error != "Wait 60 s before asking for another code" {
		t.Fatalf("60-second limit: %q", e.Error)
	}
	// The stored code is a hash, not the code.
	var stored string
	srv.store.DB.QueryRow(`SELECT code_hash FROM notify_prefs WHERE user_id = ?`, u.ID).Scan(&stored)
	if stored == "" || strings.Contains(stored, code[1]) {
		t.Fatalf("code stored in the clear: %q", stored)
	}

	wrong := "000000"
	if code[1] == wrong {
		wrong = "111111"
	}
	if c.do("POST", "/api/me/phone/confirm", map[string]string{"code": wrong}, &e); e.Error != "That code isn't right (4 tries left)" {
		t.Fatalf("wrong code: %q", e.Error)
	}
	if status := c.do("POST", "/api/me/phone/confirm", map[string]string{"code": code[1][:3] + " " + code[1][3:]}, &p); status != 200 || p.Phone == nil || *p.Phone != "+233201234567" || p.PhonePending != nil {
		t.Fatalf("confirm: %d %+v", status, p)
	}
	c.do("PATCH", "/api/me/notifications", map[string]any{"topics": map[string]any{"team": map[string]bool{"email": true, "sms": true}}}, &p)
	if !p.Topics["team"].SMS {
		t.Fatal("SMS should switch on with a confirmed phone")
	}

	// The outbox never shows the code or the full number.
	var out []outboxOut
	boss := newClient(t, ts)
	signUp(t, boss, "Boss", "boss@skyvult.test")
	boss.do("GET", "/api/admin/notifications/outbox", nil, &out)
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), code[1]) || strings.Contains(string(raw), "201234567") || !strings.Contains(string(raw), "+233 •••• 567") {
		t.Fatalf("outbox leaks: %s", raw)
	}

	c.do("DELETE", "/api/me/phone", nil, &p)
	if p.Phone != nil || p.Topics["team"].SMS || p.Topics["news"].SMS {
		t.Fatalf("after removing the phone: %+v", p)
	}
}

func TestPhoneCodeLimits(t *testing.T) {
	ts, srv, _ := newNotifyServer(t, true)
	c := newClient(t, ts)
	signUp(t, c, "Kofi", "kofi@example.com")
	now := srv.now()
	var e prefsResp
	for i := 0; i < 5; i++ {
		srv.now = func() time.Time { return now.Add(time.Duration(i) * 2 * time.Minute) }
		if code := c.do("POST", "/api/me/phone", map[string]string{"phone": "+233201234567"}, &e); code != 200 {
			t.Fatalf("code %d: %d %s", i+1, code, e.Error)
		}
	}
	srv.now = func() time.Time { return now.Add(20 * time.Minute) }
	if c.do("POST", "/api/me/phone", map[string]string{"phone": "+233201234567"}, &e); e.Error != "Too many codes today. Try again tomorrow" {
		t.Fatalf("6th code: %q", e.Error)
	}
	// The number is capped too, whoever asks.
	other := newClient(t, ts)
	signUp(t, other, "Ama", "ama@example.com")
	if other.do("POST", "/api/me/phone", map[string]string{"phone": "+233201234567"}, &e); e.Error != "Too many codes today. Try again tomorrow" {
		t.Fatalf("same number, other account: %q", e.Error)
	}
	// Expiry.
	srv.now = func() time.Time { return now.Add(time.Hour) }
	if c.do("POST", "/api/me/phone/confirm", map[string]string{"code": "123456"}, &e); e.Error != "That code expired. Ask for a new one" {
		t.Fatalf("expired: %q", e.Error)
	}
}

func TestEmailsFlow(t *testing.T) {
	ts, srv, fake := newNotifyServer(t, true)
	ctx := context.Background()
	boss, kofi := newClient(t, ts), newClient(t, ts)
	signUp(t, boss, "Boss", "boss@skyvult.test")
	k := signUp(t, kofi, "Kofi", "kofi@example.com")

	// Welcome email: queued at sign-up, sent by the worker, once.
	if err := srv.SendDue(ctx); err != nil {
		t.Fatal(err)
	}
	srv.SendDue(ctx)
	emails := fake.sentEmails()
	if len(emails) != 2 || emails[1]["subject"] != "Welcome to Skyvult" || emails[1]["to"].([]any)[0] != "kofi@example.com" {
		t.Fatalf("welcome: %d %v", len(emails), emails)
	}
	if _, has := emails[1]["headers"]; has {
		t.Fatal("account email must not carry List-Unsubscribe")
	}

	// A team reply: email on by default, with one-click unsubscribe.
	kofi.do("POST", "/api/chat", map[string]string{"text": "hello"}, nil)
	var reply chatMsg
	boss.do("POST", "/api/admin/chat/"+k.ID, map[string]string{"text": "Hi Kofi, thanks!"}, &reply)
	srv.SendDue(ctx)
	emails = fake.sentEmails()
	last := emails[len(emails)-1]
	if last["subject"] != "The Skyvult team replied" || !strings.Contains(last["text"].(string), `"Hi Kofi, thanks!"`) {
		t.Fatalf("team reply: %v", last)
	}
	if strings.Contains(last["text"].(string)+last["html"].(string), "Boss") {
		t.Fatal("admin name in the reply email")
	}
	unsub := last["headers"].(map[string]any)["List-Unsubscribe"].(string)
	unsubURL := strings.Trim(unsub, "<>")
	if !strings.HasPrefix(unsubURL, "https://skyvult.test/api/notifications/unsubscribe?t=") {
		t.Fatalf("unsubscribe URL: %s", unsubURL)
	}

	// Unsubscribe: GET only asks; POST (one-click) turns team email off.
	path := strings.TrimPrefix(unsubURL, "https://skyvult.test")
	res, _ := http.Get(ts.URL + path)
	page, _ := io.ReadAll(res.Body)
	res.Body.Close()
	var p prefsResp
	kofi.do("GET", "/api/me/notifications", nil, &p)
	if !strings.Contains(string(page), "Stop emails about replies from the team?") || !p.Topics["team"].Email {
		t.Fatalf("GET must not unsubscribe: %v %s", p.Topics["team"], page)
	}
	res, _ = http.Post(ts.URL+path, "application/x-www-form-urlencoded", strings.NewReader("List-Unsubscribe=One-Click"))
	res.Body.Close()
	kofi.do("GET", "/api/me/notifications", nil, &p)
	if res.StatusCode != 200 || p.Topics["team"].Email {
		t.Fatalf("one-click unsubscribe: %d %v", res.StatusCode, p.Topics["team"])
	}
	res, _ = http.Post(ts.URL+"/api/notifications/unsubscribe?t=forged."+"abc", "", nil)
	res.Body.Close()
	if res.StatusCode != 400 {
		t.Fatalf("forged token: %d", res.StatusCode)
	}

	// Opted out now: the next reply is queued for nobody.
	n := len(fake.sentEmails())
	boss.do("POST", "/api/admin/chat/"+k.ID, map[string]string{"text": "One more thing"}, &reply)
	srv.SendDue(ctx)
	if len(fake.sentEmails()) != n {
		t.Fatal("emailed after unsubscribing")
	}

	// Turned off between queueing and sending: skipped at send time.
	kofi.do("PATCH", "/api/me/notifications", map[string]any{"topics": map[string]any{"team": map[string]bool{"email": true}}}, nil)
	boss.do("POST", "/api/admin/chat/"+k.ID, map[string]string{"text": "Queued, then opted out"}, &reply)
	kofi.do("PATCH", "/api/me/notifications", map[string]any{"topics": map[string]any{"team": map[string]bool{"email": false}}}, nil)
	srv.SendDue(ctx)
	var out []outboxOut
	boss.do("GET", "/api/admin/notifications/outbox?limit=1", nil, &out)
	if len(fake.sentEmails()) != n || out[0].Status != "skipped" || out[0].Reason != "opted out" {
		t.Fatalf("opted out at send time: %+v", out)
	}
}

func TestQuietHours(t *testing.T) {
	ts, srv, fake := newNotifyServer(t, true)
	ctx := context.Background()
	boss, kofi := newClient(t, ts), newClient(t, ts)
	signUp(t, boss, "Boss", "boss@skyvult.test")
	k := signUp(t, kofi, "Kofi", "kofi@example.com")
	srv.store.SavePrefs(ctx, k.ID, &store.Prefs{Phone: "+233201234567", Topics: map[string]store.Channels{"team": {SMS: true}}})

	night := time.Date(2026, 12, 14, 22, 30, 0, 0, time.UTC)
	srv.now = func() time.Time { return night }
	boss.do("POST", "/api/admin/chat/"+k.ID, map[string]string{"text": "Late reply"}, nil)
	srv.SendDue(ctx)
	if len(fake.sentTexts()) != 0 {
		t.Fatal("texted at 22:30")
	}
	srv.now = func() time.Time { return time.Date(2026, 12, 15, 8, 0, 1, 0, time.UTC) }
	srv.SendDue(ctx)
	texts := fake.sentTexts()
	if len(texts) != 1 || !strings.HasSuffix(texts[0]["message"].(string), "Opt out in Profile") {
		t.Fatalf("morning text: %v", texts)
	}
}

func TestPasswordReset(t *testing.T) {
	ts, srv, fake := newNotifyServer(t, true)
	c := newClient(t, ts)
	signUp(t, c, "Kofi", "kofi@example.com")
	srv.SendDue(context.Background()) // welcome

	var e userResp
	if code := c.do("POST", "/api/auth/password-reset", map[string]string{"email": "kofi@example.com"}, &e); code != 204 {
		t.Fatalf("reset: %d", code)
	}
	c.do("POST", "/api/auth/password-reset", map[string]string{"email": "ghost@example.com"}, &e)
	var resetMail map[string]any
	for i := 0; i < 50 && resetMail == nil; i++ {
		for _, m := range fake.sentEmails() {
			if m["subject"] == "Reset your Skyvult password" {
				resetMail = m
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if resetMail == nil {
		t.Fatal("no reset email")
	}
	time.Sleep(50 * time.Millisecond)
	for _, m := range fake.sentEmails() {
		if m["to"].([]any)[0] == "ghost@example.com" {
			t.Fatal("emailed an address with no account")
		}
	}
	token := regexp.MustCompile(`https://skyvult\.test/#/reset\?token=([0-9a-f]+)`).FindStringSubmatch(resetMail["text"].(string))
	if token == nil {
		t.Fatalf("reset link: %s", resetMail["text"])
	}

	// The outbox keeps no link.
	var out []outboxOut
	boss := newClient(t, ts)
	signUp(t, boss, "Boss", "boss@skyvult.test")
	boss.do("GET", "/api/admin/notifications/outbox", nil, &out)
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), token[1]) || !strings.Contains(string(raw), "[reset link]") {
		t.Fatalf("outbox has the link: %s", raw)
	}

	if code := c.do("POST", "/api/auth/password-reset/confirm", map[string]string{"token": token[1], "password": "short"}, &e); code != 400 {
		t.Fatalf("short password: %d", code)
	}
	if code := c.do("POST", "/api/auth/password-reset/confirm", map[string]string{"token": token[1], "password": "a-new-password"}, &e); code != 204 {
		t.Fatalf("confirm: %d %s", code, e.Error)
	}
	if code := c.do("GET", "/api/me", nil, nil); code != 401 {
		t.Fatalf("old sessions should end: %d", code)
	}
	if code := c.do("POST", "/api/auth/password-reset/confirm", map[string]string{"token": token[1], "password": "another-password"}, &e); code != 400 {
		t.Fatalf("reused link: %d", code)
	}
	if code := c.do("POST", "/api/auth/signin", map[string]string{"email": "kofi@example.com", "password": "hunter2hunter2"}, &e); code != 401 {
		t.Fatalf("old password: %d", code)
	}
	if code := c.do("POST", "/api/auth/signin", map[string]string{"email": "kofi@example.com", "password": "a-new-password"}, &e); code != 200 {
		t.Fatalf("new password: %d", code)
	}
	// Expired link.
	c.do("POST", "/api/auth/password-reset", map[string]string{"email": "kofi@example.com"}, &e)
	time.Sleep(100 * time.Millisecond)
	var tok string
	for _, m := range fake.sentEmails() {
		if mm := regexp.MustCompile(`token=([0-9a-f]+)`).FindStringSubmatch(fmt.Sprint(m["text"])); mm != nil {
			tok = mm[1]
		}
	}
	now := srv.now()
	srv.now = func() time.Time { return now.Add(31 * time.Minute) }
	if code := c.do("POST", "/api/auth/password-reset/confirm", map[string]string{"token": tok, "password": "late-password"}, &e); code != 400 {
		t.Fatalf("expired link: %d", code)
	}
}

func signWebhook(body []byte, at time.Time) (string, string) {
	ts := fmt.Sprint(at.Unix())
	mac := hmac.New(sha256.New, []byte("whsec_test"))
	mac.Write([]byte(ts + "." + string(body)))
	return hex.EncodeToString(mac.Sum(nil)), ts
}

func TestBounceWebhook(t *testing.T) {
	ts, srv, fake := newNotifyServer(t, true)
	ctx := context.Background()
	kofi := newClient(t, ts)
	signUp(t, kofi, "Kofi", "kofi@example.com")
	srv.SendDue(ctx)

	body := []byte(`[{"event_id":"ev_1","type":"email.bounced","data":{"to":"Kofi <KOFI@example.com>"}}]`)
	post := func(sig, stamp string) int {
		req, _ := http.NewRequest("POST", ts.URL+"/api/webhooks/emailit", strings.NewReader(string(body)))
		req.Header.Set("X-Emailit-Signature", sig)
		req.Header.Set("X-Emailit-Timestamp", stamp)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := post("deadbeef", fmt.Sprint(srv.now().Unix())); code != 401 {
		t.Fatalf("bad signature: %d", code)
	}
	sig, stamp := signWebhook(body, srv.now())
	if code := post(sig, stamp); code != 204 {
		t.Fatalf("webhook: %d", code)
	}
	if code := post(sig, stamp); code != 204 { // the same event again is ignored
		t.Fatalf("repeat: %d", code)
	}
	if bad, _ := srv.store.Suppressed(ctx, "kofi@example.com"); !bad {
		t.Fatal("bounced address not suppressed")
	}
	n := len(fake.sentEmails())
	kofi.do("POST", "/api/auth/password-reset", map[string]string{"email": "kofi@example.com"}, nil)
	time.Sleep(150 * time.Millisecond)
	if len(fake.sentEmails()) != n {
		t.Fatal("emailed a bounced address")
	}
}

func TestAnnouncementsAndAdminTools(t *testing.T) {
	ts, srv, fake := newNotifyServer(t, true)
	ctx := context.Background()
	boss, kofi, ama := newClient(t, ts), newClient(t, ts), newClient(t, ts)
	signUp(t, boss, "Boss", "boss@skyvult.test")
	signUp(t, kofi, "Kofi", "kofi@example.com")
	signUp(t, ama, "Ama", "ama@example.com")
	srv.SendDue(ctx)
	kofi.do("PATCH", "/api/me/notifications", map[string]any{"topics": map[string]any{"news": map[string]bool{"email": true}}}, nil)

	var e userResp
	ann := func(subject, text string, channels ...string) int {
		return boss.do("POST", "/api/admin/notifications/announce", map[string]any{"subject": subject, "text": text, "channels": channels}, &e)
	}
	for _, bad := range [][]string{
		{"Hi", "Too short subject"}, {"New room", "Go to www.skyvult.test now"}, {"New room", "Win cash in the new room"},
		{"Free stuff", "Get free points today!"}, {"New room", "Calm Waters is live"},
	} {
		chans := []string{"email"}
		if bad[0] == "New room" && bad[1] == "Calm Waters is live" {
			chans = nil
		}
		if code := ann(bad[0], bad[1], chans...); code != 400 {
			t.Fatalf("%v accepted: %d", bad, code)
		}
	}
	if code := ann("New room", strings.Repeat("a", 121), "sms"); code != 400 || !strings.Contains(e.Error, "120 characters") {
		t.Fatalf("long SMS: %d %q", code, e.Error)
	}
	var res struct{ Sent, Skipped int }
	if code := boss.do("POST", "/api/admin/notifications/announce", map[string]any{"subject": "New room: Calm Waters", "text": "A slower chart is live now.", "channels": []string{"email", "sms"}}, &res); code != 200 || res.Sent != 1 || res.Skipped != 0 {
		t.Fatalf("announce: %d %+v %s", code, res, e.Error)
	}
	srv.SendDue(ctx)
	last := fake.sentEmails()[len(fake.sentEmails())-1]
	if last["subject"] != "New room: Calm Waters" || last["to"].([]any)[0] != "kofi@example.com" {
		t.Fatalf("announcement: %v", last)
	}

	// Test message to the admin's own address, rendered with sample data.
	var item outboxOut
	if code := boss.do("POST", "/api/admin/notifications/test", map[string]string{"template": "phone-code", "channel": "email"}, &item); code != 200 {
		t.Fatalf("test: %d", code)
	}
	if item.Status != "sent" || item.To != "b***@skyvult.test" || strings.Contains(item.Text, "000000") {
		t.Fatalf("test item: %+v", item)
	}
	if code := boss.do("POST", "/api/admin/notifications/test", map[string]string{"template": "welcome", "channel": "sms"}, &e); code != 400 || e.Error != "This message is email only" {
		t.Fatalf("email-only by SMS: %d %q", code, e.Error)
	}
	if code := boss.do("POST", "/api/admin/notifications/test", map[string]string{"template": "test", "channel": "sms"}, &e); code != 400 {
		t.Fatalf("SMS test without a phone: %d", code)
	}
	if code := kofi.do("POST", "/api/admin/notifications/test", map[string]string{"template": "test", "channel": "email"}, &e); code != 403 {
		t.Fatalf("player: %d", code)
	}
	var out []outboxOut
	boss.do("GET", "/api/admin/notifications/outbox?limit=100", nil, &out)
	if len(out) == 0 || len(out) > 50 || out[0].ID != item.ID {
		t.Fatalf("outbox newest first, max 50: %d", len(out))
	}
	for _, o := range out {
		if strings.Contains(o.To, "kofi@") || strings.Contains(o.To, "boss@") {
			t.Fatalf("unmasked address: %+v", o)
		}
	}
}

func TestWithoutProviders(t *testing.T) {
	ts, srv, _ := newNotifyServer(t, false)
	c := newClient(t, ts)
	signUp(t, c, "Kofi", "kofi@example.com")
	srv.SendDue(context.Background())
	var e prefsResp
	if code := c.do("POST", "/api/me/phone", map[string]string{"phone": "+233201234567"}, &e); code != 200 {
		t.Fatalf("phone check with no SMS provider: %d %s", code, e.Error)
	}
	boss := newClient(t, ts)
	signUp(t, boss, "Boss", "boss@skyvult.test")
	var out []outboxOut
	boss.do("GET", "/api/admin/notifications/outbox", nil, &out)
	reasons := map[string]bool{}
	for _, o := range out {
		reasons[o.Reason] = o.Status == "skipped"
	}
	if !reasons["email isn't set up on this server"] || !reasons["SMS isn't set up on this server"] {
		t.Fatalf("outbox without providers: %+v", out)
	}
}

func TestInviteRewardNotifies(t *testing.T) {
	ts, srv, fake := newNotifyServer(t, true)
	ctx := context.Background()
	host, friend := newClient(t, ts), newClient(t, ts)
	h := signUp(t, host, "Mika", "mika@example.com")
	friend.do("POST", "/api/auth/signup", map[string]string{"name": "Juno", "email": "juno@example.com", "password": "hunter2hunter2", "referralCode": h.ReferralCode}, nil)
	srv.SendDue(ctx)
	srv.now = time.Now // the engine and the picks run on the real clock here
	for i := 0; i < game.QualifyRounds; i++ {
		sub, leave, _ := srv.engine.Subscribe("calm", "")
		st := <-sub.C
		leave()
		friend.do("POST", "/api/rooms/calm/rounds/"+st.RoundID+"/prediction", map[string]string{"pick": "up"}, nil)
		lock := time.UnixMilli(st.PhaseEndsAt)
		srv.engine.Step(ctx, lock)
		srv.engine.Step(ctx, lock.Add(game.LockedFor))
		srv.engine.Step(ctx, lock.Add(game.LockedFor+game.ShowFor))
	}
	srv.SendDue(ctx)
	last := fake.sentEmails()[len(fake.sentEmails())-1]
	if last["subject"] != "Juno played 4 rounds: +20 points" || last["to"].([]any)[0] != "mika@example.com" {
		t.Fatalf("invite reward email: %v", last["subject"])
	}
}

// The real server never emails reserved test domains, such as load-test accounts.
func TestTestAddressesNotEmailed(t *testing.T) {
	ts, srv, fake := newNotifyServer(t, true)
	srv.cfg.Notify.SkipTestAddresses = true
	ctx := context.Background()
	signUp(t, newClient(t, ts), "Load", "load-1-1@loadtest.example")
	signUp(t, newClient(t, ts), "Ama", "ama@skyvult.com")
	srv.SendDue(ctx)
	emails := fake.sentEmails()
	if len(emails) != 1 || emails[0]["to"].([]any)[0] != "ama@skyvult.com" {
		t.Fatalf("sent: %v", emails)
	}
	var reason string
	srv.store.DB.QueryRow(`SELECT reason FROM outbox WHERE status = 'skipped'`).Scan(&reason)
	if reason != "test address (example or test domain)" {
		t.Fatalf("outbox reason: %q", reason)
	}
}
