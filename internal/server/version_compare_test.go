package server

import "testing"

func TestVersionAtLeast(t *testing.T) {
	cases := []struct {
		have, need string
		want       bool
	}{
		{"3.24.0", "3.0.0", true},
		{"3.24.0", ">=3.24.0", true},
		{"3.24.0", "3.24.1", false},
		{"3.9.0", "3.10.0", false},
		{"4.0.0", "3.99.99", true},
		{"3.24", "3.24.0", true},
		{"v3.24.0", "3.24.0", true},
		{"3.24.0-beta", "3.24.0", true},
		// 版本比较夹具，非项目版本：旧纪元 22.x 仅用于验证其排在重置后的 1.x 之前。
		{"22.6.0", "1.0.0", false},
		{"1.0.0", "22.6.0", true},
		{"1.0.1", "1.0.0", true},
	}
	for _, c := range cases {
		if got := versionAtLeast(c.have, c.need); got != c.want {
			t.Fatalf("versionAtLeast(%q,%q)=%v want %v", c.have, c.need, got, c.want)
		}
	}
}
