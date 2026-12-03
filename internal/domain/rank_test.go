package domain

import "testing"

func TestRankBetween(t *testing.T) {
	a := RankAfter("")
	b := RankAfter(a)
	if !(a < b) {
		t.Fatalf("expected %q < %q", a, b)
	}
	mid, ok := RankBetween(a, b)
	if !ok {
		t.Fatal("no room between fresh ranks")
	}
	if !(a < mid && mid < b) {
		t.Fatalf("expected %q < %q < %q", a, mid, b)
	}
	if _, ok := RankBetween("000000000000001", "000000000000002"); ok {
		t.Fatal("expected no room for adjacent ranks")
	}
}
