package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var sample = Data{
	Name: "Kofi", Link: "https://skyvult.com/reset#token", Code: "482915", Minutes: 30,
	Tournament: "Hourly Sprint", StartsAt: "18:00", Points: 20, Friend: "Ama",
	Subject: "New room: Calm Waters", Text: "A slower chart for warming up is live now. See you in the rooms!",
	AppURL: "https://skyvult.com", PrefsURL: "https://skyvult.com/#/profile", UnsubscribeURL: "https://skyvult.com/u/abc",
}

func findNode() string {
	if p, err := exec.LookPath("node"); err == nil {
		return p
	}
	matches, _ := filepath.Glob(filepath.Join(os.Getenv("HOME"), ".nvm/versions/node/*/bin/node"))
	if len(matches) > 0 {
		return matches[len(matches)-1]
	}
	return ""
}

// Renders every template with the front end's templates.ts (via Node) and with this port, and
// compares them byte for byte: the app's previews must be exactly what players receive.
func TestTemplatesMatchFrontend(t *testing.T) {
	node := findNode()
	ts, _ := filepath.Abs("../../../frontend/src/notifications/templates.ts")
	if node == "" {
		t.Skip("node not installed")
	}
	if _, err := os.Stat(ts); err != nil {
		t.Skip("front end not next to the server")
	}
	cases := map[string]Data{
		"sample":  sample,
		"empty":   {},
		"unicode": {Name: "Aïcha “Ace”", Text: strings.Repeat("Long <b>text</b> & 'quotes' — ", 20), Friend: "Ébo", Tournament: "Cup – Night", AppURL: "http://localhost:5173"},
	}
	script := filepath.Join(t.TempDir(), "render.mts")
	os.WriteFile(script, []byte(`import { TEMPLATES, renderEmail, renderSms } from `+jsonString("file://"+ts)+`
const cases = JSON.parse(process.argv[2])
const out = {}
for (const [name, raw] of Object.entries(cases)) {
  const d = Object.fromEntries(Object.entries(raw).filter(([, v]) => v !== '' && v !== 0))
  for (const t of TEMPLATES) {
    out[name + ':' + t.id + ':email'] = renderEmail(t.id, d)
    out[name + ':' + t.id + ':sms'] = renderSms(t.id, d)
  }
}
console.log(JSON.stringify(out))
`), 0o644)
	arg, _ := json.Marshal(cases)
	cmd := exec.Command(node, script, string(arg))
	cmd.Stderr = os.Stderr
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	var front map[string]json.RawMessage
	if err := json.Unmarshal(raw, &front); err != nil {
		t.Fatal(err)
	}
	for name, d := range cases {
		for _, tpl := range Templates {
			for kind, got := range map[string]any{"email": RenderEmail(tpl.ID, d), "sms": RenderSMS(tpl.ID, d)} {
				key := name + ":" + tpl.ID + ":" + kind
				want := front[key]
				gotJSON, _ := json.Marshal(got)
				if !jsonEqual(t, want, gotJSON) {
					t.Errorf("%s differs\nfront end: %s\ngo:        %s", key, want, gotJSON)
				}
			}
		}
	}
}

func jsonString(s string) string { b, _ := json.Marshal(s); return string(b) }

func jsonEqual(t *testing.T, a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	xa, _ := json.Marshal(x)
	ya, _ := json.Marshal(y)
	return string(xa) == string(ya)
}

func TestSMSRules(t *testing.T) {
	for _, tpl := range Templates {
		if !tpl.SMS {
			continue
		}
		m := RenderSMS(tpl.ID, sample)
		if m.Segments != 1 {
			t.Errorf("%s: %d segments (%d chars)", tpl.ID, m.Segments, len(m.Text))
		}
		if tpl.Topic != TopicAccount && !strings.HasSuffix(m.Text, "Opt out in Profile") {
			t.Errorf("%s: no opt-out line: %q", tpl.ID, m.Text)
		}
	}
}

// ── Providers (no network: fake servers) ─────────────────────────────────

