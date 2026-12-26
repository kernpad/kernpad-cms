package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"kernpad/internal/store"
)

// viewEvent is one buffered page view.
type viewEvent struct {
	target  string
	visitor string
	ref     string
}

// StatsRecorder batches page views so a busy page does not pay one write per
// request. The buffer is best-effort: if it is full the event is dropped.
type StatsRecorder struct {
	st   *store.Store
	ch   chan viewEvent
	once sync.Once
}

func newStatsRecorder(st *store.Store) *StatsRecorder {
	return &StatsRecorder{st: st, ch: make(chan viewEvent, 512)}
}

func (s *StatsRecorder) start() {
	s.once.Do(func() {
		go func() {
			batch := make([]viewEvent, 0, 64)
			tick := time.NewTicker(3 * time.Second)
			defer tick.Stop()
			flush := func() {
				if len(batch) == 0 {
					return
				}
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				for _, ev := range batch {
					_ = s.st.RecordView(ctx, ev.target, ev.visitor, ev.ref)
				}
				cancel()
				batch = batch[:0]
			}
			for {
				select {
				case ev := <-s.ch:
					batch = append(batch, ev)
					if len(batch) >= 64 {
						flush()
					}
				case <-tick.C:
					flush()
				}
			}
		}()
	})
}

// Record enqueues a view without blocking the request path.
func (s *StatsRecorder) Record(target, visitor, ref string) {
	if s == nil {
		return
	}
	s.start()
	select {
	case s.ch <- viewEvent{target: target, visitor: visitor, ref: ref}:
	default:
	}
}

// visitorID is a rotating, non-reversible identifier used only for daily
// unique counts. It never leaves the database.
func visitorID(r *http.Request) string {
	ip := clientIP(r)
	sum := sha256.Sum256([]byte(ip + "|" + r.UserAgent()))
	return hex.EncodeToString(sum[:8])
}

// referrerHost extracts a bare host name, ignoring same-site navigation.
func referrerHost(r *http.Request) string {
	ref := r.Referer()
	if ref == "" {
		return ""
	}
	u, err := url.Parse(ref)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return ""
	}
	if strings.EqualFold(host, r.Host) || strings.EqualFold(host, "127.0.0.1") || strings.EqualFold(host, "localhost") {
		return "本站"
	}
	return host
}

// recordPageView is called from public HTML handlers only.
func (s *Server) recordPageView(r *http.Request, target string) {
	if s.stats == nil {
		return
	}
	s.stats.Record(target, visitorID(r), referrerHost(r))
}
