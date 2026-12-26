package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestNotifyDRFailoverWebhookTransitions(t *testing.T) {
	var mu sync.Mutex
	var events []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode: %v", err)
		}
		mu.Lock()
		events = append(events, body["event"].(string))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	s := &Server{}
	st := map[string]string{"dr.failover_webhook": ts.URL}
	ctx := context.Background()
	s.notifyDRFailoverWebhook(ctx, st, drRun{ID: "r1", Status: "fail", Message: "目标不可达"}, "ok")  // first failure -> failover
	s.notifyDRFailoverWebhook(ctx, st, drRun{ID: "r2", Status: "fail", Message: "仍然失败"}, "fail") // repeated failure -> silent
	s.notifyDRFailoverWebhook(ctx, st, drRun{ID: "r3", Status: "ok"}, "fail")                    // recovery -> recovered
	s.notifyDRFailoverWebhook(ctx, st, drRun{ID: "r4", Status: "ok"}, "ok")                      // steady ok -> silent

	mu.Lock()
	defer mu.Unlock()
	if len(events) != 2 || events[0] != "failover" || events[1] != "recovered" {
		t.Fatalf("webhook events = %#v, want [failover recovered]", events)
	}
}
