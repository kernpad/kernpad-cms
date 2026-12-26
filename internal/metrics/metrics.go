// Package metrics exposes a tiny Prometheus text endpoint and counters used by
// the ops dashboard. It intentionally avoids a metrics dependency.
package metrics

import (
	"fmt"
	"net/http"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	requests   atomic.Int64
	errors5xx  atomic.Int64
	inflight   atomic.Int64
	durationMs atomic.Int64
	startedAt  = time.Now()
	mu         sync.RWMutex
	extra      = map[string]*atomic.Int64{}
	gauges     = map[string]float64{}
)

// SlowRequest is a bounded recent history entry for slow HTTP requests.
type SlowRequest struct {
	At         string  `json:"at"`
	Method     string  `json:"method"`
	Path       string  `json:"path"`
	Status     int     `json:"status"`
	DurationMs float64 `json:"duration_ms"`
}

// SlowQuery is a bounded recent history entry for slow database queries.
type SlowQuery struct {
	At         string  `json:"at"`
	Driver     string  `json:"driver"`
	Op         string  `json:"op"`
	Query      string  `json:"query"`
	DurationMs float64 `json:"duration_ms"`
}

const latencyWindowSize = 4096
const slowHistoryLimit = 50

var (
	latMu                sync.Mutex
	latSamples           = make([]float64, 0, latencyWindowSize)
	latPos               int
	slowRequests         []SlowRequest
	slowQueries          []SlowQuery
	slowRequestsTotal    atomic.Int64
	slowQueriesTotal     atomic.Int64
	dbQueriesTotal       atomic.Int64
	slowRequestThreshold atomic.Int64
	slowQueryThreshold   atomic.Int64
)

func init() {
	slowRequestThreshold.Store(800)
	slowQueryThreshold.Store(200)
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("KERNPAD_SLOW_REQUEST_MS"))); err == nil && v > 0 {
		slowRequestThreshold.Store(int64(v))
	}
	if v, err := strconv.Atoi(strings.TrimSpace(os.Getenv("KERNPAD_SLOW_QUERY_MS"))); err == nil && v > 0 {
		slowQueryThreshold.Store(int64(v))
	}
}

// ConfigureThresholds overrides slow request/query thresholds (milliseconds).
// Zero keeps the current value; negative values restore the defaults.
func ConfigureThresholds(requestMs, queryMs int) {
	if requestMs < 0 {
		slowRequestThreshold.Store(800)
	} else if requestMs > 0 {
		slowRequestThreshold.Store(int64(requestMs))
	}
	if queryMs < 0 {
		slowQueryThreshold.Store(200)
	} else if queryMs > 0 {
		slowQueryThreshold.Store(int64(queryMs))
	}
}

// Counter returns a named counter that is exported by Handler.
func Counter(name string) *atomic.Int64 {
	mu.Lock()
	defer mu.Unlock()
	c, ok := extra[name]
	if !ok {
		c = &atomic.Int64{}
		extra[name] = c
	}
	return c
}

// SetGauge sets the current value of a named gauge exported by Handler.
func SetGauge(name string, v float64) {
	mu.Lock()
	gauges[name] = v
	mu.Unlock()
}

// Gauge returns the current value of a named gauge (for JSON status views).
func Gauge(name string) float64 {
	mu.RLock()
	defer mu.RUnlock()
	return gauges[name]
}

// Observe records one HTTP request.
func Observe(status int, d time.Duration) {
	requests.Add(1)
	if status >= 500 {
		errors5xx.Add(1)
	}
	durationMs.Add(d.Milliseconds())
	ms := float64(d) / float64(time.Millisecond)
	latMu.Lock()
	if len(latSamples) < latencyWindowSize {
		latSamples = append(latSamples, ms)
	} else {
		latSamples[latPos%latencyWindowSize] = ms
	}
	latPos++
	latMu.Unlock()
}

// RecordSlowRequest records one request when it exceeds KERNPAD_SLOW_REQUEST_MS.
func RecordSlowRequest(method, path string, status int, d time.Duration) bool {
	ms := float64(d) / float64(time.Millisecond)
	if ms < float64(slowRequestThreshold.Load()) {
		return false
	}
	slowRequestsTotal.Add(1)
	entry := SlowRequest{At: time.Now().Format(time.RFC3339), Method: method, Path: path, Status: status, DurationMs: round2(ms)}
	latMu.Lock()
	slowRequests = append(slowRequests, entry)
	if len(slowRequests) > slowHistoryLimit {
		slowRequests = append([]SlowRequest(nil), slowRequests[len(slowRequests)-slowHistoryLimit:]...)
	}
	latMu.Unlock()
	return true
}

// ObserveDBQuery records one wrapped database query and keeps a bounded slow
// query history when it exceeds KERNPAD_SLOW_QUERY_MS.
func ObserveDBQuery(driver, op, query string, d time.Duration) {
	dbQueriesTotal.Add(1)
	ms := float64(d) / float64(time.Millisecond)
	if ms < float64(slowQueryThreshold.Load()) {
		return
	}
	slowQueriesTotal.Add(1)
	q := strings.Join(strings.Fields(query), " ")
	if len(q) > 300 {
		q = q[:300] + "…"
	}
	entry := SlowQuery{At: time.Now().Format(time.RFC3339), Driver: driver, Op: op, Query: q, DurationMs: round2(ms)}
	latMu.Lock()
	slowQueries = append(slowQueries, entry)
	if len(slowQueries) > slowHistoryLimit {
		slowQueries = append([]SlowQuery(nil), slowQueries[len(slowQueries)-slowHistoryLimit:]...)
	}
	latMu.Unlock()
}

