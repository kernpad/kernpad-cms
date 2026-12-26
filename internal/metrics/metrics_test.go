package metrics

import (
	"strings"
	"testing"
	"time"
)

func TestLatencySnapshotAndSlowHistory(t *testing.T) {
	latMu.Lock()
	latSamples = nil
	latPos = 0
	slowRequests = nil
	slowQueries = nil
	latMu.Unlock()
	ConfigureThresholds(10, 5)
	defer ConfigureThresholds(-1, -1)

	for i := 1; i <= 100; i++ {
		Observe(200, time.Duration(i)*time.Millisecond)
	}
	snap := Snapshot()
	if snap["p50_ms"].(float64) < 45 || snap["p50_ms"].(float64) > 55 {
		t.Fatalf("unexpected p50: %v", snap["p50_ms"])
	}
	if snap["p95_ms"].(float64) < 90 || snap["p99_ms"].(float64) < 95 {
		t.Fatalf("unexpected p95/p99: %v / %v", snap["p95_ms"], snap["p99_ms"])
	}
	if !RecordSlowRequest("GET", "/slow", 200, 25*time.Millisecond) {
		t.Fatal("expected slow request to be recorded")
	}
	if RecordSlowRequest("GET", "/fast", 200, 2*time.Millisecond) {
		t.Fatal("fast request should not be recorded")
	}
	ObserveDBQuery("sqlite", "query", "SELECT 1", 12*time.Millisecond)
	ObserveDBQuery("sqlite", "query", "SELECT 2", time.Millisecond)
	if got := Snapshot()["slow_queries_total"].(int64); got < 1 {
		t.Fatalf("expected slow query count, got %d", got)
	}
	snap = Snapshot()
	if len(snap["slow_requests"].([]SlowRequest)) == 0 || !strings.Contains(snap["slow_queries"].([]SlowQuery)[0].Query, "SELECT 1") {
		t.Fatalf("slow history missing: %+v", snap)
	}
}
