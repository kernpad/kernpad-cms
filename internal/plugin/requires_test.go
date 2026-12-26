package plugin

import "testing"

func TestCheckRequires(t *testing.T) {
	m := &Manager{appVersion: "1.2.3"}
	cases := []struct {
		req string
		ok  bool
	}{
		{"", true},
		{"kernpad>=1.0.0", true},
		{"kernpad>=1.2.3", true},
		{"kernpad>1.2.3", false},
		{"kernpad<2.0.0", true},
		{"kernpad==9.9.9", false},
		{"kernpad>=1.0.0, kernpad<2.0.0", true},
		{"wat>=1", false},
	}
	for _, c := range cases {
		mf := Manifest{Requires: c.req}
		err := m.checkRequires(nil, mf)
		if (err == nil) != c.ok {
			t.Fatalf("requires %q: err=%v want ok=%v", c.req, err, c.ok)
		}
	}
}
