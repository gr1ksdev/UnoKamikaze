package ranking

import (
	"github.com/gr1ksdev/UnoKamikaze/internal/groups"
	"testing"
)

func TestScores(t *testing.T) {
	for _, n := range []int{2, 3, 8, 20} {
		previous := Units(501)
		for position := 1; position <= n; position++ {
			u, err := Score(groups.Updated, n, position)
			if err != nil {
				t.Fatal(err)
			}
			if position == 1 && u != 500 || position == n && u != 0 || u > previous {
				t.Fatalf("N=%d p=%d score=%d", n, position, u)
			}
			previous = u
			legacy, _ := Score(groups.Legacy, n, position)
			expected := Units(100)
			if position == n {
				expected = 0
			}
			if legacy != expected {
				t.Fatal("legacy bonus changed")
			}
		}
	}
	for i, want := range []Units{500, 429, 357, 286, 214, 143, 71, 0} {
		got, _ := Score(groups.Updated, 8, i+1)
		if got != want {
			t.Fatalf("8/%d: %d", i+1, got)
		}
	}
	for i, want := range []Units{500, 250, 0} {
		got, _ := Score(groups.Updated, 3, i+1)
		if got != want {
			t.Fatalf("3/%d: %d", i+1, got)
		}
	}
	// 500/16=31.25 units rounds to 31; 500/8=62.5 must round up to 63,
	// independently of binary float.
	if u, _ := Score(groups.Updated, 17, 16); u != 31 {
		t.Fatal("rounding", u)
	}
	if u, _ := Score(groups.Updated, 9, 8); u != 63 {
		t.Fatal("half-up rounding", u)
	}
	// A sole remaining player receives the top award.
	if u, err := Score(groups.Updated, 1, 1); err != nil || u != 500 {
		t.Fatal("N=1 updated award", u, err)
	}
	if u, err := Score(groups.Legacy, 1, 1); err != nil || u != 100 {
		t.Fatal("N=1 legacy award", u, err)
	}
	if _, err := Score(groups.Updated, 1, 2); err == nil {
		t.Fatal("N=1 accepted an out-of-range position")
	}
	if _, err := Score(groups.Updated, 0, 1); err == nil {
		t.Fatal("N=0 accepted")
	}
	if got := FormatPoints(857); got != "8,6" {
		t.Fatal(got)
	}
}

// Base 5 (Gabriel, 2026-12-29): 10 players ladder 5,00 down to 0, and a
// historical V1 result still validates under base 10 while V2 uses base 5,
// so the migration conversion can never be applied twice by re-preparing.
func TestBaseFiveAndPolicyVersions(t *testing.T) {
	for i, want := range []Units{500, 444, 389, 333, 278, 222, 167, 111, 56, 0} {
		got, _ := Score(groups.Updated, 10, i+1)
		if got != want {
			t.Fatalf("10/%d: %d want %d", i+1, got, want)
		}
	}
	if got, _ := scoreForPolicy(PlacementPolicyV1, groups.Updated, 10, 1); got != 1000 {
		t.Fatal("v1 base changed", got)
	}
	if got, _ := scoreForPolicy(PlacementPolicyV2, groups.Updated, 10, 1); got != 500 {
		t.Fatal("v2 base wrong", got)
	}
}
