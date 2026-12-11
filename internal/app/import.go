package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/arkurl/Mallowen/internal/domain"
	"github.com/arkurl/Mallowen/internal/store/sqlite"
)

// dataSnapshot is the rows an import or a restored backup replaces.
type dataSnapshot struct {
	Projects    []domain.Project
	Todos       []domain.Todo
	Comments    []domain.Comment
	Reminders   []domain.Reminder
	Attachments []domain.Attachment
	Blobs       map[string][]byte
}

// ImportJSON replaces the live data with an exported JSON file. The current
// settings stay. It accepts version 1 exports too, whose pictures are not
// included.
func (a *App) ImportJSON(ctx context.Context, raw []byte) error {
	var file exportFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return fmt.Errorf("invalid export: %w", err)
	}
	if file.Version < 1 || file.Version > ExportVersion {
		return fmt.Errorf("unsupported export version %d", file.Version)
	}
	snap := dataSnapshot{
		Projects:    file.Projects,
		Todos:       file.Todos,
		Comments:    file.Comments,
		Reminders:   file.Reminders,
		Attachments: make([]domain.Attachment, 0, len(file.Attachments)),
		Blobs:       make(map[string][]byte, len(file.Attachments)),
	}
	for _, item := range file.Attachments {
		meta := item.Attachment
		sum := sha256.Sum256(item.Data)
		sha := hex.EncodeToString(sum[:])
		if meta.Sha256 != "" && meta.Sha256 != sha {
			return fmt.Errorf("attachment %s does not match its hash", meta.ID)
		}
		meta.Sha256 = sha
		if meta.Bytes == 0 {
			meta.Bytes = int64(len(item.Data))
		}
		snap.Attachments = append(snap.Attachments, meta)
		snap.Blobs[sha] = item.Data
	}
	if err := validateSnapshot(snap); err != nil {
		return err
	}
	return a.replaceSnapshot(ctx, snap)
}

// validateRows checks that every row refers to a row the snapshot also
// carries, without requiring attachment bytes, which a sync snapshot leaves
// on the relay.
func validateRows(snap dataSnapshot) error {
	projects := make(map[string]bool, len(snap.Projects))
	for _, p := range snap.Projects {
		if p.ID == "" {
			return fmt.Errorf("project id is empty")
		}
		if projects[p.ID] {
			return fmt.Errorf("duplicate project %s", p.ID)
		}
		projects[p.ID] = true
	}
	todos := make(map[string]bool, len(snap.Todos))
	for _, t := range snap.Todos {
		if t.ID == "" {
			return fmt.Errorf("todo id is empty")
		}
		if todos[t.ID] {
			return fmt.Errorf("duplicate todo %s", t.ID)
		}
		if !projects[t.ProjectID] {
			return fmt.Errorf("todo %s refers to an unknown project", t.ID)
		}
		todos[t.ID] = true
	}
	for _, t := range snap.Todos {
		if t.ParentID != "" && !todos[t.ParentID] {
			return fmt.Errorf("todo %s refers to an unknown parent", t.ID)
		}
	}
	comments := make(map[string]bool, len(snap.Comments))
	for _, c := range snap.Comments {
		if c.ID == "" || comments[c.ID] {
			return fmt.Errorf("invalid comment %s", c.ID)
		}
		if !todos[c.TodoID] {
			return fmt.Errorf("comment %s refers to an unknown todo", c.ID)
		}
		comments[c.ID] = true
	}
	reminders := make(map[string]bool, len(snap.Reminders))
	for _, r := range snap.Reminders {
		if r.ID == "" || reminders[r.ID] {
			return fmt.Errorf("invalid reminder %s", r.ID)
		}
		if !todos[r.TodoID] {
			return fmt.Errorf("reminder %s refers to an unknown todo", r.ID)
		}
		reminders[r.ID] = true
	}
	attachments := make(map[string]bool, len(snap.Attachments))
	for _, a := range snap.Attachments {
		if a.ID == "" || attachments[a.ID] {
			return fmt.Errorf("invalid attachment %s", a.ID)
		}
		if a.Sha256 == "" {
			return fmt.Errorf("attachment %s has no hash", a.ID)
		}
		attachments[a.ID] = true
	}
	return nil
}

