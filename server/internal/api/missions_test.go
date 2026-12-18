package api

import "testing"

func TestMissionsEndpoint(t *testing.T) {
	ts, _ := newServer(t)
	c := newClient(t, ts)
	var out struct {
		EndsAt   int64 `json:"endsAt"`
		Missions []struct {
			ID       string `json:"id"`
			Title    string `json:"title"`
			Goal     int    `json:"goal"`
			Progress int    `json:"progress"`
			Done     bool   `json:"done"`
			XP       int    `json:"xp"`
		} `json:"missions"`
	}
	if code := c.do("GET", "/api/missions", nil, &out); code != 401 {
		t.Fatalf("signed out: %d", code)
	}
	signUp(t, c, "Ama", "ama@example.com")
	if code := c.do("GET", "/api/missions", nil, &out); code != 200 {
		t.Fatalf("missions: %d", code)
	}
	if len(out.Missions) != 3 || out.Missions[0].Title != "Make 10 calls" || out.Missions[0].Goal != 10 ||
		out.Missions[0].Progress != 0 || out.Missions[0].XP != 25 || out.EndsAt%86_400_000 != 0 {
		t.Fatalf("missions: %+v", out)
	}
}
