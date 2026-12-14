package api

import (
	"net/url"
	"sync"
	"time"
)

// limiter is a small in-memory sliding-window rate limiter. Fine for one server process;
// move it to shared storage (e.g. Redis) before running more than one.
type limiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
	now  func() time.Time
}

func newLimiter() *limiter {
	l := &limiter{hits: map[string][]time.Time{}, now: time.Now}
	go func() {
		for range time.Tick(10 * time.Minute) {
			l.sweep(24 * time.Hour)
		}
	}()
	return l
}

// allow records a hit for key and reports whether it is within max hits per window.
func (l *limiter) allow(key string, max int, window time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	keep := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < window {
			keep = append(keep, t)
		}
	}
	if len(keep) >= max {
		l.hits[key] = keep
		return false
	}
	l.hits[key] = append(keep, now)
	return true
}

func (l *limiter) sweep(older time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for k, ts := range l.hits {
		if len(ts) == 0 || now.Sub(ts[len(ts)-1]) > older {
			delete(l.hits, k)
		}
	}
}

func urlHost(origin string) (string, error) {
	u, err := url.Parse(origin)
	if err != nil {
		return "", err
	}
	return u.Host, nil
}
