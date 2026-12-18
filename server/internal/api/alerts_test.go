package api

import (
	"strings"
	"testing"
	"time"

	"github.com/elly0012/skyvult2/server/internal/notify"
)

func drainAlerts(s *Server) []string {
	var out []string
	for {
		select {
		case m := <-s.alerts.q:
			out = append(out, m)
		default:
			return out
		}
	}
}

func TestAlerts(t *testing.T) {
	ts, _, srv := newServerFull(t)
	srv.alerts = newAlerts(&notify.TelegramConfig{Token: "t", ChatID: "c"})
	srv.cfg.PublicURL = "https://skyvult.test"
	t0 := time.Now()
	clock := t0
	srv.now = func() time.Time { return clock }

	// Repeats of one kind are held back, then counted in the next alert.
	srv.alert("error", 10*time.Minute, "one")
	srv.alert("error", 10*time.Minute, "two")
	srv.alert("error", 10*time.Minute, "three")
	clock = t0.Add(11 * time.Minute)
	srv.alert("error", 10*time.Minute, "four")
	if got := drainAlerts(srv); len(got) != 2 || got[0] != "one" || got[1] != "four\n(and 2 more like this since the last alert)" {
		t.Fatalf("held back: %q", got)
	}

	// A support message: name and preview, never the email; link to the inbox.
	pip := newClient(t, ts)
	signUp(t, pip, "Pip", "pip@example.com")
	pip.do("POST", "/api/chat", map[string]string{"text": "My   points\n vanished after the round"}, nil)
	pip.do("POST", "/api/chat", map[string]string{"text": "hello?"}, nil) // same player, within 10 min: held back
	got := drainAlerts(srv)
	if len(got) != 1 || !strings.Contains(got[0], "Support message from Pip") || !strings.Contains(got[0], "“My points vanished after the round”") ||
		!strings.HasSuffix(got[0], "https://skyvult.test/#/admin/inbox") || strings.Contains(got[0], "pip@example.com") {
		t.Fatalf("support alert: %q", got)
	}

	// An investor enquiry: no email either.
	inv := newClient(t, ts)
	inv.do("POST", "/api/investors/interest", map[string]string{"name": "Ama Mensah", "email": "ama@fund.example", "firm": "Fund", "message": "We'd like to talk about a seed round."}, nil)
	got = drainAlerts(srv)
	if len(got) != 1 || !strings.Contains(got[0], "Investor enquiry from Ama Mensah (Fund)") || strings.Contains(got[0], "ama@fund.example") {
		t.Fatalf("investor alert: %q", got)
	}
}

func TestAlertsOffWithoutTelegram(t *testing.T) {
	_, _, srv := newServerFull(t)
	srv.alert("error", 0, "x")
	if got := drainAlerts(srv); len(got) != 0 {
		t.Fatalf("queued without Telegram: %q", got)
	}
}

func TestUntilSummary(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 18, h, m, 0, 0, time.UTC) }
	if d := untilSummary(at(6, 30)); d != 30*time.Minute {
		t.Fatal(d)
	}
	if d := untilSummary(at(7, 0)); d != 24*time.Hour {
		t.Fatal(d)
	}
}