// validateSnapshot checks the rows and that an imported file carries the
// bytes of every attachment it names.
func validateSnapshot(snap dataSnapshot) error {
	if err := validateRows(snap); err != nil {
		return err
	}
	for _, a := range snap.Attachments {
		if _, ok := snap.Blobs[a.Sha256]; !ok {
			return fmt.Errorf("attachment %s has no data", a.ID)
		}
	}
	return nil
}

func (a *App) replaceSnapshot(ctx context.Context, snap dataSnapshot) error {
	if len(snap.Attachments) > 0 && a.attachments == nil {
		return fmt.Errorf("attachments are not available")
	}
	for sha, data := range snap.Blobs {
		if err := a.attachments.PutBlob(sha, data); err != nil {
			return err
		}
	}
	if err := a.store.ReplaceAll(ctx, snap.Projects, snap.Todos, snap.Comments, snap.Reminders, snap.Attachments); err != nil {
		return err
	}
	a.SelectedTodo = ""
	a.SelectedProject = ""
	if err := a.EnsureInbox(ctx); err != nil {
		return err
	}
	if err := a.Reload(ctx); err != nil {
		return err
	}
	if err := a.cleanSettings(ctx); err != nil {
		return err
	}
	a.Status = "status.imported"
	return nil
}

// cleanSettings drops preferences that point at rows the imported data no
// longer has, so stale tag groups or project colors do not follow a restore.
func (a *App) cleanSettings(ctx context.Context) error {
	tags := make(map[string]bool)
	for _, t := range a.AllTodos {
		for _, tag := range domain.SplitTags(t.Tags) {
			tags[tag] = true
		}
	}
	projects := make(map[string]bool, len(a.Projects))
	for _, p := range a.Projects {
		projects[p.ID] = true
	}
	s := a.Settings
	changed := false
	if s.DefaultProject != "" && !projects[s.DefaultProject] {
		s.DefaultProject = ""
		changed = true
	}
	order := make([]string, 0, len(s.TagOrder))
	for _, tag := range s.TagOrder {
		if tags[tag] {
			order = append(order, tag)
		} else {
			changed = true
		}
	}
	if len(order) != len(s.TagOrder) {
		s.TagOrder = order
	}
	colors := make(map[string]string, len(s.TagColors))
	for tag, color := range s.TagColors {
		if tags[tag] {
			colors[tag] = color
		} else {
			changed = true
		}
	}
	if len(colors) != len(s.TagColors) {
		s.TagColors = colors
	}
	projectColors := make(map[string]string, len(s.ProjectColors))
	for id, color := range s.ProjectColors {
		if projects[id] {
			projectColors[id] = color
		} else {
			changed = true
		}
	}
	if len(projectColors) != len(s.ProjectColors) {
		s.ProjectColors = projectColors
	}
	if !changed {
		return nil
	}
	a.Settings = s
	return a.store.SetMeta(ctx, "settings", s.JSON())
}

func loadSnapshot(ctx context.Context, st *sqlite.Store) (dataSnapshot, error) {
	projects, err := st.ListProjects(ctx)
	if err != nil {
		return dataSnapshot{}, err
	}
	todos, err := st.ListAllTodos(ctx)
	if err != nil {
		return dataSnapshot{}, err
	}
	comments, err := st.ListAllComments(ctx)
	if err != nil {
		return dataSnapshot{}, err
	}
	reminders, err := st.ListReminders(ctx)
	if err != nil {
		return dataSnapshot{}, err
	}
	attachments, err := st.ListAttachments(ctx)
	if err != nil {
		return dataSnapshot{}, err
	}
	return dataSnapshot{
		Projects: projects, Todos: todos, Comments: comments,
		Reminders: reminders, Attachments: attachments,
		Blobs: make(map[string][]byte),
	}, nil
}
