package server

import "testing"

func TestMeiliSynonyms(t *testing.T) {
	raw := "kernpad, 克恩便笺,keren\n# ignored, only one\na,b,a\n"
	got := meiliSynonyms(raw)
	if len(got) != 5 {
		t.Fatalf("expected 5 synonyms keys, got %#v", got)
	}
	if _, ok := got["# ignored"]; ok {
		t.Fatalf("single-term line must be ignored: %#v", got)
	}
	a := got["a"]
	if len(a) != 1 || a[0] != "b" {
		t.Fatalf("unexpected expansion for a: %#v", a)
	}
	if len(got["kernpad"]) != 2 {
		t.Fatalf("unexpected expansion for kernpad: %#v", got["kernpad"])
	}
	if len(meiliSynonyms("")) != 0 {
		t.Fatal("empty input should produce no synonyms")
	}
}
