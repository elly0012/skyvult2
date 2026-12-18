package api

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/elly0012/skyvult2/server/internal/store"
)

// ── Request metrics: one bucket per minute for the last 24 hours, kept in memory ──

// latBounds are the upper edges (ms) of the latency histogram; the last bucket is everything slower.
var latBounds = [...]int64{5, 10, 25, 50, 100, 250, 500, 1000, 2500}

const metricMinutes = 24 * 60

type minuteStats struct {
	minute                int64 // unix minute this bucket holds; stale buckets are skipped
	req, c4xx, c5xx, c429 int
	lat                   [len(latBounds) + 1]int
}

type metrics struct {
	mu      sync.Mutex
	ring    [metricMinutes]minuteStats
	started time.Time
}

func newMetrics(now time.Time) *metrics { return &metrics{started: now} }

func (m *metrics) record(now time.Time, status int, took time.Duration) {
	mn := now.Unix() / 60
	ms := took.Milliseconds()
	m.mu.Lock()
	defer m.mu.Unlock()
	b := &m.ring[mn%metricMinutes]
	if b.minute != mn {
		*b = minuteStats{minute: mn}
	}
	b.req++
	switch {
	case status == http.StatusTooManyRequests:
		b.c429++
		b.c4xx++
	case status >= 500:
		b.c5xx++
	case status >= 400:
		b.c4xx++
	}
	i := sort.Search(len(latBounds), func(i int) bool { return ms <= latBounds[i] })
	b.lat[i]++
}

// MetricPoint is one column of a chart: totals over `step` minutes.
type MetricPoint struct {
	At       int64 `json:"at"` // unix ms of the column's start
	Requests int   `json:"requests"`
	Errors4  int   `json:"errors4xx"`
	Errors5  int   `json:"errors5xx"`
	Limited  int   `json:"limited"`
	P50      int64 `json:"p50Ms"`
	P95      int64 `json:"p95Ms"`
}

// series sums the last n columns of step minutes each, oldest first.
func (m *metrics) series(now time.Time, n, step int) []MetricPoint {
	end := now.Unix()/60 + 1 // exclusive
	start := end - int64(n*step)
	out := make([]MetricPoint, n)
	m.mu.Lock()
	defer m.mu.Unlock()
	for c := range n {
		var agg minuteStats
		from := start + int64(c*step)
		for mn := from; mn < from+int64(step); mn++ {
			b := m.ring[((mn%metricMinutes)+metricMinutes)%metricMinutes]
			if b.minute != mn {
				continue
			}
			agg.req += b.req
			agg.c4xx += b.c4xx
			agg.c5xx += b.c5xx
			agg.c429 += b.c429
			for i := range agg.lat {
				agg.lat[i] += b.lat[i]
			}
		}
		out[c] = MetricPoint{At: from * 60_000, Requests: agg.req, Errors4: agg.c4xx, Errors5: agg.c5xx, Limited: agg.c429,
			P50: quantile(agg.lat, 0.5), P95: quantile(agg.lat, 0.95)}
	}
	return out
}

// quantile reads the histogram's upper bound at q (0 when empty; the slowest bucket reports 2× the last edge).
func quantile(h [len(latBounds) + 1]int, q float64) int64 {
	total := 0
	for _, n := range h {
		total += n
	}
	if total == 0 {
		return 0
	}
	want := int(q*float64(total) + 0.5)
	want = max(want, 1)
	seen := 0
	for i, n := range h {
		seen += n
		if seen >= want {
			if i < len(latBounds) {
				return latBounds[i]
			}
			return latBounds[len(latBounds)-1] * 2
		}
	}
	return 0
}

// ── Machine readings (Linux; zero values elsewhere) ──

type hostStats struct {
	CPUs      int     `json:"cpus"`
	Load1     float64 `json:"load1"`
	Load5     float64 `json:"load5"`
	MemTotal  int64   `json:"memTotal"`
	MemFree   int64   `json:"memAvailable"`
	DiskTotal int64   `json:"diskTotal"`
	DiskFree  int64   `json:"diskFree"`
	UptimeSec int64   `json:"uptimeSec"`
}

