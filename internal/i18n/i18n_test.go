package i18n

import (
	"strings"
	"testing"
	"time"
)

func TestEveryChineseKeyHasEnglish(t *testing.T) {
	for key := range messages[ZH] {
		if _, ok := messages[EN][key]; !ok {
			t.Errorf("missing English message for %q", key)
		}
	}
	for key := range messages[EN] {
		if _, ok := messages[ZH][key]; !ok {
			t.Errorf("missing Chinese message for %q", key)
		}
	}
}

func TestFallbackAndDate(t *testing.T) {
	if got := T(ZH, "app.projects"); got != "项目" {
		t.Fatalf("got %q", got)
	}
	if got := T(ZH, "missing.key"); got != "missing.key" {
		t.Fatalf("got %q", got)
	}
	at := time.Date(2026, 1, 2, 15, 4, 0, 0, time.Local)
	if got := Date(ZH, at); !strings.Contains(got, "1月2日") {
		t.Fatalf("zh date = %q", got)
	}
	if got := Date(EN, at); !strings.Contains(got, "Jan 2") {
		t.Fatalf("en date = %q", got)
	}
}
