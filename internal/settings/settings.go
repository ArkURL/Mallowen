package settings

import (
	"encoding/json"
	"strings"

	"github.com/arkurl/Mallowen/internal/shortcuts"
)

// Settings are the app's preferences, stored locally in the meta table.
type Settings struct {
	Theme             string            `json:"theme"`           // system, light, dark
	Palette           string            `json:"palette"`         // mallow, mist, sage, rose, graphite
	Accent            string            `json:"accent"`          // jade, indigo, amber, rose
	Density           string            `json:"density"`         // comfortable, compact
	StartView         string            `json:"start_view"`      // today, inbox, last
	DefaultProject    string            `json:"default_project"` // project id, empty for inbox
	DateFormat        string            `json:"date_format"`     // long, iso, us
	WeekStart         string            `json:"week_start"`      // monday, sunday
	TimeFormat        string            `json:"time_format"`     // 24, 12
	Notifications     bool              `json:"notifications"`
	ReminderLead      int               `json:"reminder_lead_minutes"`
	Sound             bool              `json:"sound"`
	CompleteSound     string            `json:"complete_sound"` // tink, pop, glass, ping, hero, submarine, funk, bottle
	ConfirmDelete     bool              `json:"confirm_delete"`
	ShowCompleted     bool              `json:"show_completed"`
	ShowCompletedView bool              `json:"show_completed_view"`
	ShowCounts        bool              `json:"show_counts"`
	ShowProjectColors bool              `json:"show_project_colors"`
	ParseTitleDates   bool              `json:"parse_title_dates"`
	AutoCheckUpdates  bool              `json:"auto_check_updates"`
	LastUpdateCheck   int64             `json:"last_update_check,omitempty"`
	CompleteBehavior  string            `json:"complete_behavior"` // archive, keep
	DefaultPriority   int               `json:"default_priority"`
	Shortcuts         map[string]string `json:"shortcuts"`
	TagOrder          []string          `json:"tag_order"`
	TagColors         map[string]string `json:"tag_colors"`     // tag name to #rrggbb or #rrggbbaa
	ProjectColors     map[string]string `json:"project_colors"` // project id to #rrggbb or #rrggbbaa
	SyncURL           string            `json:"sync_url"`       // self-hosted relay base URL
}

func Default() Settings {
	return Settings{
		Theme:             "system",
		Palette:           "mallow",
		Accent:            "jade",
		Density:           "comfortable",
		StartView:         "today",
		DateFormat:        "long",
		WeekStart:         "monday",
		TimeFormat:        "24",
		Notifications:     true,
		ReminderLead:      10,
		Sound:             true,
		CompleteSound:     "tink",
		ConfirmDelete:     true,
		ShowCompleted:     false,
		ShowCounts:        true,
		ShowProjectColors: true,
		ParseTitleDates:   true,
		AutoCheckUpdates:  true,
		CompleteBehavior:  "archive",
		DefaultPriority:   0,
		Shortcuts:         shortcuts.Defaults(),
		TagColors:         map[string]string{},
		ProjectColors:     map[string]string{},
	}
}

// Load decodes raw, filling fields a previous version did not store.
func Load(raw string) Settings {
	s := Default()
	if strings.TrimSpace(raw) == "" {
		return s
	}
	_ = json.Unmarshal([]byte(raw), &s)
	if s.Palette == "" {
		s.Palette = "mallow"
	}
	if s.CompleteSound == "" {
		s.CompleteSound = "tink"
	}
	if s.TagColors == nil {
		s.TagColors = map[string]string{}
	}
	if s.ProjectColors == nil {
		s.ProjectColors = map[string]string{}
	}
	defaults := shortcuts.Defaults()
	if s.Shortcuts == nil {
		s.Shortcuts = defaults
		return s
	}
	for action, binding := range defaults {
		if _, ok := s.Shortcuts[action]; !ok {
			s.Shortcuts[action] = binding
		}
	}
	return s
}

func (s Settings) JSON() string {
	b, _ := json.Marshal(s)
	return string(b)
}

// Dark reports whether the palette should be dark, with the desktop's
// appearance when the setting follows it.
func (s Settings) Dark(desktopDark bool) bool {
	switch s.Theme {
	case "dark":
		return true
	case "light":
		return false
	default:
		return desktopDark
	}
}

// Lead is the default reminder lead as a duration in minutes.
func (s Settings) Lead() int {
	if s.ReminderLead < 0 {
		return 0
	}
	return s.ReminderLead
}
