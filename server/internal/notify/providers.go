package notify

// Port of server/notifications/emailit.ts and bms.ts.

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ProviderError never carries the request (address, content, API key): it ends up in logs.
type ProviderError struct {
	Message    string
	Status     int
	Retryable  bool
	RetryAfter time.Duration
}

func (e *ProviderError) Error() string { return e.Message }

// ── Emailit ──────────────────────────────────────────────────────────────
// POST https://api.emailit.com/v2/emails, Authorization: Bearer <key>, JSON body. 200 = accepted and
// queued. 2 emails/second and a daily cap per workspace; 429 carries retry-after. Retry 409/429/5xx
// with the same Idempotency-Key (replayed for 24 h).

// EmailConfig is the email provider: Emailit (the default) or Resend.
type EmailConfig struct {
	Provider string // "emailit" (or "") or "resend"
	APIKey   string // EMAILIT_API_KEY ("secret_…", scope "sending" is enough) or RESEND_API_KEY ("re_…")
	From     string // on a domain verified with the provider
	ReplyTo  string // optional
	BaseURL  string // default https://api.emailit.com/v2 or https://api.resend.com
	Client   *http.Client
}

// ProviderName is how the provider appears in logs and the outbox.
func (c EmailConfig) ProviderName() string {
	if c.Provider == "resend" {
		return "Resend"
	}
	return "Emailit"
}

type OutgoingEmail struct {
	To, Subject, HTML, Text string
	// Stable per (template, user, event): a retry never sends twice.
	IdempotencyKey string
	// One-click unsubscribe URL for non-account email (adds List-Unsubscribe headers).
	UnsubscribeURL string
	// Comes back in webhooks.
	Meta map[string]string
}

var keyChars = regexp.MustCompile(`[^A-Za-z0-9_-]`)

