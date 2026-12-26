package textseg

import "testing"

func TestTokensWithWords(t *testing.T) {
	toks := TokensWithWords("克恩便笺是内容系统", []string{"克恩便笺", "内容系统"})
	has := map[string]bool{}
	for _, tk := range toks {
		has[tk] = true
	}
	if !has["克恩便笺"] || !has["内容系统"] {
		t.Fatalf("custom dictionary words missing in %v", toks)
	}
	// Fallback bigrams are still generated for the remainder.
	if !has["内容"] && !has["容系"] {
		t.Fatalf("expected fallback CJK bigrams, got %v", toks)
	}
}

func TestTokensLatinAndPunctuation(t *testing.T) {
	toks := Tokens("Hello, Kernpad CMS! 2026")
	for _, want := range []string{"hello", "kernpad", "cms", "2026"} {
		found := false
		for _, tk := range toks {
			if tk == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing token %q in %v", want, toks)
		}
	}
}

func TestDictionarySize(t *testing.T) {
	if DictionarySize() < 10 {
		t.Fatalf("built-in dictionary unexpectedly small: %d", DictionarySize())
	}
}

func TestSegment(t *testing.T) {
	segs := Segment("今天天气很好", nil)
	if len(segs) == 0 {
		t.Fatal("expected segments")
	}
}
