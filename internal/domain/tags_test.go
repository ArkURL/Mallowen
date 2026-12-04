package domain

import "testing"

func TestSplitTags(t *testing.T) {
	got := SplitTags(" 设计, #设计, #后端 ,, 阅读 , 会议, 规划, 其他, 多余")
	want := []string{"设计", "后端", "阅读", "会议"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if JoinTags(got) != "设计,后端,阅读,会议" {
		t.Fatalf("join = %q", JoinTags(got))
	}
}
