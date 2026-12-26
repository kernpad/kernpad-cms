package render

import "testing"

func TestBeianPoliceLinkAutoMatch(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"京公网安备 11000000000000号", beianPoliceQueryURL + "11000000000000"},
		{"京公网安备11010502012345号", beianPoliceQueryURL + "11010502012345"},
		{"京公网安备 2026 11010502012345号", beianPoliceQueryURL + "11010502012345"},
		{"京公网安备号", beianPoliceHomeURL},
		{"", beianPoliceHomeURL},
	}
	for _, tc := range cases {
		if got := beianPoliceLink(tc.in); got != tc.want {
			t.Errorf("beianPoliceLink(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestBeianICPLinkIsOfficial(t *testing.T) {
	if got := beianICPLink("京ICP备2026000000号"); got != beianICPQueryURL {
		t.Fatalf("beianICPLink() = %q, want %q", got, beianICPQueryURL)
	}
}

func TestNormalizeBeianIcon(t *testing.T) {
	if got := normalizeBeianIcon("media/a.png"); got != "/media/a.png" {
		t.Fatalf("relative icon = %q", got)
	}
	if got := normalizeBeianIcon("https://cdn.example.com/a.svg"); got != "https://cdn.example.com/a.svg" {
		t.Fatalf("absolute icon = %q", got)
	}
	if got := normalizeBeianIcon("  "); got != "" {
		t.Fatalf("empty icon = %q", got)
	}
	if got := beianIconOrDefault("", beianDefaultICPIcon); got != beianDefaultICPIcon {
		t.Fatalf("default icon = %q", got)
	}
	if got := beianIconOrDefault("media/custom.png", beianDefaultICPIcon); got != "/media/custom.png" {
		t.Fatalf("custom icon = %q", got)
	}
	if got := beianIconOrDefault("", beianDefaultPoliceIcon); got != beianDefaultPoliceIcon {
		t.Fatalf("default police icon = %q", got)
	}
}
