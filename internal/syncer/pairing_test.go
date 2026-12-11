package syncer

import "testing"

func TestSASIsStableAndOrderIndependent(t *testing.T) {
	a := SAS("abcd2345", "initiator", "claimer")
	b := SAS(" ABCD2345 ", "claimer", "initiator")
	if a != b {
		t.Fatalf("SAS differs with key order: %q %q", a, b)
	}
	if len(a) != 6 {
		t.Fatalf("SAS = %q", a)
	}
	if other := SAS("abcd2345", "initiator", "other"); other == a {
		t.Fatal("a different key kept the same SAS")
	}
}
