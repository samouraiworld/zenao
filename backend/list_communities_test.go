package main

import (
	"math"
	"testing"
)

func TestClampListCommunitiesLimit(t *testing.T) {
	cases := []struct {
		in   uint32
		want int
	}{
		{0, 20},
		{1, 1},
		{50, 50},
		{100, 100},
		{101, 100},
		{math.MaxUint32, 100},
	}

	for _, tc := range cases {
		if got := clampListCommunitiesLimit(tc.in); got != tc.want {
			t.Fatalf("clampListCommunitiesLimit(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}
