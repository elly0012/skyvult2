// Command loadtest plays Skyvult with many simulated players at once and reports how the server
// holds up: request latency, how late live round updates arrive, stalls, errors, and the
// server's CPU and memory.
//
// Each player signs up, keeps a room's live feed and its own /ws/me feed open, picks up or down
// (or passes when out of points) in every round, checks its wallet and the leaderboard now
// and then, and some players chat.
//
//	go run ./cmd/loadtest -players 1000 -ramp 60s -duration 3m -pid $(pgrep -f 'skyvult$')
//
// It creates real accounts, so it only targets this machine unless -allow-remote is given.
// The server must run with SKYVULT_TRUST_PROXY=1: each player gets its own made-up address in
// X-Forwarded-For, otherwise the sign-up limit (5 an hour per address) stops the test.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

var (
	base        = flag.String("url", "http://127.0.0.1:18080", "server to test")
	players     = flag.Int("players", 200, "simulated players")
	ramp        = flag.Duration("ramp", 30*time.Second, "time over which players arrive")
	duration    = flag.Duration("duration", 2*time.Minute, "how long to run after the ramp starts")
	roomsFlag   = flag.String("rooms", "demo,calm,storm,cup", "rooms to spread players over (one name = everyone in one room)")
	pid         = flag.Int("pid", 0, "server process id, to sample its CPU and memory (Linux)")
	jsonOut     = flag.String("json", "", "also write the results to this file")
	allowRemote = flag.Bool("allow-remote", false, "allow a non-local -url (creates real accounts there)")
)

// ── Measurements ─────────────────────────────────────────────────────────

type hist struct {
	mu   sync.Mutex
	ms   []float64
	errs map[string]int
}

func (h *hist) add(d time.Duration) {
	h.mu.Lock()
	h.ms = append(h.ms, float64(d.Microseconds())/1000)
	h.mu.Unlock()
}
func (h *hist) fail(why string) {
	h.mu.Lock()
	if h.errs == nil {
		h.errs = map[string]int{}
	}
	h.errs[why]++
	h.mu.Unlock()
}

type summary struct {
	Count  int            `json:"count"`
	P50    float64        `json:"p50Ms"`
	P95    float64        `json:"p95Ms"`
	P99    float64        `json:"p99Ms"`
	Max    float64        `json:"maxMs"`
	Errors map[string]int `json:"errors,omitempty"`
}

func (h *hist) summary() summary {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := summary{Count: len(h.ms), Errors: h.errs}
	if len(h.ms) == 0 {
		return s
	}
	v := slices.Clone(h.ms)
	slices.Sort(v)
	at := func(q float64) float64 { return v[min(len(v)-1, int(q*float64(len(v))))] }
	s.P50, s.P95, s.P99, s.Max = at(.50), at(.95), at(.99), v[len(v)-1]
	return s
}

// window keeps the last few seconds of a measure, for the progress lines.
func (h *hist) since(n int) (cnt int, p95 float64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if n >= len(h.ms) {
		return 0, 0
	}
	v := slices.Clone(h.ms[n:])
	slices.Sort(v)
	return len(v), v[min(len(v)-1, int(.95*float64(len(v))))]
}
func (h *hist) n() int { h.mu.Lock(); defer h.mu.Unlock(); return len(h.ms) }

var (
	reqs     sync.Map // endpoint → *hist
	wsLag    hist     // receive time − serverNow of each round update
	wsGap    hist     // time between consecutive updates on one feed (should be ~400 ms)
	wsConn   hist     // time to open a live feed
	active   atomic.Int64
	picksOK  atomic.Int64
	picksBad atomic.Int64 // refused: late, or out of points
	feedsUp  atomic.Int64
	dropped  atomic.Int64 // feeds the server closed or that failed mid-run
	stalls   atomic.Int64 // gaps over 1.5 s
)

func endpoint(name string) *hist {
	h, _ := reqs.LoadOrStore(name, &hist{})
	return h.(*hist)
}

// ── A player ─────────────────────────────────────────────────────────────

type player struct {
	n     int
	ip    string
	http  *http.Client
	jar   http.CookieJar
	room  string
	stake float64
	pts   atomic.Int64 // hundredths
}

var transport = &http.Transport{MaxIdleConns: 4096, MaxIdleConnsPerHost: 4096, IdleConnTimeout: 90 * time.Second}

