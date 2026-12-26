// Package leader implements optional external leader election for Kernpad's
// periodic workers. Consul sessions and etcd v3 leases are supported over
// their HTTP JSON APIs, so no extra client dependency is required.
package leader

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Config selects and configures the external leader backend.
type Config struct {
	Backend    string // consul | etcd | "" (disabled)
	URL        string
	Token      string
	Key        string
	InstanceID string
	TTL        time.Duration
}

// Election holds the current lease for one backend.
type Election struct {
	cfg   Config
	http  *http.Client
	lease string
	held  bool
}

// New creates an Election and normalises defaults.
func New(cfg Config) *Election {
	cfg.Backend = strings.ToLower(strings.TrimSpace(cfg.Backend))
	cfg.URL = strings.TrimRight(strings.TrimSpace(cfg.URL), "/")
	if cfg.Key == "" {
		cfg.Key = "kernpad/leader"
	}
	if cfg.TTL < 5*time.Second {
		cfg.TTL = 15 * time.Second
	}
	if cfg.InstanceID == "" {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		cfg.InstanceID = "kernpad-" + hex.EncodeToString(b)
	}
	return &Election{cfg: cfg, http: &http.Client{Timeout: 8 * time.Second}}
}

// Ready reports whether the backend is configured enough to campaign.
func (e *Election) Ready() bool {
	return e != nil && e.cfg.URL != "" && (e.cfg.Backend == "consul" || e.cfg.Backend == "etcd")
}

// Acquire tries to become the leader. It returns (false, nil) when another
// instance currently holds the lease.
func (e *Election) Acquire(ctx context.Context) (bool, error) {
	if !e.Ready() {
		return false, errors.New("leader backend is not configured")
	}
	switch e.cfg.Backend {
	case "consul":
		return e.acquireConsul(ctx)
	case "etcd":
		return e.acquireEtcd(ctx)
	}
	return false, fmt.Errorf("unsupported leader backend %q", e.cfg.Backend)
}

// Renew extends the held lease.
func (e *Election) Renew(ctx context.Context) error {
	if !e.Ready() || !e.held || e.lease == "" {
		return errors.New("leader lease is not held")
	}
	switch e.cfg.Backend {
	case "consul":
		body, code, err := e.call(ctx, http.MethodPost, "/v1/session/renew/"+url.PathEscape(e.lease), nil)
		if err != nil {
			return err
		}
		if code != http.StatusOK {
			return fmt.Errorf("consul renew failed: HTTP %d %s", code, strings.TrimSpace(string(body)))
		}
		return nil
	case "etcd":
		payload, _ := json.Marshal(map[string]any{"ID": e.lease})
		body, code, err := e.call(ctx, http.MethodPost, "/v3/lease/keepalive", payload)
		if err != nil {
			return err
		}
		if code != http.StatusOK {
			return fmt.Errorf("etcd keepalive failed: HTTP %d %s", code, strings.TrimSpace(string(body)))
		}
		if !strings.Contains(string(body), `"TTL"`) {
			return fmt.Errorf("etcd keepalive rejected: %s", strings.TrimSpace(string(body)))
		}
		return nil
	}
	return nil
}

// Release gives up the lease (used on shutdown or failed renewal).
func (e *Election) Release(ctx context.Context) error {
	if e == nil || e.lease == "" {
		return nil
	}
	lease := e.lease
	e.lease = ""
	e.held = false
	switch e.cfg.Backend {
	case "consul":
		_, _, err := e.call(ctx, http.MethodDelete, "/v1/session/destroy/"+url.PathEscape(lease), nil)
		return err
	case "etcd":
		payload, _ := json.Marshal(map[string]any{"ID": lease})
		_, _, err := e.call(ctx, http.MethodPost, "/v3/lease/revoke", payload)
		return err
	}
	return nil
}

// Held reports whether this instance believes it holds the lease.
func (e *Election) Held() bool { return e != nil && e.held }

// InstanceID returns the stable identifier used in the external lease.
func (e *Election) InstanceID() string {
	if e == nil {
		return ""
	}
	return e.cfg.InstanceID
}

// TTL returns the configured lease duration.
func (e *Election) TTL() time.Duration {
	if e == nil || e.cfg.TTL < 5*time.Second {
		return 15 * time.Second
	}
	return e.cfg.TTL
}

