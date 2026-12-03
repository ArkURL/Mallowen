package app

import (
	"context"
	"sort"
	"time"

	"github.com/arkurl/Mallowen/internal/domain"
)

// ViewMode is the list the main window shows.
type ViewMode string

const (
	ViewToday    ViewMode = "today"
	ViewUpcoming ViewMode = "upcoming"
	ViewInbox    ViewMode = "inbox"
	ViewProject  ViewMode = "project"
)

func (v ViewMode) Flat() bool { return v == ViewToday || v == ViewUpcoming }

// endOfDay returns the last second of t's local day.
func endOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 23, 59, 59, 0, t.Location())
}

// startOfDay returns the first second of t's local day.
func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// visible reports whether a todo belongs to the view, including completed
// todos only when the settings ask for them.
func (a *App) visible(t domain.Todo, now time.Time) bool {
	if t.DeletedAt != 0 {
		return false
	}
	if t.Status != 0 && !a.Settings.ShowCompleted {
		return false
	}
	switch a.View {
	case ViewToday:
		if t.DueAt == 0 {
			return false
		}
		return !time.UnixMicro(t.DueAt).After(endOfDay(now))
	case ViewUpcoming:
		if t.DueAt == 0 {
			return false
		}
		due := time.UnixMicro(t.DueAt)
		return due.After(endOfDay(now)) && due.Before(endOfDay(now).AddDate(0, 0, 7))
	case ViewInbox:
		return t.ProjectID == a.SelectedProject
	case ViewProject:
		return t.ProjectID == a.SelectedProject
	default:
		return true
	}
}

func (a *App) applyView() {
	now := time.Now()
	out := make([]domain.Todo, 0, len(a.AllTodos))
	for _, t := range a.AllTodos {
		if a.visible(t, now) {
			out = append(out, t)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].DueAt != out[j].DueAt {
			if out[i].DueAt == 0 {
				return false
			}
			if out[j].DueAt == 0 {
				return true
			}
			return out[i].DueAt < out[j].DueAt
		}
		return out[i].Rank < out[j].Rank
	})
	a.Todos = out
}

// OpenView switches the main list. Inbox chooses the project named Inbox, or
// the first project of an older database.
func (a *App) OpenView(ctx context.Context, view ViewMode) error {
	a.View = view
	a.SelectedTodo = ""
	if view == ViewInbox || view == ViewToday || view == ViewUpcoming {
		a.SelectedProject = a.inboxID()
	}
	a.Status = ""
	return a.Reload(ctx)
}

func (a *App) inboxID() string {
	for _, p := range a.Projects {
		if p.Name == "Inbox" || p.Name == "收件箱" {
			return p.ID
		}
	}
	if len(a.Projects) > 0 {
		return a.Projects[0].ID
	}
	return ""
}

// Count returns the open todos a view would show, for the sidebar badges.
func (a *App) Count(view ViewMode) int {
	now := time.Now()
	n := 0
	for _, t := range a.AllTodos {
		if t.DeletedAt != 0 || t.Status != 0 {
			continue
		}
		switch view {
		case ViewToday:
			if t.DueAt > 0 && !time.UnixMicro(t.DueAt).After(endOfDay(now)) {
				n++
			}
		case ViewUpcoming:
			if t.DueAt > 0 {
				due := time.UnixMicro(t.DueAt)
				if due.After(endOfDay(now)) && due.Before(endOfDay(now).AddDate(0, 0, 7)) {
					n++
				}
			}
		case ViewInbox:
			if t.ProjectID == a.inboxID() {
				n++
			}
		}
	}
	return n
}

func (a *App) ProjectCount(id string) int {
	n := 0
	for _, t := range a.AllTodos {
		if t.ProjectID == id && t.Status == 0 && t.DeletedAt == 0 {
			n++
		}
	}
	return n
}