func (p *player) call(ctx context.Context, name, method, path string, body any, out any) (int, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequestWithContext(ctx, method, *base+path, rd)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set("X-Forwarded-For", p.ip)
	t := time.Now()
	res, err := p.http.Do(req)
	h := endpoint(name)
	if err != nil {
		if ctx.Err() == nil {
			h.fail("network: " + shortErr(err))
		}
		return 0, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	h.add(time.Since(t))
	if res.StatusCode >= 400 {
		var e struct{ Error string }
		json.Unmarshal(b, &e)
		h.fail(fmt.Sprintf("%d %s", res.StatusCode, e.Error))
		return res.StatusCode, nil
	}
	if out != nil {
		json.Unmarshal(b, out)
	}
	return res.StatusCode, nil
}

func shortErr(err error) string {
	s := err.Error()
	if i := strings.LastIndex(s, ": "); i >= 0 {
		s = s[i+2:]
	}
	return s
}

type roundState struct {
	RoundID     string  `json:"roundId"`
	Phase       string  `json:"phase"`
	PhaseEndsAt int64   `json:"phaseEndsAt"`
	ServerNow   int64   `json:"serverNow"`
	MyPick      *string `json:"myPick"`
}

func (p *player) dial(ctx context.Context, path string) (*websocket.Conn, error) {
	u, _ := url.Parse(*base)
	hdr := http.Header{"X-Forwarded-For": {p.ip}}
	for _, c := range p.jar.Cookies(u) {
		hdr.Add("Cookie", c.Name+"="+c.Value)
	}
	ws := strings.Replace(*base, "http", "ws", 1) + path
	t := time.Now()
	c, _, err := websocket.Dial(ctx, ws, &websocket.DialOptions{HTTPHeader: hdr, HTTPClient: &http.Client{Transport: transport}})
	if err != nil {
		if ctx.Err() == nil {
			wsConn.fail(shortErr(err))
		}
		return nil, err
	}
	wsConn.add(time.Since(t))
	c.SetReadLimit(1 << 20)
	feedsUp.Add(1)
	return c, nil
}

func (p *player) run(ctx context.Context) {
	var me struct {
		ID     string  `json:"id"`
		Points float64 `json:"points"`
	}
	email := fmt.Sprintf("load-%d-%d@loadtest.example", time.Now().UnixNano(), p.n)
	if code, err := p.call(ctx, "POST /api/auth/signup", "POST", "/api/auth/signup",
		map[string]string{"name": fmt.Sprintf("Load %d", p.n), "email": email, "password": "load-test-password"}, &me); err != nil || code != 200 {
		return
	}
	p.pts.Store(int64(me.Points * 100))
	active.Add(1)
	defer active.Add(-1)

	// /ws/me: balance pushes. Just drain it and count it as a feed.
	if c, err := p.dial(ctx, "/ws/me"); err == nil {
		go func() {
			defer c.CloseNow()
			for {
				_, b, err := c.Read(ctx)
				if err != nil {
					if ctx.Err() == nil {
						dropped.Add(1)
					}
					return
				}
				var u struct{ Points float64 }
				if json.Unmarshal(b, &u) == nil {
					p.pts.Store(int64(u.Points * 100))
				}
			}
		}()
	}

	c, err := p.dial(ctx, "/ws/rooms/"+p.room)
	if err != nil {
		return
	}
	defer c.CloseNow()

	// Background browsing: wallet, profile, leaderboard, and for some players, chat.
	go func() {
		chatty := rand.IntN(10) == 0
		next := func(avg time.Duration) <-chan time.Time {
			return time.After(time.Duration(float64(avg) * (0.5 + rand.Float64())))
		}
		wallet, board, chat := next(15*time.Second), next(30*time.Second), next(45*time.Second)
		for {
			select {
			case <-ctx.Done():
				return
			case <-wallet:
				p.call(ctx, "GET /api/wallet", "GET", "/api/wallet", nil, nil)
				p.call(ctx, "GET /api/me", "GET", "/api/me", nil, nil)
				wallet = next(15 * time.Second)
			case <-board:
				p.call(ctx, "GET /api/leaderboard", "GET", "/api/leaderboard?period=day", nil, nil)
				board = next(30 * time.Second)
			case <-chat:
				if chatty {
					p.call(ctx, "POST /api/community", "POST", "/api/community", map[string]string{"text": "gl everyone"}, nil)
					p.call(ctx, "GET /api/community", "GET", "/api/community", nil, nil)
				}
				chat = next(45 * time.Second)
			}
		}
	}()

	var last time.Time
	picked := ""
	for {
		_, b, err := c.Read(ctx)
		now := time.Now()
		if err != nil {
			if ctx.Err() == nil {
				dropped.Add(1)
			}
			return
		}
		var st roundState
		if json.Unmarshal(b, &st) != nil {
			continue
		}
		wsLag.add(time.Duration(now.UnixMilli()-st.ServerNow) * time.Millisecond)
		if !last.IsZero() {
			gap := now.Sub(last)
			wsGap.add(gap)
			if gap > 1500*time.Millisecond {
				stalls.Add(1)
			}
		}
		last = now
		if st.Phase == "open" && st.MyPick == nil && picked != st.RoundID {
			picked = st.RoundID
			left := time.Duration(st.PhaseEndsAt-st.ServerNow) * time.Millisecond
			go p.pick(ctx, st.RoundID, left)
		}
	}
}

// pick waits like a person would (most pick early, a few at the last moment) and calls it.
func (p *player) pick(ctx context.Context, roundID string, left time.Duration) {
	wait := time.Duration(rand.Float64() * 0.8 * float64(left))
	if rand.IntN(20) == 0 {
		wait = left - 150*time.Millisecond // the last-second crowd
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(max(0, wait)):
	}
	choice := "pass"
	if float64(p.pts.Load())/100 >= p.stake {
		choice = []string{"up", "down"}[rand.IntN(2)]
	}
	code, err := p.call(ctx, "POST prediction", "POST", "/api/rooms/"+p.room+"/rounds/"+roundID+"/prediction", map[string]string{"pick": choice}, nil)
	switch {
	case err != nil:
	case code == 204:
		picksOK.Add(1)
	default:
		picksBad.Add(1)
	}
}

// ── Server CPU / memory ──────────────────────────────────────────────────

type sample struct{ cpu, rssMB float64 }

func sampleProc(pid int) (ticks int64, rssMB float64, ok bool) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0, 0, false
	}
	f := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+2:]))
	ut, _ := strconv.ParseInt(f[11], 10, 64)
	stt, _ := strconv.ParseInt(f[12], 10, 64)
	st, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0, 0, false
	}
	for _, line := range strings.Split(string(st), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			kb, _ := strconv.ParseFloat(strings.Fields(line)[1], 64)
			rssMB = kb / 1024
		}
	}
	return ut + stt, rssMB, true
}