type captured struct {
	path, query string
	header      http.Header
	body        map[string]any
}

func fakeProvider(t *testing.T, status int, reply string, headers map[string]string) (*httptest.Server, *captured) {
	c := &captured{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.path, c.query, c.header = r.URL.Path, r.URL.RawQuery, r.Header
		b, _ := io.ReadAll(r.Body)
		c.body = nil // fresh per request
		json.Unmarshal(b, &c.body)
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
		io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv, c
}

func TestEmailitRequest(t *testing.T) {
	srv, c := fakeProvider(t, 200, `{"object":"email","id":"em_1","status":"accepted"}`, nil)
	id, err := SendEmail(context.Background(), EmailConfig{APIKey: "secret_test", From: "Skyvult <hello@mail.skyvult.com>", BaseURL: srv.URL},
		OutgoingEmail{To: "kofi@example.com", Subject: "Hi", HTML: "<p>Hi</p>", Text: "Hi", IdempotencyKey: "welcome:u1", UnsubscribeURL: "https://skyvult.com/u/t", Meta: map[string]string{"template": "welcome"}})
	if err != nil || id != "em_1" {
		t.Fatalf("send: %q %v", id, err)
	}
	if c.path != "/emails" || c.header.Get("Authorization") != "Bearer secret_test" || c.header.Get("Idempotency-Key") != "welcome_u1" {
		t.Fatalf("request: %s %v", c.path, c.header)
	}
	h := c.body["headers"].(map[string]any)
	if h["List-Unsubscribe"] != "<https://skyvult.com/u/t>" || h["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" || c.body["tracking"] != false {
		t.Fatalf("body: %v", c.body)
	}
	if to := c.body["to"].([]any); len(to) != 1 || to[0] != "kofi@example.com" {
		t.Fatalf("to: %v", to)
	}
}

func TestEmailitErrors(t *testing.T) {
	srv, _ := fakeProvider(t, 429, `{"error":"Rate limit exceeded","retry_after":1}`, map[string]string{"Retry-After": "1"})
	_, err := SendEmail(context.Background(), EmailConfig{APIKey: "k", BaseURL: srv.URL}, OutgoingEmail{To: "kofi@example.com", IdempotencyKey: "k"})
	pe, ok := err.(*ProviderError)
	if !ok || !pe.Retryable || pe.RetryAfter != time.Second || strings.Contains(pe.Message, "kofi") {
		t.Fatalf("429: %#v", err)
	}
	srv2, _ := fakeProvider(t, 422, `{"error":"Invalid recipient"}`, nil)
	_, err = SendEmail(context.Background(), EmailConfig{APIKey: "k", BaseURL: srv2.URL}, OutgoingEmail{To: "x", IdempotencyKey: "k"})
	if pe := err.(*ProviderError); pe.Retryable || pe.Message != "Emailit 422: Invalid recipient" {
		t.Fatalf("422: %#v", pe)
	}
}

func TestEmailitWebhook(t *testing.T) {
	body := []byte(`[{"event_id":"ev_1","type":"email.bounced"}]`)
	now := time.Unix(1_800_000_000, 0)
	ts := "1800000000"
	mac := hmac.New(sha256.New, []byte("whsec_x"))
	mac.Write([]byte(ts + "." + string(body)))
	sig := hex.EncodeToString(mac.Sum(nil))
	if !VerifyEmailitWebhook(body, sig, ts, "whsec_x", now) {
		t.Fatal("valid signature refused")
	}
	if VerifyEmailitWebhook(body, sig, ts, "whsec_y", now) || VerifyEmailitWebhook([]byte(`[]`), sig, ts, "whsec_x", now) ||
		VerifyEmailitWebhook(body, sig, ts, "whsec_x", now.Add(10*time.Minute)) || VerifyEmailitWebhook(body, "zz", ts, "whsec_x", now) {
		t.Fatal("bad webhook accepted")
	}
	if EmailEventAction("email.complained") != "stop-address" || EmailEventAction("email.delivered") != "delivered" || EmailEventAction("x") != "ignore" {
		t.Fatal("event actions")
	}
}

func TestBMS(t *testing.T) {
	if ToBMSNumber("+233241234567") != "233241234567" || ToBMSNumber("+221771234567") == "" || ToBMSNumber("+14155550100") != "" || ToBMSNumber("0241234567") != "" {
		t.Fatal("ToBMSNumber")
	}
	srv, c := fakeProvider(t, 200, `{"status":"success","code":"2000","summary":{"_id":"camp_1","total_sent":1,"credit_left":99}}`, nil)
	cfg := BMSConfig{APIKey: "k3y/with?chars", Sender: "Skyvult", BaseURL: srv.URL}
	id, err := SendSMS(context.Background(), cfg, "+233241234567", "123456 is your code", true)
	if err != nil || id != "camp_1" {
		t.Fatalf("send: %q %v", id, err)
	}
	if c.path != "/sms/quick" || c.query != "key=k3y%2Fwith%3Fchars" || c.body["sms_type"] != "otp" || c.body["sender"] != "Skyvult" {
		t.Fatalf("request: %s?%s %v", c.path, c.query, c.body)
	}
	if r := c.body["recipient"].([]any); r[0] != "233241234567" {
		t.Fatalf("recipient: %v", r)
	}
	// Not OTP: no sms_type.
	SendSMS(context.Background(), cfg, "+233241234567", "hi", false)
	if _, ok := c.body["sms_type"]; ok {
		t.Fatal("sms_type on a normal text")
	}
	// A 200 that sent nothing is a failure; the error never has the key or the number.
	srv2, _ := fakeProvider(t, 200, `{"status":"success","summary":{"total_sent":0}}`, nil)
	_, err = SendSMS(context.Background(), BMSConfig{APIKey: "secretkey", Sender: "Skyvult", BaseURL: srv2.URL}, "+233241234567", "x", false)
	if err == nil || strings.Contains(err.Error(), "secretkey") || strings.Contains(err.Error(), "233241") {
		t.Fatalf("sent nothing: %v", err)
	}
	if _, err := SendSMS(context.Background(), cfg, "+14155550100", "x", false); err.(*ProviderError).Status != 422 {
		t.Fatalf("outside supported countries: %v", err)
	}
	// Network failure: no URL (it holds the key) in the error.
	_, err = SendSMS(context.Background(), BMSConfig{APIKey: "secretkey", Sender: "S", BaseURL: "http://127.0.0.1:1"}, "+233241234567", "x", false)
	if err == nil || strings.Contains(err.Error(), "secretkey") {
		t.Fatalf("network error leaks the key: %v", err)
	}
}

func TestMasks(t *testing.T) {
	if MaskEmail("kofi@gmail.com") != "k***@gmail.com" || MaskPhone("+233201234567") != "+233 •••• 567" {
		t.Fatal(MaskEmail("kofi@gmail.com"), MaskPhone("+233201234567"))
	}
}

func TestResendRequest(t *testing.T) {
	srv, c := fakeProvider(t, 200, `{"id":"49a3999c-0ce1-4ea6-ab68-afcd6dc2e794"}`, nil)
	cfg := EmailConfig{Provider: "resend", APIKey: "re_test", From: "Skyvult <no-reply@skyvult.com>", ReplyTo: "help@skyvult.com", BaseURL: srv.URL}
	id, err := SendEmail(context.Background(), cfg, OutgoingEmail{To: "kofi@example.com", Subject: "Hi", HTML: "<p>Hi</p>", Text: "Hi",
		IdempotencyKey: "welcome:u1", UnsubscribeURL: "https://skyvult.com/u/t", Meta: map[string]string{"template": "daily-reminder"}})
	if err != nil || id != "49a3999c-0ce1-4ea6-ab68-afcd6dc2e794" {
		t.Fatalf("send: %q %v", id, err)
	}
	if c.path != "/emails" || c.header.Get("Authorization") != "Bearer re_test" || c.header.Get("Idempotency-Key") != "welcome_u1" {
		t.Fatalf("request: %s %v", c.path, c.header)
	}
	if c.body["reply_to"] != "help@skyvult.com" || c.body["from"] != cfg.From || c.body["tracking"] != nil {
		t.Fatalf("body: %v", c.body)
	}
	if h := c.body["headers"].(map[string]any); h["List-Unsubscribe"] != "<https://skyvult.com/u/t>" {
		t.Fatalf("headers: %v", h)
	}
	tags := c.body["tags"].([]any)
	if tag := tags[0].(map[string]any); len(tags) != 1 || tag["name"] != "template" || tag["value"] != "daily-reminder" {
		t.Fatalf("tags: %v", tags)
	}
}

func TestResendErrors(t *testing.T) {
	srv, _ := fakeProvider(t, 429, `{"statusCode":429,"name":"rate_limit_exceeded","message":"Too many requests"}`, map[string]string{"Retry-After": "2"})
	_, err := SendEmail(context.Background(), EmailConfig{Provider: "resend", APIKey: "k", BaseURL: srv.URL}, OutgoingEmail{To: "kofi@example.com", IdempotencyKey: "k"})
	pe, ok := err.(*ProviderError)
	if !ok || !pe.Retryable || pe.RetryAfter != 2*time.Second || strings.Contains(pe.Message, "kofi") {
		t.Fatalf("429: %#v", err)
	}
	srv2, _ := fakeProvider(t, 403, `{"statusCode":403,"name":"validation_error","message":"The skyvult.com domain is not verified"}`, nil)
	_, err = SendEmail(context.Background(), EmailConfig{Provider: "resend", APIKey: "k", BaseURL: srv2.URL}, OutgoingEmail{To: "x", IdempotencyKey: "k"})
	if pe := err.(*ProviderError); pe.Retryable || pe.Message != "Resend 403: The skyvult.com domain is not verified" {
		t.Fatalf("403: %#v", pe)
	}
}

func TestIsTestAddress(t *testing.T) {
	for addr, want := range map[string]bool{
		"load-1-2@loadtest.example": true, "kofi@example.com": true, "a@mail.example.org": true, "b@skyvult.test": true,
		"c@nowhere.invalid": true, "d@box.localhost": true, "Ama@Example.COM": true,
		"ama@gmail.com": false, "kofi@examples.com": false, "x@example.com.gh": false, "no-at-sign": false,
	} {
		if got := IsTestAddress(addr); got != want {
			t.Errorf("%s: %v, want %v", addr, got, want)
		}
	}
}

func TestTelegram(t *testing.T) {
	srv, c := fakeProvider(t, 200, `{"ok":true,"result":{"message_id":7}}`, nil)
	cfg := TelegramConfig{Token: "123:SECRET", ChatID: "42", BaseURL: srv.URL}
	if err := SendTelegram(context.Background(), cfg, "hello"); err != nil {
		t.Fatal(err)
	}
	if c.path != "/bot123:SECRET/sendMessage" || c.body["chat_id"] != "42" || c.body["text"] != "hello" || c.body["disable_web_page_preview"] != true {
		t.Fatalf("request: %s %v", c.path, c.body)
	}
	srv2, _ := fakeProvider(t, 429, `{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 3","parameters":{"retry_after":3}}`, nil)
	err := SendTelegram(context.Background(), TelegramConfig{Token: "123:SECRET", ChatID: "42", BaseURL: srv2.URL}, "x")
	if pe, ok := err.(*ProviderError); !ok || !pe.Retryable || pe.RetryAfter != 3*time.Second {
		t.Fatalf("429: %#v", err)
	}
	// A network failure must not leak the token (it's in the URL).
	err = SendTelegram(context.Background(), TelegramConfig{Token: "123:SECRET", ChatID: "42", BaseURL: "http://127.0.0.1:1"}, "x")
	if err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("network error: %v", err)
	}
}
