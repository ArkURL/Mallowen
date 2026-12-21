package app

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/arkurl/Mallowen/internal/domain"
)

// ViewMode is the list the main window shows.
type ViewMode string

const (
	ViewToday     ViewMode = "today"
	ViewUpcoming  ViewMode = "upcoming"
	ViewInbox     ViewMode = "inbox"
	ViewCompleted ViewMode = "completed"
	ViewProject   ViewMode = "project"
	ViewSearch    ViewMode = "search"
)

func (v ViewMode) Flat() bool {
	return v == ViewToday || v == ViewUpcoming || v == ViewCompleted || v == ViewSearch
}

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

// defaultDue returns the default due time (08:00 local) on t's day.
func defaultDue(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 8, 0, 0, 0, t.Location())
}

// defaultTodayDue returns the due time for a task added to Today: one hour
// from now, capped at the end of the day so it stays in Today and does not
// show as overdue right after creation.
func defaultTodayDue(now time.Time) time.Time {
	due := now.Add(time.Hour)
	if eod := endOfDay(now); due.After(eod) {
		return eod
	}
	return due
}

// projectArchived reports whether the project with id is archived.
func (a *App) projectArchived(id string) bool {
	for i := range a.Projects {
		if a.Projects[i].ID == id {
			return a.Projects[i].ArchivedAt != 0
		}
	}
	return false
}

// visible reports whether a todo belongs to the view, including completed
// todos only when the settings ask for them.
func (a *App) visible(t domain.Todo, now time.Time) bool {
	if t.DeletedAt != 0 {
		return false
	}
	if a.projectArchived(t.ProjectID) && !(a.View == ViewProject && a.SelectedProject == t.ProjectID) {
		return false
	}
	if t.Status != 0 && !a.Settings.ShowCompleted && a.View != ViewCompleted {
		return false
	}
	switch a.View {
	case ViewCompleted:
		return t.Status == 1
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

func (a *App) applySearch(ctx context.Context) error {
	results, err := a.store.SearchTodos(ctx, a.SearchQuery)
	if err != nil {
		return err
	}
	out := make([]domain.Todo, 0, len(results))
	for _, t := range results {
		if a.projectArchived(t.ProjectID) {
			continue
		}
		if t.Status != 0 && !a.Settings.ShowCompleted {
			continue
		}
		out = append(out, t)
	}
	a.Todos = out
	return nil
}

func (a *App) applyView() {
	now := time.Now()
	out := make([]domain.Todo, 0, len(a.AllTodos))
	for _, t := range a.AllTodos {
		if a.visible(t, now) {
			out = append(out, t)
		}
	}
	if a.View == ViewCompleted {
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].CompletedAt != out[j].CompletedAt {
				return out[i].CompletedAt > out[j].CompletedAt
			}
			return out[i].UpdatedAt > out[j].UpdatedAt
		})
		a.Todos = out
		return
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

// Search shows the todos that match query in a flat list. An empty query
// returns to the view the search started from.
func (a *App) Search(ctx context.Context, query string) error {
	q := strings.TrimSpace(query)
	if q == "" {
		a.SearchQuery = ""
		if a.View == ViewSearch {
			target := a.searchFrom
			if target == "" {
				target = ViewToday
			}
			return a.OpenView(ctx, target)
		}
		return nil
	}
	if a.View != ViewSearch {
		a.searchFrom = a.View
	}
	a.View = ViewSearch
	a.SearchQuery = q
	a.SelectedProject = a.inboxID()
	return a.Reload(ctx)
}

// SearchResults reports how many todos the query matched.
func (a *App) SearchResults() int { return len(a.Todos) }

// LeavingSearch reports whether the app is showing search results.
func (a *App) LeavingSearch() bool { return a.View == ViewSearch }

// OpenView switches the main list. Inbox chooses the project named Inbox, or
// the first project of an older database.
func (a *App) OpenView(ctx context.Context, view ViewMode) error {
	a.View = view
	a.SearchQuery = ""
	a.QuickDue = time.Time{}
	a.SelectedTodo = ""
	if view == ViewInbox || view == ViewToday || view == ViewUpcoming {
		a.SelectedProject = a.inboxID()
	}
	a.Status = ""
	return a.Reload(ctx)
}

func isInboxName(name string) bool {
	return name == "Inbox" || name == "收件箱"
}

func (a *App) inboxID() string {
	for _, p := range a.Projects {
		if isInboxName(p.Name) {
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
		if t.DeletedAt != 0 {
			continue
		}
		if a.projectArchived(t.ProjectID) {
			continue
		}
		if view == ViewCompleted {
			if t.Status == 1 {
				n++
			}
			continue
		}
		if t.Status != 0 {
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
