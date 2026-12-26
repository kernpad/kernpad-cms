package store

import "testing"

func TestNormalizeSegment(t *testing.T) {
	cases := map[string]string{
		"":       "all",
		"all":    "all",
		"member": "member",
		"free":   "free",
		"other":  "all",
	}
	for in, want := range cases {
		if got := normalizeSegment(in); got != want {
			t.Fatalf("normalizeSegment(%q) = %q, want %q", in, got, want)
		}
	}
}
