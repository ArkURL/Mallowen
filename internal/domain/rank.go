package domain

import (
	"fmt"
	"strconv"
)

// Ranks are fixed-width decimal strings, so lexicographic order is numeric
// order. A gap of RankStep leaves room to insert between siblings.
const (
	RankWidth = 15
	RankMax   = int64(1_000_000_000_000_000) // 10^15
	RankStep  = int64(1_000)
)

// ParseRank returns the numeric value of a rank. Empty is -1.
func ParseRank(s string) int64 {
	if s == "" {
		return -1
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return -1
	}
	return v
}

func formatRank(v int64) string {
	if v < 0 {
		v = 0
	}
	if v >= RankMax {
		v = RankMax - 1
	}
	return fmt.Sprintf("%0*d", RankWidth, v)
}

// RankBetween returns a rank strictly between a and b. Empty a means before
// the first sibling; empty b means after the last.
func RankBetween(a, b string) (string, bool) {
	lo, hi := ParseRank(a), ParseRank(b)
	switch {
	case a == "" && b == "":
		return formatRank(RankMax / 2), true
	case a == "":
		if hi <= 0 {
			return "", false
		}
		return formatRank(hi / 2), true
	case b == "":
		if lo+RankStep < RankMax {
			return formatRank(lo + RankStep), true
		}
		return formatRank((lo + RankMax) / 2), true
	default:
		if hi-lo <= 1 {
			return "", false
		}
		return formatRank((lo + hi) / 2), true
	}
}

// RankAfter returns a rank after r, or the middle rank when r is empty.
func RankAfter(r string) string {
	out, ok := RankBetween(r, "")
	if !ok {
		return formatRank(RankMax - 1)
	}
	return out
}
