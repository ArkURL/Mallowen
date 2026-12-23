package app

import (
	"context"
	"encoding/json"

	"github.com/arkurl/Mallowen/internal/domain"
)

// Activity is one human-readable entry of the local operation log.
type Activity struct {
	At        int64
	Kind      string
	Title     string
	Detail    string
	DetailAt  int64
	ProjectID string
}

// Activity kinds the view translates.
const (
	ActivityCreate        = "create"
	ActivityComplete      = "complete"
	ActivityReopen        = "reopen"
	ActivityCancel        = "cancel"
	ActivityRename        = "rename"
	ActivityDue           = "due"
	ActivityDelete        = "delete"
	ActivityComment       = "comment"
	ActivityCommentDelete = "comment_delete"
	ActivityReminder      = "reminder"
	ActivityReminderClear = "reminder_clear"
	ActivityProject       = "project"
	ActivityProjectDelete = "project_delete"
	ActivityAttachment    = "attachment"
	ActivityTag           = "tag"
)

// ActivityLog returns recent operations, newest first, collapsed so that the
// fields written together (status and completed_at, for example) show once.
func (a *App) ActivityLog(ctx context.Context, limit int) ([]Activity, error) {
	if limit <= 0 {
		limit = 100
	}
	ops, err := a.store.ListOps(ctx, limit*3)
	if err != nil {
		return nil, err
	}
	todos, err := a.store.ListAllTodos(ctx)
	if err != nil {
		return nil, err
	}
	projects, err := a.store.ListProjects(ctx)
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

	todoTitle := make(map[string]string, len(todos))
	todoProject := make(map[string]string, len(todos))
	for _, t := range todos {
		todoTitle[t.ID] = t.Title
		todoProject[t.ID] = t.ProjectID
	}
	projectName := make(map[string]string, len(projects))
	for _, p := range projects {
		projectName[p.ID] = p.Name
	}
	commentTodo := make(map[string]string, len(comments))
	for _, c := range comments {
		commentTodo[c.ID] = c.TodoID
	}
	reminderTodo := make(map[string]string, len(reminders))
	for _, r := range reminders {
		reminderTodo[r.ID] = r.TodoID
	}

	out := make([]Activity, 0, limit)
	var lastKey string
	var lastAt int64
	for _, op := range ops {
		act, ok := activityFor(op, todoTitle, todoProject, projectName, commentTodo, reminderTodo)
		if !ok {
			continue
		}
		key := act.Kind + ":" + op.EntityID
		if key == lastKey && lastAt-op.CreatedAt < 3_000_000 {
			continue
		}
		out = append(out, act)
		lastKey, lastAt = key, op.CreatedAt
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func activityFor(op domain.Op, todos, todoProjects, projects, comments, reminders map[string]string) (Activity, bool) {
	act := Activity{At: op.CreatedAt}
	switch op.Entity {
	case "todo":
		act.Title = todos[op.EntityID]
		act.ProjectID = todoProjects[op.EntityID]
		switch op.Field {
		case "created":
			act.Kind = ActivityCreate
		case "status":
			switch opInt(op.Value) {
			case 0:
				act.Kind = ActivityReopen
			case 1:
				act.Kind = ActivityComplete
			case 2:
				act.Kind = ActivityCancel
			default:
				return Activity{}, false
			}
		case "title":
			act.Kind = ActivityRename
			act.Detail = opString(op.Value)
		case "due_at":
			act.Kind = ActivityDue
			act.DetailAt = opInt(op.Value)
		case "tags":
			act.Kind = ActivityTag
		case "deleted_at":
			act.Kind = ActivityDelete
		default:
			return Activity{}, false
		}
	case "project":
		act.Title = projects[op.EntityID]
		act.ProjectID = op.EntityID
		switch op.Field {
		case "created":
			act.Kind = ActivityProject
		case "deleted_at":
			act.Kind = ActivityProjectDelete
		default:
			return Activity{}, false
		}
	case "comment":
		if op.Field == "pinned_at" {
			return Activity{}, false
		}
		act.Kind = ActivityComment
		if op.Field == "deleted_at" {
			act.Kind = ActivityCommentDelete
		}
		todoID := comments[op.EntityID]
		act.Title = todos[todoID]
		act.ProjectID = todoProjects[todoID]
	case "reminder":
		act.Kind = ActivityReminder
		if op.Field == "deleted_at" {
			act.Kind = ActivityReminderClear
		}
		todoID := reminders[op.EntityID]
		act.Title = todos[todoID]
		act.ProjectID = todoProjects[todoID]
	case "attachment":
		if op.Field != "created" {
			return Activity{}, false
		}
		act.Kind = ActivityAttachment
	default:
		return Activity{}, false
	}
	return act, true
}

func opString(v string) string {
	var s string
	if json.Unmarshal([]byte(v), &s) == nil {
		return s
	}
	return ""
}

func opInt(v string) int64 {
	var n int64
	if json.Unmarshal([]byte(v), &n) == nil {
		return n
	}
	return 0
}