func client(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func SendEmail(ctx context.Context, cfg EmailConfig, m OutgoingEmail) (id string, err error) {
	if cfg.Provider == "resend" {
		return sendResend(ctx, cfg, m)
	}
	body := map[string]any{
		"from": cfg.From, "to": []string{m.To}, "subject": m.Subject, "html": m.HTML, "text": m.Text,
		"tracking": false, // no open/click tracking on account and game messages
	}
	if cfg.ReplyTo != "" {
		body["reply_to"] = cfg.ReplyTo
	}
	if m.UnsubscribeURL != "" {
		body["headers"] = map[string]string{
			"List-Unsubscribe":      "<" + m.UnsubscribeURL + ">",
			"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
		}
	}
	if len(m.Meta) > 0 {
		body["meta"] = m.Meta
	}
	raw, _ := json.Marshal(body)
	base := cfg.BaseURL
	if base == "" {
		base = "https://api.emailit.com/v2"
	}
	req, err := http.NewRequestWithContext(ctx, "POST", base+"/emails", bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	key := keyChars.ReplaceAllString(m.IdempotencyKey, "_")
	if len(key) > 256 {
		key = key[:256]
	}
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	res, err := client(cfg.Client).Do(req)
	if err != nil {
		return "", &ProviderError{Message: "Emailit: " + scrubErr(err), Retryable: true}
	}
	defer res.Body.Close()
	var out struct {
		ID         any    `json:"id"`
		Error      string `json:"error"`
		RetryAfter any    `json:"retry_after"`
	}
	json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return fmt.Sprint(out.ID), nil
	}
	retryAfter := res.Header.Get("Retry-After")
	if retryAfter == "" && out.RetryAfter != nil {
		retryAfter = fmt.Sprint(out.RetryAfter)
	}
	msg := out.Error
	if msg == "" {
		msg = "request failed"
	}
	return "", &ProviderError{
		Message:    fmt.Sprintf("Emailit %d: %s", res.StatusCode, msg),
		Status:     res.StatusCode,
		Retryable:  res.StatusCode == 409 || res.StatusCode == 429 || res.StatusCode >= 500,
		RetryAfter: seconds(retryAfter),
	}
}

// ── Resend ───────────────────────────────────────────────────────────────
// POST https://api.resend.com/emails, Authorization: Bearer <key>, JSON body; 200 {"id": …}.
// Errors are {"statusCode", "name", "message"}. Retry 409 (same idempotency key still in flight),
// 429 and 5xx with the same Idempotency-Key (kept for 24 h). Resend tracks no opens or clicks
// unless the domain is set to.

func sendResend(ctx context.Context, cfg EmailConfig, m OutgoingEmail) (string, error) {
	body := map[string]any{"from": cfg.From, "to": []string{m.To}, "subject": m.Subject, "html": m.HTML, "text": m.Text}
	if cfg.ReplyTo != "" {
		body["reply_to"] = cfg.ReplyTo
	}
	if m.UnsubscribeURL != "" {
		body["headers"] = map[string]string{
			"List-Unsubscribe":      "<" + m.UnsubscribeURL + ">",
			"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
		}
	}
	var tags []map[string]string
	for k, v := range m.Meta { // tag names and values: ASCII letters, numbers, _ and - only
		tags = append(tags, map[string]string{"name": keyChars.ReplaceAllString(k, "_"), "value": keyChars.ReplaceAllString(v, "_")})
	}
	if len(tags) > 0 {
		body["tags"] = tags
	}
	raw, _ := json.Marshal(body)
	base := cfg.BaseURL
	if base == "" {
		base = "https://api.resend.com"
	}
	req, err := http.NewRequestWithContext(ctx, "POST", base+"/emails", bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	key := keyChars.ReplaceAllString(m.IdempotencyKey, "_")
	if len(key) > 256 {
		key = key[:256]
	}
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	res, err := client(cfg.Client).Do(req)
	if err != nil {
		return "", &ProviderError{Message: "Resend: " + scrubErr(err), Retryable: true}
	}
	defer res.Body.Close()
	var out struct {
		ID      string `json:"id"`
		Message string `json:"message"`
		Name    string `json:"name"`
	}
	json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return out.ID, nil
	}
	msg := out.Message
	if msg == "" {
		msg = "request failed"
	}
	return "", &ProviderError{
		Message:    fmt.Sprintf("Resend %d: %s", res.StatusCode, msg),
		Status:     res.StatusCode,
		Retryable:  res.StatusCode == 409 || res.StatusCode == 429 || res.StatusCode >= 500,
		RetryAfter: seconds(res.Header.Get("Retry-After")),
	}
}

// IsTestAddress is true for addresses on domains reserved for testing and examples (RFC 2606,
// RFC 6761), such as the load test's: mail to them can only bounce and hurt the sender's standing.
func IsTestAddress(addr string) bool {
	_, domain, ok := strings.Cut(strings.ToLower(strings.TrimSpace(addr)), "@")
	if !ok {
		return false
	}
	domain = strings.TrimSuffix(domain, ".")
	for _, d := range []string{"example.com", "example.net", "example.org"} {
		if domain == d || strings.HasSuffix(domain, "."+d) {
			return true
		}
	}
	for _, tld := range []string{".example", ".test", ".invalid", ".localhost", ".local"} {
		if strings.HasSuffix("."+domain, tld) {
			return true
		}
	}
	return false
}

// VerifyEmailitWebhook checks X-Emailit-Signature: hex HMAC-SHA256 of "timestamp.rawBody", keyed with
// the whole secret ("whsec_…"). Timestamps more than 5 minutes off are refused (replays).
func VerifyEmailitWebhook(rawBody []byte, signature, timestamp, secret string, now time.Time) bool {
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if signature == "" || err != nil || timestamp == "" || strings.TrimLeft(timestamp, "0123456789") != "" {
		return false
	}
	if d := now.Unix() - ts; d > 300 || d < -300 {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "."))
	mac.Write(rawBody)
	given, err := hex.DecodeString(signature)
	return err == nil && hmac.Equal(given, mac.Sum(nil))
}

// EmailEventAction says what a webhook event means for us. Bounces and complaints stop email to that address.
func EmailEventAction(eventType string) string {
	switch eventType {
	case "email.delivered":
		return "delivered"
	case "email.bounced", "email.complained", "email.suppressed", "email.unsubscribed":
		return "stop-address"
	case "email.failed", "email.rejected":
		return "failed"
	}
	return "ignore"
}

// ── BMS Africa (API host api.mnotify.com) ────────────────────────────────
// POST /api/sms/quick?key=KEY. Quick SMS only reaches Ghana, Senegal and Côte d'Ivoire (and the account's
// own country). The key travels in the URL: never log request URLs.

type BMSConfig struct {
	APIKey  string // BMS_API_KEY
	Sender  string // BMS_SENDER_ID, registered and approved, ≤ 11 chars
	BaseURL string // default https://api.mnotify.com/api
	Client  *http.Client
}

// SMSCountries are the country codes Quick SMS delivers to.
var SMSCountries = map[string]string{"233": "Ghana", "221": "Senegal", "225": "Côte d'Ivoire"}

var e164 = regexp.MustCompile(`^\+(\d{8,15})$`)

