package server

import "testing"

func TestComputeAlertsV18(t *testing.T) {
	s := &Server{}
	st := map[string]string{
		"ops.backup_interval_hours":      "24",
		"ops.alert_job_failed":           "3",
		"ops.alert_compensation_backlog": "5",
		"ops.drill_alert_fail":           "1",
	}
	services := map[string]any{
		"db":      map[string]any{"ok": false},
		"storage": map[string]any{"ready": true},
	}
	alerts := s.computeAlerts(st, map[string]int{"failed": 3}, map[string]int{"failed": 1}, true, 49*3600, restoreRecord{Status: "failed", Message: "boom"}, true, services)
	keys := map[string]bool{}
	for _, a := range alerts {
		keys[a.Key] = true
	}
	for _, k := range []string{"db_down", "backup_stale", "restore_failed", "restore_pending", "jobs_failed", "compensation_failed"} {
		if !keys[k] {
			t.Fatalf("missing alert %q in %+v", k, alerts)
		}
	}
	ok := s.computeAlerts(map[string]string{"ops.backup_interval_hours": "24"}, map[string]int{}, map[string]int{}, true, 3600,
		restoreRecord{Status: "ok"}, false, map[string]any{"db": map[string]any{"ok": true}})
	if len(ok) != 0 {
		t.Fatalf("expected no alerts, got %+v", ok)
	}
}
