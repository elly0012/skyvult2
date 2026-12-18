package api

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/elly0012/skyvult2/server/internal/notify"
)

// Team alerts in Telegram: support messages, investor enquiries, reported community messages,
// server errors, and a morning summary. Alerts queue and go out one a second; repeats of the
// same kind are held back for a while and counted instead. Player emails and phone numbers are
// never sent: names and a short preview only, with a link to the admin page.

const (
	alertQueue   = 64
	alertSpacing = time.Second
	summaryHour  = 7 // GMT
)

type alerts struct {
	cfg     *notify.TelegramConfig
	q       chan string
	mu      sync.Mutex
	last    map[string]time.Time
	skipped map[string]int
}

func newAlerts(cfg *notify.TelegramConfig) *alerts {
	return &alerts{cfg: cfg, q: make(chan string, alertQueue), last: map[string]time.Time{}, skipped: map[string]int{}}
}

// alert queues text unless one with the same key went out less than `every` ago.
func (s *Server) alert(key string, every time.Duration, text string) {
	a := s.alerts
	if a.cfg == nil {
		return
	}
	now := s.now()
	a.mu.Lock()
	if t, ok := a.last[key]; ok && every > 0 && now.Sub(t) < every {
		a.skipped[key]++
		a.mu.Unlock()
		return
	}
	if n := a.skipped[key]; n > 0 {
		text += fmt.Sprintf("\n(and %d more like this since the last alert)", n)
	}
	a.last[key], a.skipped[key] = now, 0
	a.mu.Unlock()
	select {
	case a.q <- text:
	default:
		s.log.Warn("telegram alert dropped: queue full", "kind", key)
	}
}

// RunAlerts sends queued alerts and the morning summary until ctx ends.
func (s *Server) RunAlerts(ctx context.Context) {
	if s.alerts.cfg == nil {
		return
	}
	summary := time.NewTimer(untilSummary(s.now()))
	defer summary.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-summary.C:
			s.morningSummary(ctx)
			summary.Reset(untilSummary(s.now()))
		case text := <-s.alerts.q:
			sctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			err := notify.SendTelegram(sctx, *s.alerts.cfg, text)
			cancel()
			if err != nil {
				s.log.Error("telegram alert failed", "err", err)
				if pe, ok := err.(*notify.ProviderError); ok && pe.RetryAfter > 0 {
					time.Sleep(min(pe.RetryAfter, time.Minute))
				}
			}
			time.Sleep(alertSpacing)
		}
	}
}

// Started says the server is up: expected after a release, a warning sign if nobody released.
func (s *Server) Started() {
	host, _ := os.Hostname()
	s.alert("started", 0, "✅ Skyvult server started on "+host+". If nobody just released, it restarted after a crash: check the logs.")
}

func untilSummary(now time.Time) time.Duration {
	next := time.Date(now.Year(), now.Month(), now.Day(), summaryHour, 0, 0, 0, time.UTC)
	if !next.After(now) {
		next = next.Add(24 * time.Hour)
	}
	return next.Sub(now)
}

func (s *Server) morningSummary(ctx context.Context) {
	now := s.now()
	in, err := s.store.Insights(ctx, now.UnixMilli())
	if err != nil {
		s.log.Error("morning summary", "err", err)
		return
	}
	o, err := s.store.Overview(ctx, now.Add(-24*time.Hour).UnixMilli(), now.Add(-7*24*time.Hour).UnixMilli())
	if err != nil {
		s.log.Error("morning summary", "err", err)
		return
	}
	y := in.Daily[len(in.Daily)-2] // yesterday
	text := fmt.Sprintf("📊 Skyvult yesterday (%s)\nActive players: %d (%d new)\nPicks: %d\nActive this week: %d · this month: %d\nPlayers in total: %d",
		time.UnixMilli(y.Day*86_400_000).UTC().Format("Mon 2 Jan"), y.Active, y.New, y.Rounds, in.Active7, in.Active30, o.Players)
	var todo []string
	if o.OpenThreads > 0 {
		todo = append(todo, plural(o.OpenThreads, "support message")+" waiting for a reply")
	}
	if o.OpenReports > 0 {
		todo = append(todo, plural(o.OpenReports, "reported community message")+" to review")
	}
	if len(in.Slipping) > 0 {
		todo = append(todo, plural(len(in.Slipping), "regular")+" slipping away")
	}
	if len(todo) > 0 {
		text += "\n\nTo do:\n• " + strings.Join(todo, "\n• ")
	}
	s.alert("summary", 0, text+s.adminLink("insights"))
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func (s *Server) adminLink(section string) string {
	if s.cfg.PublicURL == "" {
		return ""
	}
	return "\n" + strings.TrimRight(s.cfg.PublicURL, "/") + "/#/admin/" + section
}

func preview(text string, n int) string {
	text = strings.Join(strings.Fields(text), " ")
	if r := []rune(text); len(r) > n {
		return string(r[:n]) + "…"
	}
	return text
}
