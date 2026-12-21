package app

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/arkurl/Mallowen/internal/domain"
)

// RenameProject changes a project's name. The Inbox keeps its name because
// the app finds it by it.
func (a *App) RenameProject(ctx context.Context, id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("project name is empty")
	}
	if isInboxName(name) {
		return errors.New("this name is reserved")
	}
	p := a.Project(id)
	if p == nil {
		return errors.New("unknown project")
	}
	if isInboxName(p.Name) {
		return errors.New("the Inbox cannot be renamed")
	}
	if err := a.store.UpdateProject(ctx, id, "name", name); err != nil {
		return err
	}
	a.Status = "status.project_renamed"
	return a.Reload(ctx)
}

// DeleteProject removes a project and moves its todos to the Inbox, so no
// work is lost.
func (a *App) DeleteProject(ctx context.Context, id string) error {
	p := a.Project(id)
	if p == nil {
		return errors.New("unknown project")
	}
	if isInboxName(p.Name) {
		return errors.New("the Inbox cannot be deleted")
	}
	inbox := a.inboxID()
	if inbox == "" || inbox == id {
		return errors.New("no Inbox to move tasks to")
	}
	if a.SelectedTodo != "" {
		for _, t := range a.AllTodos {
			if t.ID == a.SelectedTodo && t.ProjectID == id {
				a.SelectedTodo = ""
				break
			}
		}
	}
	s := a.Settings
	settingsChanged := false
	if s.DefaultProject == id {
		s.DefaultProject = ""
		settingsChanged = true
	}
	if _, ok := s.ProjectColors[id]; ok {
		colors := make(map[string]string, len(s.ProjectColors))
		for key, value := range s.ProjectColors {
			if key != id {
				colors[key] = value
			}
		}
		s.ProjectColors = colors
		settingsChanged = true
	}
	if settingsChanged {
		if err := a.store.SetMeta(ctx, "settings", s.JSON()); err != nil {
			return err
		}
		a.Settings = s
	}
	if err := a.store.DeleteProject(ctx, id, inbox); err != nil {
		return err
	}
	if a.View == ViewProject && a.SelectedProject == id {
		a.View = ViewInbox
		a.SelectedProject = inbox
	}
	a.Status = "status.project_deleted"
	return a.Reload(ctx)
}

// ArchiveProject hides a project from the active lists without deleting it.
func (a *App) ArchiveProject(ctx context.Context, id string) error {
	p := a.Project(id)
	if p == nil {
		return errors.New("unknown project")
	}
	if isInboxName(p.Name) {
		return errors.New("the Inbox cannot be archived")
	}
	if err := a.store.SetProjectArchived(ctx, id, time.Now().UnixMicro()); err != nil {
		return err
	}
	if a.View == ViewProject && a.SelectedProject == id {
		a.View = ViewInbox
		a.SelectedProject = a.inboxID()
		a.SelectedTodo = ""
	}
	a.Status = ""
	return a.Reload(ctx)
}

// UnarchiveProject puts an archived project back in the active lists.
func (a *App) UnarchiveProject(ctx context.Context, id string) error {
	if a.Project(id) == nil {
		return errors.New("unknown project")
	}
	if err := a.store.SetProjectArchived(ctx, id, 0); err != nil {
		return err
	}
	a.Status = ""
	return a.Reload(ctx)
}

// ArchivedProjects returns archived projects, most recently archived first.
func (a *App) ArchivedProjects() []domain.Project {
	out := make([]domain.Project, 0)
	for _, p := range a.Projects {
		if p.ArchivedAt != 0 {
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ArchivedAt > out[j].ArchivedAt })
	return out
}

// ProjectColor returns the color chosen for a project as "#rrggbb" or
// "#rrggbbaa", or "" when it uses the automatic color.
func (a *App) ProjectColor(id string) string {
	return a.Settings.ProjectColors[id]
}

