package server

import "testing"

func TestLineDiffAddDelSame(t *testing.T) {
	lines, added, removed := lineDiff("a\nb\nc", "a\nB\nc\nd")
	if added != 2 || removed != 1 {
		t.Fatalf("added=%d removed=%d", added, removed)
	}
	got := ""
	for _, l := range lines {
		got += l.Type + ":" + l.Text + "|"
	}
	if got != "same:a|del:b|add:B|same:c|add:d|" {
		t.Fatalf("unexpected diff: %s", got)
	}
}
