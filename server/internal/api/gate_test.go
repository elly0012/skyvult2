package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestGateBucket(t *testing.T) {
	g := newGate(2, 5, 2, 100)
	now := time.Unix(1000, 0)
	g.now = func() time.Time { return now }
	for i := range 5 {
		if !g.take("1.2.3.4") {
			t.Fatalf("request %d of the burst refused", i+1)
		}
	}
	if g.take("1.2.3.4") {
		t.Fatal("6th request in the same instant allowed past a burst of 5")
	}
	if !g.take("5.6.7.8") {
		t.Fatal("another address was limited by the first one's traffic")
	}
	now = now.Add(time.Second) // 2 tokens back
	got := []bool{g.take("1.2.3.4"), g.take("1.2.3.4"), g.take("1.2.3.4")}
	if !got[0] || !got[1] || got[2] {
		t.Fatalf("after 1s at 2/s got %v, want exactly 2 more", got)
	}
	now = now.Add(time.Hour)
	g.sweep()
	if len(g.buckets) != 0 {
		t.Fatalf("sweep kept %d full buckets", len(g.buckets))
	}
}

func TestGateSockets(t *testing.T) {
	g := newGate(1, 1, 2, 100)
	if a, b := g.openSocket("ip"), g.openSocket("ip"); !a || !b {
		t.Fatal("first two sockets refused")
	}
	if g.openSocket("ip") {
		t.Fatal("third open socket allowed past the cap of 2")
	}
	g.closeSocket("ip")
	if !g.openSocket("ip") {
		t.Fatal("a slot freed by closing was not reusable")
	}
	g.closeSocket("ip")
	g.closeSocket("ip")
	if len(g.open) != 0 {
		t.Fatalf("closed sockets left %v behind", g.open)
	}
}

func TestGateMiddleware(t *testing.T) {
	s := &Server{gate: newGate(0.001, 3, 1, 100)}
	h := s.gateRequests(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	call := func(remote string) int {
		r := httptest.NewRequest("GET", "/api/rooms", nil)
		r.RemoteAddr = remote
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for range 3 {
		if c := call("203.0.113.9:5000"); c != 204 {
			t.Fatalf("within burst got %d", c)
		}
	}
	if c := call("203.0.113.9:5000"); c != http.StatusTooManyRequests {
		t.Fatalf("over the limit got %d, want 429", c)
	}
	for range 10 {
		if c := call("127.0.0.1:5000"); c != 204 {
			t.Fatalf("loopback was limited: %d", c)
		}
	}
}
