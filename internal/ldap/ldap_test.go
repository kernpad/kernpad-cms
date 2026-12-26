package ldap

import (
	"strings"
	"testing"
)

func TestEscapeFilter(t *testing.T) {
	got := escapeFilter(`a*b(c)\00z`)
	want := `a\2ab\28c\29\5c00z`
	if got != want {
		t.Fatalf("escapeFilter = %q, want %q", got, want)
	}
}

func TestEncodeFilterEquality(t *testing.T) {
	raw, err := encodeFilter(`(uid=alice)`)
	if err != nil {
		t.Fatalf("encodeFilter: %v", err)
	}
	if len(raw) < 4 || raw[0] != 0xa3 {
		t.Fatalf("unexpected filter encoding: % x", raw)
	}
	if !strings.Contains(string(raw), "alice") {
		t.Fatalf("encoded filter missing value: % x", raw)
	}
}
