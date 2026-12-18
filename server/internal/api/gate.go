package api

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// gate is the per-IP floor under every request: a token bucket for plain requests and a cap on
// open live sockets. The endpoint limits (sign-in, chat, SMS…) stay the real defence; this only
// stops one address from flooding the server. It is generous on purpose: mobile carriers put
// many players behind one address (carrier-grade NAT), and a page load fires a burst of calls.
type gate struct {
	rate    float64 // tokens added per second
	burst   float64 // bucket size
	maxWS   int     // open sockets per address
	wsRate  int     // new sockets per address per minute
	mu      sync.Mutex
	buckets map[string]*bucket
	open    map[string]int
	wsNew   *limiter
	now     func() time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newGate(rate, burst float64, maxWS, wsRate int) *gate {
	g := &gate{rate: rate, burst: burst, maxWS: maxWS, wsRate: wsRate,
		buckets: map[string]*bucket{}, open: map[string]int{}, wsNew: newLimiter(), now: time.Now}
	go func() {
		for range time.Tick(5 * time.Minute) {
			g.sweep()
		}
	}()
	return g
}

// take spends one token for ip and reports whether the request may go ahead.
func (g *gate) take(ip string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	b := g.buckets[ip]
	if b == nil {
		b = &bucket{tokens: g.burst, last: now}
		g.buckets[ip] = b
	}
	b.tokens = min(g.burst, b.tokens+now.Sub(b.last).Seconds()*g.rate)
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// openSocket reserves a socket slot for ip; the caller must call closeSocket when it ends.
func (g *gate) openSocket(ip string) bool {
	if !g.wsNew.allow("ws:"+ip, g.wsRate, time.Minute) {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.open[ip] >= g.maxWS {
		return false
	}
	g.open[ip]++
	return true
}

func (g *gate) closeSocket(ip string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.open[ip]--; g.open[ip] <= 0 {
		delete(g.open, ip)
	}
}

// sweep forgets buckets that have refilled (an idle address costs nothing).
func (g *gate) sweep() {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	for ip, b := range g.buckets {
		if b.tokens+now.Sub(b.last).Seconds()*g.rate >= g.burst {
			delete(g.buckets, ip)
		}
	}
}

// isLoopback: requests from the machine itself (health checks, the load test, local dev)
// are not limited. Behind Caddy, real visitors' addresses come from X-Forwarded-For.
func isLoopback(ip string) bool {
	p := net.ParseIP(ip)
	return p != nil && p.IsLoopback()
}

func (s *Server) gateRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := s.clientIP(r)
		if isLoopback(ip) {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/ws/") {
			if !s.gate.openSocket(ip) {
				w.Header().Set("Retry-After", "30")
				writeError(w, http.StatusTooManyRequests, "Too many live connections from your network — please try again shortly")
				return
			}
			defer s.gate.closeSocket(ip)
		} else if !s.gate.take(ip) {
			w.Header().Set("Retry-After", "5")
			writeError(w, http.StatusTooManyRequests, "Too many requests — please slow down and try again")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// sockets is how many live sockets are open across all addresses (loopback ones aren't counted).
func (g *gate) sockets() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, c := range g.open {
		n += c
	}
	return n
}
