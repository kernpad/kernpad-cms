// Package logring keeps the most recent log lines in memory so the admin
// operations screen can display them without reading files.
package logring

import (
	"context"
	"log/slog"
	"strings"
	"sync"
)

// Ring is a slog.Handler that writes to a wrapped handler and keeps the last
// N formatted lines.
type Ring struct {
	next  slog.Handler
	mu    sync.RWMutex
	lines []string
	max   int
}

// New returns a ring handler wrapping next. max defaults to 400 when <= 0.
func New(next slog.Handler, max int) *Ring {
	if max <= 0 {
		max = 400
	}
	return &Ring{next: next, max: max}
}

func (h *Ring) Enabled(ctx context.Context, l slog.Level) bool { return h.next.Enabled(ctx, l) }

func (h *Ring) Handle(ctx context.Context, r slog.Record) error {
	var b strings.Builder
	b.WriteString(r.Time.Format("15:04:05"))
	b.WriteByte(' ')
	b.WriteString(r.Level.String())
	b.WriteByte(' ')
	b.WriteString(r.Message)
	r.Attrs(func(a slog.Attr) bool {
		b.WriteByte(' ')
		b.WriteString(a.Key)
		b.WriteByte('=')
		b.WriteString(a.Value.String())
		return true
	})
	line := b.String()
	h.mu.Lock()
	h.lines = append(h.lines, line)
	if len(h.lines) > h.max {
		h.lines = h.lines[len(h.lines)-h.max:]
	}
	h.mu.Unlock()
	return h.next.Handle(ctx, r)
}

// WithAttrs keeps the same ring; derived attributes are not retained because
// each line is already fully formatted at Handle time.
func (h *Ring) WithAttrs(attrs []slog.Attr) slog.Handler {
	h.next = h.next.WithAttrs(attrs)
	return h
}

func (h *Ring) WithGroup(name string) slog.Handler {
	h.next = h.next.WithGroup(name)
	return h
}

// Lines returns a copy of the buffered lines, oldest first.
func (h *Ring) Lines() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]string, len(h.lines))
	copy(out, h.lines)
	return out
}