// ── Main ─────────────────────────────────────────────────────────────────

func main() {
	flag.Parse()
	u, err := url.Parse(*base)
	if err != nil || (!*allowRemote && u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") {
		fmt.Fprintln(os.Stderr, "loadtest creates real accounts: point it at this machine, or pass -allow-remote for a test server you own")
		os.Exit(2)
	}
	rooms := strings.Split(*roomsFlag, ",")

	var listed []struct {
		ID    string
		Stake float64
	}
	res, err := http.Get(*base + "/api/rooms")
	if err != nil {
		fmt.Fprintln(os.Stderr, "server not reachable:", err)
		os.Exit(1)
	}
	json.NewDecoder(res.Body).Decode(&listed)
	res.Body.Close()
	stakes := map[string]float64{}
	for _, r := range listed {
		stakes[r.ID] = r.Stake
	}
	for _, r := range rooms {
		if _, ok := stakes[r]; !ok {
			fmt.Fprintln(os.Stderr, "no such room:", r)
			os.Exit(1)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, *duration)
	defer cancel()

	fmt.Printf("%d players over %s, running %s, rooms %v, against %s\n\n", *players, *ramp, *duration, rooms, *base)
	start := time.Now()
	var wg sync.WaitGroup
	go func() {
		for i := range *players {
			if ctx.Err() != nil {
				return
			}
			jar, _ := cookiejar.New(nil)
			room := rooms[i%len(rooms)]
			p := &player{n: i, ip: fmt.Sprintf("10.%d.%d.%d", i>>16&255, i>>8&255, i&255+1), jar: jar,
				http: &http.Client{Transport: transport, Jar: jar, Timeout: 15 * time.Second}, room: room, stake: stakes[room]}
			wg.Add(1)
			go func() { defer wg.Done(); p.run(ctx) }()
			time.Sleep(*ramp / time.Duration(*players))
		}
	}()

	var samples []sample
	prevTicks, _, _ := sampleProc(*pid)
	prevAt := time.Now()
	lagN, httpN := 0, map[string]int{}
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	fmt.Println("  time  players  feeds   req/s  http p95   update lag p95  stalls  dropped   server CPU   memory")
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case <-tick.C:
			var cnt int
			var p95 float64
			reqs.Range(func(k, v any) bool {
				h := v.(*hist)
				c, q := h.since(httpN[k.(string)])
				httpN[k.(string)] += c
				cnt += c
				p95 = max(p95, q)
				return true
			})
			_, lag := wsLag.since(lagN)
			lagN = wsLag.n()
			cpu, mem := "-", "-"
			if t, rss, ok := sampleProc(*pid); ok {
				pct := float64(t-prevTicks) / 100 / time.Since(prevAt).Seconds() * 100 // 100 clock ticks a second on Linux
				prevTicks, prevAt = t, time.Now()
				samples = append(samples, sample{pct, rss})
				cpu, mem = fmt.Sprintf("%5.0f %%", pct), fmt.Sprintf("%5.0f MB", rss)
			}
			fmt.Printf("%5.0fs  %7d  %5d  %6.0f  %7.0f ms  %11.0f ms  %6d  %7d  %11s  %7s\n",
				time.Since(start).Seconds(), active.Load(), feedsUp.Load()-dropped.Load(), float64(cnt)/5, p95, lag, stalls.Load(), dropped.Load(), cpu, mem)
		}
	}
	cancel()
	wg.Wait()

	// ── Report ──
	type report struct {
		Players     int                `json:"players"`
		Rooms       []string           `json:"rooms"`
		Seconds     float64            `json:"seconds"`
		HTTP        map[string]summary `json:"http"`
		UpdateLag   summary            `json:"updateLag"`
		UpdateGap   summary            `json:"updateGap"`
		FeedConnect summary            `json:"feedConnect"`
		PicksOK     int64              `json:"picksAccepted"`
		PicksBad    int64              `json:"picksRefused"`
		Stalls      int64              `json:"stalls"`
		Dropped     int64              `json:"feedsDropped"`
		CPUMaxPct   float64            `json:"serverCpuMaxPct"`
		CPUAvgPct   float64            `json:"serverCpuAvgPct"`
		RSSMaxMB    float64            `json:"serverMemMaxMB"`
	}
	r := report{Players: *players, Rooms: rooms, Seconds: time.Since(start).Seconds(), HTTP: map[string]summary{},
		UpdateLag: wsLag.summary(), UpdateGap: wsGap.summary(), FeedConnect: wsConn.summary(),
		PicksOK: picksOK.Load(), PicksBad: picksBad.Load(), Stalls: stalls.Load(), Dropped: dropped.Load()}
	reqs.Range(func(k, v any) bool { r.HTTP[k.(string)] = v.(*hist).summary(); return true })
	for _, s := range samples {
		r.CPUMaxPct = max(r.CPUMaxPct, s.cpu)
		r.CPUAvgPct += s.cpu / float64(len(samples))
		r.RSSMaxMB = max(r.RSSMaxMB, s.rssMB)
	}

	fmt.Printf("\n%-26s %7s %8s %8s %8s %8s  errors\n", "", "count", "p50 ms", "p95 ms", "p99 ms", "max ms")
	row := func(name string, s summary) {
		var errs []string
		for k, v := range s.Errors {
			errs = append(errs, fmt.Sprintf("%d× %s", v, k))
		}
		slices.Sort(errs)
		fmt.Printf("%-26s %7d %8.1f %8.1f %8.1f %8.1f  %s\n", name, s.Count, s.P50, s.P95, s.P99, s.Max, strings.Join(errs, "; "))
	}
	var names []string
	for k := range r.HTTP {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, k := range names {
		row(k, r.HTTP[k])
	}
	row("live update lag", r.UpdateLag)
	row("gap between updates", r.UpdateGap)
	row("opening a live feed", r.FeedConnect)
	fmt.Printf("\npicks accepted %d, refused %d · stalls (>1.5 s without an update) %d · feeds dropped %d\n", r.PicksOK, r.PicksBad, r.Stalls, r.Dropped)
	if len(samples) > 0 {
		fmt.Printf("server CPU avg %.0f %%, max %.0f %% (100 %% = one core) · memory max %.0f MB\n", r.CPUAvgPct, r.CPUMaxPct, r.RSSMaxMB)
	}
	if *jsonOut != "" {
		b, _ := json.MarshalIndent(r, "", "  ")
		os.WriteFile(*jsonOut, b, 0o644)
	}
}
