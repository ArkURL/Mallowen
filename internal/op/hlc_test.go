package op

import "testing"

func TestCompare(t *testing.T) {
	a := "1000.0.abc"
	b := "1000.1.abc"
	c := "999.9.zzz"
	if Compare(a, b) >= 0 {
		t.Fatal("same wall, lower counter must sort first")
	}
	if Compare(b, c) <= 0 {
		t.Fatal("later wall must sort last")
	}
	if Compare(a, a) != 0 {
		t.Fatal("equal clocks must compare equal")
	}
	if Compare("1000.1.aaa", "1000.1.bbb") >= 0 {
		t.Fatal("device id breaks ties")
	}
}