func readHost(dir string) hostStats {
	h := hostStats{CPUs: runtime.NumCPU()}
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		f := strings.Fields(string(b))
		if len(f) >= 2 {
			h.Load1, _ = strconv.ParseFloat(f[0], 64)
			h.Load5, _ = strconv.ParseFloat(f[1], 64)
		}
	}
	if f, err := os.Open("/proc/meminfo"); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			k, v, ok := strings.Cut(sc.Text(), ":")
			if !ok {
				continue
			}
			kb, _ := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(v), " kB"), 10, 64)
			switch k {
			case "MemTotal":
				h.MemTotal = kb << 10
			case "MemAvailable":
				h.MemFree = kb << 10
			}
		}
		f.Close()
	}
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) == nil {
		h.DiskTotal = int64(st.Blocks) * st.Bsize // #nosec G115 -- block counts fit easily
		h.DiskFree = int64(st.Bavail) * st.Bsize  // #nosec G115
	}
	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			up, _ := strconv.ParseFloat(f[0], 64)
			h.UptimeSec = int64(up)
		}
	}
	return h
}

type backupInfo struct {
	Count  int    `json:"count"`
	Latest string `json:"latest,omitempty"`
	At     int64  `json:"at,omitempty"` // unix ms
	Size   int64  `json:"size,omitempty"`
}

// readBackups looks in <db folder>/backups, where the nightly backup timer writes.
func readBackups(dbPath string) backupInfo {
	var out backupInfo
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(dbPath), "backups", "skyvult-*.db*"))
	for _, f := range files {
		fi, err := os.Stat(f)
		if err != nil {
			continue
		}
		out.Count++
		if ms := fi.ModTime().UnixMilli(); ms > out.At {
			out.At, out.Latest, out.Size = ms, filepath.Base(f), fi.Size()
		}
	}
	return out
}

func fileSize(p string) int64 {
	if fi, err := os.Stat(p); err == nil {
		return fi.Size()
	}
	return 0
}

// release is the folder name of the running build (deploy/deploy.sh puts each in releases/<name>/).
func release() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return filepath.Base(filepath.Dir(exe))
}

// ── GET /api/admin/system ──

type systemOut struct {
	Now        int64         `json:"now"`
	Release    string        `json:"release"`
	StartedAt  int64         `json:"startedAt"`
	Host       hostStats     `json:"host"`
	Process    procOut       `json:"process"`
	Database   dbOut         `json:"database"`
	Backups    backupInfo    `json:"backups"`
	Live       liveOut       `json:"live"`
	LastHour   []MetricPoint `json:"lastHour"` // 60 × 1 minute
	LastDay    []MetricPoint `json:"lastDay"`  // 96 × 15 minutes
	Thresholds thresholds    `json:"thresholds"`
}

type procOut struct {
	Goroutines int    `json:"goroutines"`
	HeapBytes  uint64 `json:"heapBytes"`
	SysBytes   uint64 `json:"sysBytes"`
}

type dbOut struct {
	Bytes    int64 `json:"bytes"`
	WALBytes int64 `json:"walBytes"`
}

type liveOut struct {
	Sockets int `json:"sockets"`
	Online  int `json:"online"`
}

// thresholds are the watchdog's alert lines, shown on the dashboard so the numbers mean something.
type thresholds struct {
	DiskUsedPct   int   `json:"diskUsedPct"`
	MemAvailPct   int   `json:"memAvailablePct"`
	Errors5xx5Min int   `json:"errors5xxIn5Min"`
	P95Ms         int64 `json:"p95Ms"`
	BackupHours   int   `json:"backupHours"`
}

var watch = thresholds{DiskUsedPct: 85, MemAvailPct: 10, Errors5xx5Min: 10, P95Ms: 1000, BackupHours: 36}

