// Package notify renders Skyvult's notification templates and sends them through Emailit (email)
// and BMS Africa (SMS).
//
// templates.go is a line-for-line port of frontend/src/notifications/templates.ts, which the app
// uses for previews. TestTemplatesMatchFrontend renders every template with both and fails on any
// difference, so change the two together. Rules every template follows:
//   - Points are virtual and have no cash value; never imply winnings, prizes or money.
//   - Never include a password. Codes and links expire and say so.
//   - Every non-account message says why it was sent and how to stop it.
//   - SMS stays within one GSM-7 segment (160 chars) where possible; plain ASCII, no emoji.
package notify

import (
	"fmt"
	"regexp"
	"strings"
)

type Topic string

const (
	TopicAccount     Topic = "account"
	TopicTeam        Topic = "team"
	TopicTournaments Topic = "tournaments"
	TopicDaily       Topic = "daily"
	TopicInvites     Topic = "invites"
	TopicNews        Topic = "news"
)

// Topics a player can switch on and off (account messages always go).
var PlayerTopics = []Topic{TopicTeam, TopicTournaments, TopicDaily, TopicInvites, TopicNews}

type Template struct {
	ID    string
	Label string
	Topic Topic
	SMS   bool // has an SMS version
}

var Templates = []Template{
	{"welcome", "Welcome", TopicAccount, false},
	{"password-reset", "Password reset", TopicAccount, false},
	{"phone-code", "Phone check code", TopicAccount, true},
	{"team-reply", "Reply from the team", TopicTeam, true},
	{"tournament-starting", "Tournament starting", TopicTournaments, true},
	{"daily-ready", "Daily points ready", TopicDaily, true},
	{"invite-reward", "Invite reward", TopicInvites, true},
	{"announcement", "Announcement", TopicNews, true},
	{"test", "Test message", TopicAccount, true},
}

func TemplateByID(id string) (Template, bool) {
	for _, t := range Templates {
		if t.ID == id {
			return t, true
		}
	}
	return Template{}, false
}

// Data fills a template. Zero values mean "not given" (the template's default is used).
type Data struct {
	Name           string `json:"name,omitempty"`
	Link           string `json:"link,omitempty"` // one-time link (password reset)
	Code           string `json:"code,omitempty"` // one-time code (phone check)
	Minutes        int    `json:"minutes,omitempty"`
	Tournament     string `json:"tournament,omitempty"`
	StartsAt       string `json:"startsAt,omitempty"` // already formatted for the player, e.g. "18:00"
	Points         int    `json:"points,omitempty"`
	Friend         string `json:"friend,omitempty"`
	Subject        string `json:"subject,omitempty"` // announcement
	Text           string `json:"text,omitempty"`    // announcement / team reply body
	AppURL         string `json:"appUrl,omitempty"`
	PrefsURL       string `json:"prefsUrl,omitempty"`
	UnsubscribeURL string `json:"unsubscribeUrl,omitempty"`
}

type Email struct {
	Subject string `json:"subject"`
	Text    string `json:"text"`
	HTML    string `json:"html"`
	Topic   Topic  `json:"topic"`
}

type SMS struct {
	Text     string `json:"text"`
	Topic    Topic  `json:"topic"`
	Segments int    `json:"segments"`
}

const (
	brand  = "Skyvult"
	noCash = "Skyvult uses fictional charts and virtual points only. Points have no cash value."
)

type cta struct{ label, url string }