func (e *Election) acquireConsul(ctx context.Context) (bool, error) {
	ttl := int(e.cfg.TTL / time.Second)
	if ttl < 5 {
		ttl = 5
	}
	create, _ := json.Marshal(map[string]any{
		"Name":      "kernpad-leader",
		"TTL":       fmt.Sprintf("%ds", ttl),
		"LockDelay": "0s",
		"Behavior":  "delete",
	})
	body, code, err := e.call(ctx, http.MethodPost, "/v1/session/create", create)
	if err != nil {
		return false, err
	}
	if code != http.StatusOK {
		return false, fmt.Errorf("consul session create failed: HTTP %d %s", code, strings.TrimSpace(string(body)))
	}
	var created struct {
		ID string `json:"ID"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.ID == "" {
		return false, fmt.Errorf("consul session create response invalid")
	}
	e.lease = created.ID
	path := "/v1/kv/" + strings.TrimLeft(e.cfg.Key, "/") + "?acquire=" + url.QueryEscape(created.ID)
	body, code, err = e.call(ctx, http.MethodPut, path, []byte(e.cfg.InstanceID))
	if err != nil {
		_ = e.Release(context.Background())
		return false, err
	}
	if code != http.StatusOK {
		_ = e.Release(context.Background())
		return false, fmt.Errorf("consul kv acquire failed: HTTP %d %s", code, strings.TrimSpace(string(body)))
	}
	if strings.TrimSpace(string(body)) != "true" {
		_ = e.Release(context.Background())
		return false, nil
	}
	e.held = true
	return true, nil
}

func (e *Election) acquireEtcd(ctx context.Context) (bool, error) {
	ttl := int(e.cfg.TTL / time.Second)
	if ttl < 5 {
		ttl = 5
	}
	grant, _ := json.Marshal(map[string]any{"TTL": ttl})
	body, code, err := e.call(ctx, http.MethodPost, "/v3/lease/grant", grant)
	if err != nil {
		return false, err
	}
	if code != http.StatusOK {
		return false, fmt.Errorf("etcd lease grant failed: HTTP %d %s", code, strings.TrimSpace(string(body)))
	}
	var granted struct {
		ID    json.Number `json:"ID"`
		Error string      `json:"error"`
	}
	if err := json.Unmarshal(body, &granted); err != nil || granted.Error != "" {
		return false, fmt.Errorf("etcd lease grant response invalid")
	}
	lease := string(granted.ID)
	if lease == "" {
		return false, fmt.Errorf("etcd lease grant returned empty id")
	}
	keyB := base64.StdEncoding.EncodeToString([]byte(e.cfg.Key))
	valB := base64.StdEncoding.EncodeToString([]byte(e.cfg.InstanceID))
	txn, _ := json.Marshal(map[string]any{
		"compare": []any{map[string]any{
			"result":  "EQUAL",
			"target":  "VERSION",
			"key":     keyB,
			"version": "0",
		}},
		"success": []any{map[string]any{"request_put": map[string]any{
			"key": keyB, "value": valB, "lease": lease,
		}}},
		"failure": []any{map[string]any{"request_range": map[string]any{"key": keyB}}},
	})
	body, code, err = e.call(ctx, http.MethodPost, "/v3/kv/txn", txn)
	if err != nil {
		e.lease = lease
		_ = e.Release(context.Background())
		return false, err
	}
	if code != http.StatusOK {
		e.lease = lease
		_ = e.Release(context.Background())
		return false, fmt.Errorf("etcd txn failed: HTTP %d %s", code, strings.TrimSpace(string(body)))
	}
	var res struct {
		Succeeded bool   `json:"succeeded"`
		Error     string `json:"error"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		e.lease = lease
		_ = e.Release(context.Background())
		return false, fmt.Errorf("etcd txn response invalid")
	}
	if !res.Succeeded || res.Error != "" {
		e.lease = lease
		_ = e.Release(context.Background())
		return false, nil
	}
	e.lease = lease
	e.held = true
	return true, nil
}

func (e *Election) call(ctx context.Context, method, path string, body []byte) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, method, e.cfg.URL+path, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if e.cfg.Token != "" {
		if e.cfg.Backend == "consul" {
			req.Header.Set("X-Consul-Token", e.cfg.Token)
		} else {
			req.Header.Set("Authorization", "Bearer "+e.cfg.Token)
		}
	}
	resp, err := e.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return out, resp.StatusCode, nil
}
