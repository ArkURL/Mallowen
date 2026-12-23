package settings

import "testing"

func TestDefaultsAndPartialLoad(t *testing.T) {
	d := Default()
	if d.Theme != "system" || d.Accent != "jade" || d.StartView != "today" {
		t.Fatalf("unexpected defaults: %+v", d)
	}
	if !d.Notifications || !d.ConfirmDelete || !d.ShowCounts || !d.ShowProjectColors || !d.ParseTitleDates || !d.AutoCheckUpdates {
		t.Fatalf("display defaults: %+v", d)
	}
	if !d.Sound || d.CompleteSound != "tink" {
		t.Fatalf("sound defaults: %+v", d)
	}
	s := Load("{\"theme\":\"dark\",\"show_counts\":false,\"reminder_lead_minutes\":60}")
	if s.Theme != "dark" || s.ShowCounts || s.ReminderLead != 60 {
		t.Fatalf("partial load: %+v", s)
	}
	if s.Accent != "jade" || s.StartView != "today" || !s.Notifications || s.CompleteSound != "tink" {
		t.Fatalf("defaults not filled: %+v", s)
	}
	custom := Load("{\"complete_sound\":\"glass\"}")
	if custom.CompleteSound != "glass" {
		t.Fatalf("complete sound not loaded: %+v", custom)
	}
	off := Load("{\"parse_title_dates\":false}")
	if off.ParseTitleDates {
		t.Fatalf("parse title dates not loaded: %+v", off)
	}
	noUpdates := Load("{\"auto_check_updates\":false}")
	if noUpdates.AutoCheckUpdates {
		t.Fatalf("auto check updates not loaded: %+v", noUpdates)
	}
	last := Load("{\"last_update_check\":12345}")
	if last.LastUpdateCheck != 12345 {
		t.Fatalf("last update check not loaded: %+v", last)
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
