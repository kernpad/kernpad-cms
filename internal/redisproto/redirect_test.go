package redisproto

import "testing"

func TestParseRedirect(t *testing.T) {
	addr, ask, ok := parseRedirect("MOVED 3999 127.0.0.1:7001")
	if !ok || ask || addr != "127.0.0.1:7001" {
		t.Fatalf("MOVED parse: addr=%q ask=%v ok=%v", addr, ask, ok)
	}
	addr, ask, ok = parseRedirect("ASK 1234 10.0.0.2:6379")
	if !ok || !ask || addr != "10.0.0.2:6379" {
		t.Fatalf("ASK parse: addr=%q ask=%v ok=%v", addr, ask, ok)
	}
	if _, _, ok := parseRedirect("ERR other"); ok {
		t.Fatal("ERR must not be parsed as redirect")
	}
}