type body struct {
	subject string
	lines   []string
	cta     *cta
	sms     string
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func orInt(n, def int) int {
	if n == 0 {
		return def
	}
	return n
}

func content(id string, d Data) body {
	hi := "Hi,"
	if d.Name != "" {
		hi = "Hi " + d.Name + ","
	}
	app := or(d.AppURL, "https://skyvult.app")
	switch id {
	case "welcome":
		return body{"Welcome to " + brand, []string{hi, "Your account is ready, with 100 points to start. Read the line, call the next move: up or down.", "New free points are waiting for you every day."},
			&cta{"Make your first call", app}, "Welcome to " + brand + "! Your account is ready. " + app}
	case "password-reset":
		return body{"Reset your " + brand + " password", []string{hi, fmt.Sprintf("Someone asked to reset the password for this account. The link works once and expires in %d minutes.", orInt(d.Minutes, 30)), "If it wasn't you, ignore this email: your password stays the same."},
			&cta{"Choose a new password", or(d.Link, app)}, brand + ": use the link in your email to reset your password. Not you? Ignore it."}
	case "phone-code":
		return body{"Your " + brand + " code", []string{hi, fmt.Sprintf("Your code is %s. It expires in %d minutes.", jsUndef(d.Code), orInt(d.Minutes, 10))},
			nil, fmt.Sprintf("%s is your %s code. It expires in %d min. Never share it, we will never ask for it.", jsUndef(d.Code), brand, orInt(d.Minutes, 10))}
	case "team-reply":
		return body{"The " + brand + " team replied", []string{hi, "You have a new reply from the Skyvult team:", `"` + clip(d.Text, 280) + `"`},
			&cta{"Open the chat", app + "/#/chat/team"}, brand + ": the team replied to your message. Open the app to read it. Opt out in Profile"}
	case "tournament-starting":
		t, at := or(d.Tournament, "Your tournament"), or(d.StartsAt, "soon")
		return body{t + " starts at " + at, []string{hi, t + " starts at " + at + ". It's free to play; winners earn badges for their profile."},
			&cta{"Go to tournaments", app + "/#/tournaments"}, brand + ": " + or(d.Tournament, "your tournament") + " starts at " + at + ". Free to play. Opt out in Profile"}
	case "daily-ready":
		p := orInt(d.Points, 20)
		return body{"Your free daily points are ready", []string{hi, fmt.Sprintf("+%d free points are waiting in your wallet.", p)},
			&cta{"Claim them", app + "/#/wallet"}, fmt.Sprintf("%s: +%d free daily points are ready in your wallet. Opt out in Profile", brand, p)}
	case "invite-reward":
		p := orInt(d.Points, 20)
		return body{fmt.Sprintf("%s played 4 rounds: +%d points", or(d.Friend, "Your friend"), p), []string{hi, fmt.Sprintf("%s joined with your code and played 4 rounds, so +%d points are in your wallet.", or(d.Friend, "Your friend"), p)},
			&cta{"Invite more friends", app + "/#/invite"}, fmt.Sprintf("%s: %s played 4 rounds. +%d points added. Opt out in Profile", brand, or(d.Friend, "your friend"), p)}
	case "announcement":
		return body{or(d.Subject, "News from "+brand), []string{hi, d.Text},
			&cta{"Open " + brand, app}, brand + ": " + d.Text + " Opt out in Profile"}
	case "test":
		return body{brand + " test message", []string{hi, "This is a test. If you can read it, notifications reach you here."},
			nil, brand + " test: notifications reach this phone."}
	}
	panic("notify: unknown template " + id)
}

// JS renders a missing value in a template string as "undefined"; keep the outputs identical.
func jsUndef(s string) string { return or(s, "undefined") }

var topicWhy = map[Topic]string{
	TopicAccount:     "You get this because it is about your Skyvult account. It can’t be turned off.",
	TopicTeam:        "You get this because you turned on replies from the team.",
	TopicTournaments: "You get this because you turned on tournament reminders.",
	TopicDaily:       "You get this because you turned on daily points reminders.",
	TopicInvites:     "You get this because you turned on invite updates.",
	TopicNews:        "You get this because you opted in to Skyvult news.",
}

func RenderEmail(id string, d Data) Email {
	t, ok := TemplateByID(id)
	if !ok {
		panic("notify: unknown template " + id)
	}
	c := content(id, d)
	prefs := or(d.PrefsURL, or(d.AppURL, "https://skyvult.app")+"/#/profile")
	settings := "Settings: " + prefs
	if t.Topic != TopicAccount {
		settings = "Change what you get: " + prefs + " · Unsubscribe: " + or(d.UnsubscribeURL, prefs)
	}
	footer := []string{topicWhy[t.Topic], settings, noCash}

	parts := append([]string{}, c.lines...)
	if c.cta != nil {
		parts = append(parts, c.cta.label+": "+c.cta.url)
	} else {
		parts = append(parts, "")
	}
	parts = append(parts, "", "—")
	parts = append(parts, footer...)
	var kept []string
	for i, l := range parts { // drop an empty line that follows another empty line
		if l != "" || i == 0 || parts[i-1] != "" {
			kept = append(kept, l)
		}
	}
	text := strings.Join(kept, "\n\n")

	var b strings.Builder
	b.WriteString(`<!doctype html><html><body style="margin:0;background:#10132A">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#10132A"><tr><td align="center" style="padding:28px 14px">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:520px;background:#171B38;border:1px solid #2A2F55;border-radius:18px">
<tr><td style="padding:26px 26px 6px;font:800 22px/1 Inter,Segoe UI,Arial,sans-serif;color:#F8FAFC;letter-spacing:-.5px">Sky<span style="color:#C1F162">vult</span></td></tr>
<tr><td style="padding:16px 26px 8px">`)
	for _, l := range c.lines {
		b.WriteString(`<p style="margin:0 0 14px;font:16px/1.5 Inter,Segoe UI,Arial,sans-serif;color:#F8FAFC">` + esc(l) + `</p>`)
	}
	b.WriteString("\n")
	if c.cta != nil {
		b.WriteString(`<a href="` + esc(c.cta.url) + `" style="display:inline-block;margin:6px 0 10px;padding:14px 22px;border-radius:12px;background:#C1F162;color:#10132A;font:800 16px/1 Inter,Segoe UI,Arial,sans-serif;text-decoration:none">` + esc(c.cta.label) + `</a>`)
	}
	b.WriteString("\n</td></tr>\n<tr><td style=\"padding:14px 26px 24px;border-top:1px solid #2A2F55\">")
	for _, f := range footer {
		b.WriteString(`<p style="margin:0 0 6px;font:12.5px/1.5 Inter,Segoe UI,Arial,sans-serif;color:#A6ABC6">` + linkify(f) + `</p>`)
	}
	b.WriteString("</td></tr>\n</table></td></tr></table></body></html>")
	return Email{Subject: c.subject, Text: text, HTML: b.String(), Topic: t.Topic}
}

var spaces = regexp.MustCompile(`\s+`)

func RenderSMS(id string, d Data) SMS {
	t, ok := TemplateByID(id)
	if !ok {
		panic("notify: unknown template " + id)
	}
	text := strings.TrimSpace(spaces.ReplaceAllString(ascii(content(id, d).sms), " "))
	return SMS{Text: text, Topic: t.Topic, Segments: Segments(text)}
}

// Segments counts GSM-7 SMS segments: 160 chars for one, 153 each when split (text is ASCII already).
func Segments(text string) int {
	if len(text) <= 160 {
		return 1
	}
	return (len(text) + 152) / 153
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// esc matches the front end's escaping (& < > " '), byte for byte, so html/template is not used here.
var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")

func esc(s string) string { return escaper.Replace(s) }

var urlRe = regexp.MustCompile(`(https?://[^\s·]+)`)

func linkify(s string) string {
	return urlRe.ReplaceAllString(esc(s), `<a href="$1" style="color:#C1F162">$1</a>`)
}

// ascii folds typography so an SMS stays in the cheap GSM-7 alphabet, then drops anything else.
var typo = strings.NewReplacer("‘", "'", "’", "'", "“", `"`, "”", `"`, "–", "-", "—", "-", "…", "...")

func ascii(s string) string {
	s = typo.Replace(s)
	var b strings.Builder
	for _, r := range s {
		if r >= 0x20 && r <= 0x7E {
			b.WriteRune(r)
		}
	}
	return b.String()
}