func round2(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if p <= 0 {
		return sorted[0]
	}
	if p >= 1 {
		return sorted[len(sorted)-1]
	}
	pos := p * float64(len(sorted)-1)
	lo := int(pos)
	hi := lo + 1
	if hi >= len(sorted) {
		hi = lo
	}
	frac := pos - float64(lo)
	return sorted[lo] + (sorted[hi]-sorted[lo])*frac
}

func latencyStats() map[string]any {
	latMu.Lock()
	samples := append([]float64(nil), latSamples...)
	sr := append([]SlowRequest(nil), slowRequests...)
	sq := append([]SlowQuery(nil), slowQueries...)
	latMu.Unlock()
	sort.Float64s(samples)
	sum := 0.0
	for _, v := range samples {
		sum += v
	}
	avg, p50, p95, p99, max := 0.0, 0.0, 0.0, 0.0, 0.0
	if len(samples) > 0 {
		avg = sum / float64(len(samples))
		p50 = percentile(samples, 0.50)
		p95 = percentile(samples, 0.95)
		p99 = percentile(samples, 0.99)
		max = samples[len(samples)-1]
	}
	if sr == nil {
		sr = []SlowRequest{}
	}
	if sq == nil {
		sq = []SlowQuery{}
	}
	return map[string]any{
		"latency_samples":           len(samples),
		"latency_window":            latencyWindowSize,
		"avg_ms":                    round2(avg),
		"p50_ms":                    round2(p50),
		"p95_ms":                    round2(p95),
		"p99_ms":                    round2(p99),
		"max_ms":                    round2(max),
		"slow_requests_total":       slowRequestsTotal.Load(),
		"slow_queries_total":        slowQueriesTotal.Load(),
		"db_queries_total":          dbQueriesTotal.Load(),
		"slow_request_threshold_ms": slowRequestThreshold.Load(),
		"slow_query_threshold_ms":   slowQueryThreshold.Load(),
		"slow_requests":             sr,
		"slow_queries":              sq,
	}
}

// Snapshot returns JSON-friendly latency, slow history and counter data for the
// observability API.
func Snapshot() map[string]any {
	out := latencyStats()
	out["requests_total"] = requests.Load()
	out["errors_5xx_total"] = errors5xx.Load()
	out["inflight"] = inflight.Load()
	out["uptime_seconds"] = int64(time.Since(startedAt).Seconds())
	return out
}

// IncInflight / DecInflight track concurrent requests.
func IncInflight() { inflight.Add(1) }
func DecInflight() { inflight.Add(-1) }

// Handler writes the Prometheus exposition format.
func Handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	write := func(name, help, typ string, value any) {
		fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n%s %v\n", name, help, name, typ, name, value)
	}
	write("kernpad_http_requests_total", "Total HTTP requests.", "counter", requests.Load())
	write("kernpad_http_errors_total", "Total 5xx responses.", "counter", errors5xx.Load())
	write("kernpad_http_inflight", "In-flight requests.", "gauge", inflight.Load())
	write("kernpad_http_duration_ms_total", "Sum of request durations in ms.", "counter", durationMs.Load())
	write("kernpad_uptime_seconds", "Process uptime in seconds.", "gauge", int64(time.Since(startedAt).Seconds()))
	write("kernpad_goroutines", "Goroutines.", "gauge", runtime.NumGoroutine())
	stats := latencyStats()
	write("kernpad_http_latency_ms_p50", "HTTP request latency p50 (recent window).", "gauge", stats["p50_ms"])
	write("kernpad_http_latency_ms_p95", "HTTP request latency p95 (recent window).", "gauge", stats["p95_ms"])
	write("kernpad_http_latency_ms_p99", "HTTP request latency p99 (recent window).", "gauge", stats["p99_ms"])
	write("kernpad_http_latency_ms_max", "HTTP request latency max (recent window).", "gauge", stats["max_ms"])
	write("kernpad_http_slow_requests_total", "Slow HTTP requests over threshold.", "counter", slowRequestsTotal.Load())
	write("kernpad_db_queries_total", "Wrapped database queries.", "counter", dbQueriesTotal.Load())
	write("kernpad_db_slow_queries_total", "Slow database queries over threshold.", "counter", slowQueriesTotal.Load())
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	write("kernpad_memory_alloc_bytes", "Allocated heap bytes.", "gauge", mem.Alloc)
	mu.RLock()
	names := make([]string, 0, len(extra))
	for name := range extra {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		write("kernpad_"+name, "Application counter "+name, "counter", extra[name].Load())
	}
	gnames := make([]string, 0, len(gauges))
	for name := range gauges {
		gnames = append(gnames, name)
	}
	sort.Strings(gnames)
	gvals := make([]float64, len(gnames))
	for i, name := range gnames {
		gvals[i] = gauges[name]
	}
	mu.RUnlock()
	for i, name := range gnames {
		write("kernpad_"+name, "Application gauge "+name, "gauge", gvals[i])
	}
}
