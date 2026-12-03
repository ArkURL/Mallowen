package settings

import "testing"

func TestDefaultsAndPartialLoad(t *testing.T) {
	d := Default()
	if d.Theme != "system" || d.Accent != "jade" || d.StartView != "today" {
		t.Fatalf("unexpected defaults: %+v", d)
	}
	if !d.Notifications || !d.ConfirmDelete || !d.ShowCounts || !d.ShowProjectColors {
		t.Fatalf("display defaults: %+v", d)
	}
	s := Load("{\"theme\":\"dark\",\"show_counts\":false,\"reminder_lead_minutes\":60}")
	if s.Theme != "dark" || s.ShowCounts || s.ReminderLead != 60 {
		t.Fatalf("partial load: %+v", s)
	}
	if s.Accent != "jade" || s.StartView != "today" || !s.Notifications {
		t.Fatalf("defaults not filled: %+v", s)
	}
}

func TestDarkAndLead(t *testing.T) {
	s := Default()
	if s.Dark(false) {
		t.Fatal("system followed a dark desktop in light mode")
	}
	s.Theme = "dark"
	if !s.Dark(false) {
		t.Fatal("explicit dark ignored")
	}
	s.ReminderLead = -5
	if s.Lead() != 0 {
		t.Fatalf("negative lead = %d", s.Lead())
	}
}