// ToBMSNumber turns "+233241234567" into "233241234567" if we can text it, else "".
func ToBMSNumber(phone string) string {
	m := e164.FindStringSubmatch(strings.TrimSpace(phone))
	if m == nil {
		return ""
	}
	for cc := range SMSCountries {
		if strings.HasPrefix(m[1], cc) {
			return m[1]
		}
	}
	return ""
}

func bmsBase(cfg BMSConfig) string {
	if cfg.BaseURL != "" {
		return cfg.BaseURL
	}
	return "https://api.mnotify.com/api"
}

func SendSMS(ctx context.Context, cfg BMSConfig, to, text string, otp bool) (campaignID string, err error) {
	if len(cfg.Sender) > 11 {
		return "", &ProviderError{Message: "BMS sender ID is longer than 11 characters", Status: 400}
	}
	number := ToBMSNumber(to)
	if number == "" {
		return "", &ProviderError{Message: "We can only text numbers in Ghana, Senegal and Côte d'Ivoire for now", Status: 422}
	}
	body := map[string]any{"recipient": []string{number}, "sender": cfg.Sender, "message": text, "is_schedule": false, "schedule_date": ""}
	if otp {
		body["sms_type"] = "otp" // BMS's OTP route: only for phone codes
	}
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", bmsBase(cfg)+"/sms/quick?key="+url.QueryEscape(cfg.APIKey), bytes.NewReader(raw))
	if err != nil {
		return "", &ProviderError{Message: "BMS: bad request", Status: 400}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := client(cfg.Client).Do(req)
	if err != nil {
		return "", &ProviderError{Message: "BMS: " + scrubErr(err), Status: 502, Retryable: true}
	}
	defer res.Body.Close()
	var out struct {
		Status  string         `json:"status"`
		Code    string         `json:"code"`
		Message string         `json:"message"`
		Summary map[string]any `json:"summary"`
	}
	json.NewDecoder(res.Body).Decode(&out)
	sent := 1.0
	if v, ok := out.Summary["total_sent"]; ok {
		sent, _ = strconv.ParseFloat(fmt.Sprint(v), 64)
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 && out.Status == "success" && sent > 0 {
		if v, ok := out.Summary["_id"]; ok && v != nil {
			return fmt.Sprint(v), nil
		}
		return "", nil
	}
	msg := out.Message
	if msg == "" {
		msg = "not sent"
	}
	status := res.StatusCode
	if status < 300 {
		status = 502 // a 200 that sent nothing is a failure
	}
	// The message from BMS only; never the URL (it holds the key) or the phone number.
	return "", &ProviderError{
		Message:   strings.Join(strings.Fields(fmt.Sprintf("BMS %d %s: %s", res.StatusCode, out.Code, msg)), " "),
		Status:    status,
		Retryable: res.StatusCode == 429 || res.StatusCode >= 500,
	}
}

// SMSBalance returns the SMS credit left.
func SMSBalance(ctx context.Context, cfg BMSConfig) (balance, bonus float64, err error) {
	req, err := http.NewRequestWithContext(ctx, "GET", bmsBase(cfg)+"/balance/sms?key="+url.QueryEscape(cfg.APIKey), nil)
	if err != nil {
		return 0, 0, err
	}
	res, err := client(cfg.Client).Do(req)
	if err != nil {
		return 0, 0, &ProviderError{Message: "BMS balance: " + scrubErr(err), Status: 502, Retryable: true}
	}
	defer res.Body.Close()
	var out struct {
		Status         string `json:"status"`
		Balance, Bonus float64
	}
	json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode != 200 || out.Status != "success" {
		return 0, 0, &ProviderError{Message: fmt.Sprintf("BMS balance %d", res.StatusCode), Status: res.StatusCode, Retryable: res.StatusCode >= 500}
	}
	return out.Balance, out.Bonus, nil
}

// scrubErr keeps the gist of a network error without the URL (BMS keys live in the query string).
func scrubErr(err error) string {
	if ue, ok := errors.AsType[*url.Error](err); ok {
		return ue.Err.Error()
	}
	return err.Error()
}

func seconds(s string) time.Duration {
	n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || n <= 0 {
		return 0
	}
	return time.Duration(n * float64(time.Second))
}

// ── Masking for logs and the outbox ──────────────────────────────────────

var emailMask = regexp.MustCompile(`^(.)[^@]*(@.*)$`)

// MaskEmail: "kofi@gmail.com" → "k***@gmail.com".
func MaskEmail(e string) string { return emailMask.ReplaceAllString(e, "$1***$2") }

// MaskPhone: "+233201234567" → "+233 •••• 567".
func MaskPhone(p string) string {
	if len(p) < 7 {
		return "••••"
	}
	return p[:4] + " •••• " + p[len(p)-3:]
}