func (s *Server) systemNow() systemOut {
	now := s.now()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return systemOut{
		Now: now.UnixMilli(), Release: release(), StartedAt: s.metrics.started.UnixMilli(),
		Host:     readHost(filepath.Dir(s.cfg.DBPath)),
		Process:  procOut{Goroutines: runtime.NumGoroutine(), HeapBytes: ms.HeapAlloc, SysBytes: ms.Sys},
		Database: dbOut{Bytes: fileSize(s.cfg.DBPath), WALBytes: fileSize(s.cfg.DBPath + "-wal")},
		Backups:  readBackups(s.cfg.DBPath),
		Live:     liveOut{Sockets: s.gate.sockets(), Online: s.visits.online()},
		LastHour: s.metrics.series(now, 60, 1), LastDay: s.metrics.series(now, 96, 15),
		Thresholds: watch,
	}
}

func (s *Server) adminSystem(w http.ResponseWriter, _ *http.Request, _ *store.User) {
	writeJSON(w, http.StatusOK, s.systemNow())
}

// ── Watchdog: checks once a minute and sends a Telegram alert when something needs a look ──

func (s *Server) RunWatchdog(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			for _, p := range s.checkHealth() {
				s.alert("watch:"+p.key, 2*time.Hour, p.text)
			}
		}
	}
}

type problem struct{ key, text string }

// checkHealth lists what is wrong right now; RunWatchdog spaces out the repeats.
func (s *Server) checkHealth() []problem {
	sys := s.systemNow()
	var out []problem
	h := sys.Host
	if h.DiskTotal > 0 {
		used := 100 - int(h.DiskFree*100/h.DiskTotal)
		if used >= watch.DiskUsedPct {
			out = append(out, problem{"disk", fmt.Sprintf("💾 Disk %d%% full (%s free). Old backups or logs may need clearing.", used, bytesText(h.DiskFree))})
		}
	}
	if h.MemTotal > 0 && int(h.MemFree*100/h.MemTotal) < watch.MemAvailPct {
		out = append(out, problem{"memory", fmt.Sprintf("🧠 Memory low: %s available of %s.", bytesText(h.MemFree), bytesText(h.MemTotal))})
	}
	last5 := s.metrics.series(s.now(), 5, 1)
	var e5, req int
	var lat [len(latBounds) + 1]int
	for _, p := range last5 {
		e5 += p.Errors5
		req += p.Requests
	}
	if e5 >= watch.Errors5xx5Min {
		out = append(out, problem{"5xx", fmt.Sprintf("🔥 %d server errors in the last 5 minutes (of %d requests).", e5, req)})
	}
	// p95 over 5 whole minutes, only with enough traffic to mean something.
	s.metrics.mu.Lock()
	nowMin := s.now().Unix() / 60
	for mn := nowMin - 4; mn <= nowMin; mn++ {
		if b := s.metrics.ring[mn%metricMinutes]; b.minute == mn {
			for i := range lat {
				lat[i] += b.lat[i]
			}
		}
	}
	s.metrics.mu.Unlock()
	if p95 := quantile(lat, 0.95); req >= 100 && p95 > watch.P95Ms {
		out = append(out, problem{"slow", fmt.Sprintf("🐢 Slow: 95%% of requests took up to %d ms over the last 5 minutes.", p95)})
	}
	// Backups: only once the server has been up long enough to have made one.
	if s.now().Sub(s.metrics.started) > time.Duration(watch.BackupHours)*time.Hour {
		b := sys.Backups
		if b.Count == 0 || s.now().Sub(time.UnixMilli(b.At)) > time.Duration(watch.BackupHours)*time.Hour {
			out = append(out, problem{"backup", fmt.Sprintf("🗄️ No database backup in the last %d hours. Check: systemctl status skyvult-backup", watch.BackupHours)})
		}
	}
	return out
}

func bytesText(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
	default:
		return fmt.Sprintf("%d KB", n>>10)
	}
}
