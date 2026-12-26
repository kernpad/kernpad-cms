package server

import (
	"net"
	"testing"
)

func TestPrivateIPRanges(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1":            true,
		"10.1.2.3":             true,
		"172.16.4.5":           true,
		"192.168.1.9":          true,
		"169.254.1.1":          true,
		"::1":                  true,
		"fd00::1":              true,
		"8.8.8.8":              false,
		"1.1.1.1":              false,
		"2001:4860:4860::8888": false,
	}
	for raw, want := range cases {
		ip := net.ParseIP(raw)
		if ip == nil {
			t.Fatalf("bad test ip %q", raw)
		}
		if got := privateIP(ip); got != want {
			t.Errorf("privateIP(%s)=%v want %v", raw, got, want)
		}
	}
}