// SetProjectColor stores the color chosen for a project. An empty color
// returns it to the automatic one.
func (a *App) SetProjectColor(ctx context.Context, id, color string) error {
	if a.Project(id) == nil {
		return errors.New("unknown project")
	}
	color = strings.ToLower(strings.TrimSpace(color))
	if color != "" && !isHexColor(color) {
		return errors.New("color is not #rrggbb or #rrggbbaa")
	}
	s := a.Settings
	colors := make(map[string]string, len(s.ProjectColors)+1)
	for key, value := range s.ProjectColors {
		colors[key] = value
	}
	if color == "" {
		delete(colors, id)
	} else {
		colors[id] = color
	}
	s.ProjectColors = colors
	if err := a.store.SetMeta(ctx, "settings", s.JSON()); err != nil {
		return err
	}
	a.Settings = s
	return nil
}

// ReorderProjects moves the rows of the visible project list before row to,
// as a list's Reorder reports a drop. The Inbox stays last and hidden.
func (a *App) ReorderProjects(ctx context.Context, rows []int, to int) error {
	visible := make([]domain.Project, 0, len(a.Projects))
	archived := make([]domain.Project, 0)
	var inbox *domain.Project
	for i := range a.Projects {
		p := a.Projects[i]
		if isInboxName(p.Name) {
			inbox = &p
			continue
		}
		if p.ArchivedAt != 0 {
			archived = append(archived, p)
			continue
		}
		visible = append(visible, p)
	}
	moved := make([]domain.Project, 0, len(rows))
	seen := make(map[int]bool, len(rows))
	for _, r := range rows {
		if r < 0 || r >= len(visible) || seen[r] {
			continue
		}
		seen[r] = true
		moved = append(moved, visible[r])
	}
	if len(moved) == 0 {
		return nil
	}
	rest := make([]domain.Project, 0, len(visible)-len(moved))
	for i, p := range visible {
		if !seen[i] {
			rest = append(rest, p)
		}
	}
	insert := to
	for r := range seen {
		if r < to {
			insert--
		}
	}
	if insert < 0 {
		insert = 0
	}
	if insert > len(rest) {
		insert = len(rest)
	}
	ordered := make([]domain.Project, 0, len(visible))
	ordered = append(ordered, rest[:insert]...)
	ordered = append(ordered, moved...)
	ordered = append(ordered, rest[insert:]...)

	ids := make([]string, 0, len(a.Projects))
	for _, p := range ordered {
		ids = append(ids, p.ID)
	}
	for _, p := range archived {
		ids = append(ids, p.ID)
	}
	if inbox != nil {
		ids = append(ids, inbox.ID)
	}
	if err := a.store.SetProjectRanks(ctx, ids); err != nil {
		return err
	}
	a.Status = "status.project_moved"
	return a.Reload(ctx)
}

// MoveProject swaps a project with its neighbor in the sidebar. The Inbox
// is hidden and kept last.
func (a *App) MoveProject(ctx context.Context, id string, delta int) error {
	if delta == 0 {
		return nil
	}
	visible := make([]domain.Project, 0, len(a.Projects))
	archived := make([]domain.Project, 0)
	var inbox *domain.Project
	for i := range a.Projects {
		p := a.Projects[i]
		if isInboxName(p.Name) {
			inbox = &p
			continue
		}
		if p.ArchivedAt != 0 {
			archived = append(archived, p)
			continue
		}
		visible = append(visible, p)
	}
	idx := -1
	for i := range visible {
		if visible[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return errors.New("unknown project")
	}
	target := idx + delta
	if target < 0 || target >= len(visible) {
		return nil
	}
	visible[idx], visible[target] = visible[target], visible[idx]
	order := make([]string, 0, len(a.Projects))
	for _, p := range visible {
		order = append(order, p.ID)
	}
	for _, p := range archived {
		order = append(order, p.ID)
	}
	if inbox != nil {
		order = append(order, inbox.ID)
	}
	if err := a.store.SetProjectRanks(ctx, order); err != nil {
		return err
	}
	a.Status = "status.project_moved"
	return a.Reload(ctx)
}
