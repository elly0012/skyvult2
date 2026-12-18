package api

import (
	"strings"
	"testing"
	"time"
)

func TestMetricsSeries(t *testing.T) {
	m := newMetrics(time.Unix(0, 0))
	at := time.Unix(1_800_000_000, 0).Truncate(time.Minute)
	for range 90 {
		m.record(at, 200, 3*time.Millisecond)
	}
	for range 10 {
		m.record(at, 200, 700*time.Millisecond)
	}
	m.record(at, 500, time.Millisecond)
	m.record(at, 429, time.Millisecond)
	m.record(at.Add(-2*time.Minute), 404, 30*time.Millisecond)

	s := m.series(at, 3, 1)
	if len(s) != 3 || s[2].At != at.UnixMilli() {
		t.Fatalf("columns %+v", s)
	}
	now := s[2]
	if now.Requests != 102 || now.Errors5 != 1 || now.Limited != 1 || now.Errors4 != 1 {
		t.Fatalf("this minute %+v", now)
	}
	if now.P50 != 5 || now.P95 != 1000 {
		t.Fatalf("p50 %d p95 %d, want 5 and 1000", now.P50, now.P95)
	}
	if s[0].Requests != 1 || s[0].Errors4 != 1 || s[1].Requests != 0 {
		t.Fatalf("older columns %+v %+v", s[0], s[1])
	}
	// 24 hours later the same ring slot is reused; the old minute must not leak into the new one.
	later := at.Add(24 * time.Hour)
	m.record(later, 200, time.Millisecond)
	if got := m.series(later, 1, 1)[0].Requests; got != 1 {
		t.Fatalf("reused slot shows %d requests, want 1", got)
	}
	if got := m.series(later, 1, 60*24)[0]; got.Requests != 1 {
		t.Fatalf("day total %d, want 1 (yesterday's minute is gone)", got.Requests)
	}
}

func TestQuantileEmptyAndSlow(t *testing.T) {
	var h [len(latBounds) + 1]int
	if quantile(h, 0.95) != 0 {
		t.Fatal("empty histogram should report 0")
	}
	h[len(h)-1] = 3
	if q := quantile(h, 0.5); q != latBounds[len(latBounds)-1]*2 {
		t.Fatalf("slowest bucket reported %d", q)
	}
}

func TestWatchdogServerErrors(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	s := &Server{metrics: newMetrics(now), gate: newGate(1, 1, 1, 1), visits: newPresence(), now: func() time.Time { return now }}
	s.cfg.DBPath = t.TempDir() + "/skyvult.db"
	for range watch.Errors5xx5Min - 1 {
		s.metrics.record(now, 500, time.Millisecond)
	}
	for _, p := range s.checkHealth() {
		if p.key == "5xx" {
			t.Fatal("alerted below the threshold")
		}
	}
	s.metrics.record(now, 503, time.Millisecond)
	found := false
	for _, p := range s.checkHealth() {
		if p.key == "5xx" && strings.Contains(p.text, "10 server errors") {
			found = true
		}
		if p.key == "backup" {
			t.Fatal("backup alert fired before the server had been up long enough to make one")
		}
	}
	if !found {
		t.Fatal("no alert at the threshold")
	}
	sys := s.systemNow()
	if len(sys.LastHour) != 60 || len(sys.LastDay) != 96 || sys.LastHour[59].Errors5 != 10 {
		t.Fatalf("system snapshot: %d/%d columns, last minute %+v", len(sys.LastHour), len(sys.LastDay), sys.LastHour[59])
	}
}
