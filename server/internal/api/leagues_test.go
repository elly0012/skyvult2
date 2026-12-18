package api

import "testing"

func TestLeagueEndpoint(t *testing.T) {
	ts, _ := newServer(t)
	c := newClient(t, ts)
	var out struct {
		Tier     string         `json:"tier"`
		Joined   bool           `json:"joined"`
		MinCalls int            `json:"minCalls"`
		Rows     []leagueRowOut `json:"rows"`
		EndsAt   int64          `json:"endsAt"`
		Last     any            `json:"last"`
	}
	if code := c.do("GET", "/api/league", nil, &out); code != 401 {
		t.Fatalf("signed out: %d", code)
	}
	signUp(t, c, "Ama", "ama@example.com")
	if code := c.do("GET", "/api/league", nil, &out); code != 200 {
		t.Fatalf("league: %d", code)
	}
	if out.Tier != "Bronze" || out.Joined || out.Rows == nil || len(out.Rows) != 0 || out.MinCalls != 20 || out.Last != nil || out.EndsAt == 0 {
		t.Fatalf("new player: %+v", out)
	}
}
