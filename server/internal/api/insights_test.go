package api

import (
	"testing"
	"time"
)

func TestVisitTracking(t *testing.T) {
	p := newPresence()
	t0 := time.UnixMilli(1_800_000_000_000)
	at := func(d time.Duration) time.Time { return t0.Add(d) }

	p.connect("u", at(0))
	p.connect("u", at(time.Second)) // a second tab: same visit
	if v := p.take(at(time.Minute), false); len(v) != 1 || v[0].StartedAt != t0.UnixMilli() || v[0].EndAt != at(time.Minute).UnixMilli() {
		t.Fatalf("open visit: %+v", v)
	}
	p.disconnect("u", at(2*time.Minute))
	p.disconnect("u", at(3*time.Minute))
	p.disconnect("u", at(4*time.Minute)) // one too many is harmless
	if v := p.take(at(4*time.Minute), false); len(v) != 1 || v[0].EndAt != at(3*time.Minute).UnixMilli() {
		t.Fatalf("after closing both tabs: %+v", v)
	}
	// Back within visitGap (a reload): still the same visit.
	p.connect("u", at(5*time.Minute))
	p.disconnect("u", at(6*time.Minute))
	if v := p.take(at(7*time.Minute), false); len(v) != 1 || v[0].StartedAt != t0.UnixMilli() || v[0].EndAt != at(6*time.Minute).UnixMilli() {
		t.Fatalf("after a reload: %+v", v)
	}
	// Nothing new to write, and once the gap passes the visit is over.
	if v := p.take(at(6*time.Minute+visitGap), false); len(v) != 0 || len(p.open) != 0 {
		t.Fatalf("ended visit: %+v, open %d", v, len(p.open))
	}
	p.connect("u", at(time.Hour))
	if v := p.take(at(time.Hour+time.Minute), true); len(v) != 1 || v[0].StartedAt != at(time.Hour).UnixMilli() || len(p.open) != 0 {
		t.Fatalf("new visit, closed at shutdown: %+v", v)
	}
}

func TestInsightsEndpoints(t *testing.T) {
	ts, _, srv := newServerFull(t)
	boss, pip := newClient(t, ts), newClient(t, ts)
	signUp(t, boss, "Boss", "boss@skyvult.test")
	p := signUp(t, pip, "Pip", "pip@example.com")

	// Opening the app is a visit.
	ws := dial(t, ts, pip, "/ws/me")
	<-ws.msgs
	if v := srv.visits.take(srv.now(), false); len(v) != 1 || v[0].UserID != p.ID {
		t.Fatalf("visit from /ws/me: %+v", v)
	}

	for _, path := range []string{"/api/admin/insights", "/api/admin/players/" + p.ID + "/activity"} {
		if code := pip.do("GET", path, nil, nil); code != 403 {
			t.Fatalf("player got %s: %d", path, code)
		}
	}
	var in struct {
		Active struct {
			Month int `json:"month"`
		} `json:"active"`
		Daily  []any `json:"daily"`
		Funnel []struct {
			Count int `json:"count"`
		} `json:"funnel"`
		Retention struct {
			Cohorts []any `json:"cohorts"`
		} `json:"retention"`
		Slipping []any       `json:"slipping"`
		Progress progressOut `json:"progress"`
	}
	if code := boss.do("GET", "/api/admin/insights", nil, &in); code != 200 {
		t.Fatalf("insights: %d", code)
	}
	if len(in.Daily) != 30 || len(in.Funnel) != 5 || in.Funnel[0].Count != 2 || len(in.Retention.Cohorts) != 8 || in.Slipping == nil ||
		len(in.Progress.Levels) != 6 || len(in.Progress.MissionDays) != 14 || len(in.Progress.Tiers) != 4 || len(in.Progress.StreakBadges) != 4 {
		t.Fatalf("insights: %+v", in)
	}
	var a struct {
		Name     string `json:"name"`
		Days     []any  `json:"days"`
		Progress struct {
			Level int    `json:"level"`
			Tier  string `json:"tier"`
		} `json:"progress"`
	}
	if code := boss.do("GET", "/api/admin/players/"+p.ID+"/activity", nil, &a); code != 200 || a.Name != "Pip" || len(a.Days) != 30 ||
		a.Progress.Level != 1 || a.Progress.Tier != "Bronze" {
		t.Fatalf("activity: %d %+v", code, a)
	}
	if code := boss.do("GET", "/api/admin/players/nobody/activity", nil, nil); code != 404 {
		t.Fatalf("unknown player: %d", code)
	}
}
