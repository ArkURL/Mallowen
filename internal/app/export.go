package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/arkurl/Mallowen/internal/domain"
)

// ExportVersion is the schema version of the JSON export. Version 2 adds
// the picture bytes a comment's mallowen:// links refer to.
const ExportVersion = 2

type exportAttachment struct {
	domain.Attachment
	Data []byte `json:"data"`
}

type exportFile struct {
	Version     int                `json:"version"`
	ExportedAt  int64              `json:"exported_at"`
	Projects    []domain.Project   `json:"projects"`
	Todos       []domain.Todo      `json:"todos"`
	Comments    []domain.Comment   `json:"comments"`
	Reminders   []domain.Reminder  `json:"reminders"`
	Attachments []exportAttachment `json:"attachments"`
}

// ExportJSON returns every live project, todo, comment and reminder.
func (a *App) ExportJSON(ctx context.Context) ([]byte, error) {
	projects, err := a.store.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	todos, err := a.store.ListAllTodos(ctx)
	if err != nil {
		return nil, err
	}
	comments, err := a.store.ListAllComments(ctx)
	if err != nil {
		return nil, err
	}
	reminders, err := a.store.ListReminders(ctx)
	if err != nil {
		return nil, err
	}
	list, err := a.store.ListAttachments(ctx)
	if err != nil {
		return nil, err
	}
	attachments := make([]exportAttachment, 0, len(list))
	for _, meta := range list {
		if a.attachments == nil {
			return nil, fmt.Errorf("attachment %s has no blob store", meta.ID)
		}
		_, data, err := a.attachments.Get(ctx, meta.ID)
		if err != nil {
			return nil, fmt.Errorf("read attachment %s: %w", meta.ID, err)
		}
		attachments = append(attachments, exportAttachment{Attachment: meta, Data: data})
	}
	file := exportFile{
		Version:     ExportVersion,
		ExportedAt:  time.Now().UnixMicro(),
		Projects:    projects,
		Todos:       todos,
		Comments:    comments,
		Reminders:   reminders,
		Attachments: attachments,
	}
	return json.MarshalIndent(file, "", "  ")
}

// ExportMarkdown renders the projects as a nested Markdown outline with the
// comments under each todo.
func (a *App) ExportMarkdown(ctx context.Context) ([]byte, error) {
	projects, err := a.store.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	todos, err := a.store.ListAllTodos(ctx)
	if err != nil {
		return nil, err
	}
	comments, err := a.store.ListAllComments(ctx)
	if err != nil {
		return nil, err
	}

	byProject := map[string][]domain.Todo{}
	for _, t := range todos {
		byProject[t.ProjectID] = append(byProject[t.ProjectID], t)
	}
	commentsByTodo := map[string][]domain.Comment{}
	for _, c := range comments {
		commentsByTodo[c.TodoID] = append(commentsByTodo[c.TodoID], c)
	}

	var b strings.Builder
	b.WriteString("# Mallowen\n\n")
	b.WriteString("Exported " + time.Now().Format("2006-01-02 15:04") + "\n")
	for _, p := range projects {
		b.WriteString("\n## " + p.Name + "\n\n")
		writeTree(&b, byProject[p.ID], commentsByTodo, "", "")
	}
	return []byte(b.String()), nil
}

func writeTree(b *strings.Builder, todos []domain.Todo, comments map[string][]domain.Comment, parent, indent string) {
	for _, t := range todos {
		if t.ParentID != parent {
			continue
		}
		box := "[ ]"
		if t.Status == 1 {
			box = "[x]"
		} else if t.Status == 2 {
			box = "[-]"
		}
		line := indent + "- " + box + " " + t.Title
		for _, tag := range domain.SplitTags(t.Tags) {
			line += " #" + tag
		}
		if t.DueAt > 0 {
			line += " (due " + time.UnixMicro(t.DueAt).Format("2006-01-02 15:04") + ")"
		}
		b.WriteString(line + "\n")
		writeComments(b, comments[t.ID], indent+"  ")
		writeTree(b, todos, comments, t.ID, indent+"  ")
	}
}

func writeComments(b *strings.Builder, comments []domain.Comment, indent string) {
	for _, c := range comments {
		for _, line := range strings.Split(c.BodyMD, "\n") {
			if line == "" {
				b.WriteString(indent + ">\n")
				continue
			}
			b.WriteString(indent + "> " + line + "\n")
		}
	}
}

// Backup writes a consistent copy of the database to path.
func (a *App) Backup(ctx context.Context, path string) error {
	return a.store.BackupTo(ctx, path)
}

// DefaultExportName is the file name a dialog suggests for the format.
func DefaultExportName(format string, now time.Time) string {
	stamp := now.Format("20060102-1504")
	if format == "md" {
		return fmt.Sprintf("mallowen-%s.md", stamp)
	}
	return fmt.Sprintf("mallowen-%s.json", stamp)
}
