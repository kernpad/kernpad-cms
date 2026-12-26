package server

import (
	"testing"
	"time"
)

func TestBackoffRetryDelay(t *testing.T) {
	cases := []struct {
		attempt int
		want    time.Duration
	}{
		{0, time.Minute},
		{1, time.Minute},
		{2, 2 * time.Minute},
		{3, 4 * time.Minute},
		{5, 16 * time.Minute},
		{10, 6 * time.Hour},
		{40, 6 * time.Hour},
	}
	for _, tc := range cases {
		if got := backoffRetryDelay(tc.attempt); got != tc.want {
			t.Errorf("backoffRetryDelay(%d) = %v, want %v", tc.attempt, got, tc.want)
		}
	}
}
