package server

import "testing"

func TestSplitSegments(t *testing.T) {
	raw := "one\r\n\r\n## two\n\nthree\n\n\nfour"
	got := splitSegments(raw)
	want := []string{"one", "## two", "three", "four"}
	if len(got) != len(want) {
		t.Fatalf("len=%d want %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("segment %d = %q want %q", i, got[i], want[i])
		}
	}
}

func TestSplitSegmentsEmpty(t *testing.T) {
	if got := splitSegments("  \n\n \r\n"); len(got) != 0 {
		t.Fatalf("want empty, got %v", got)
	}
}
