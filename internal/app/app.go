package app

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/arkurl/Mallowen/internal/attachments"
	"github.com/arkurl/Mallowen/internal/domain"
	"github.com/arkurl/Mallowen/internal/i18n"
	"github.com/arkurl/Mallowen/internal/reminders"
	"github.com/arkurl/Mallowen/internal/settings"
	"github.com/arkurl/Mallowen/internal/store/sqlite"
)

// App owns the data the window shows. It is the only writer to the store.
type App struct {
	store       *sqlite.Store
	reminderSvc *reminders.Service
	attachments *attachments.Service

	Projects  []domain.Project
	Todos     []domain.Todo
	Comments  []domain.Comment
	Reminders []domain.Reminder
	AllTodos  []domain.Todo
	Conflicts []domain.Conflict
	Language  i18n.Lang
	Settings  settings.Settings
	View      ViewMode
	QuickDue  time.Time

	SearchQuery string
	searchFrom  ViewMode

	SelectedProject string
	SelectedTodo    string
	Status          string

	// SyncLast is the last successful sync in Unix microseconds, or 0.
	SyncLast int64

	blobMu    sync.Mutex
	blobKnown map[string]bool
}

// SetAttachments gives the app the blob store its JSON export and backup
// include. The window creates it after the app, as paste needs it later.
func (a *App) SetAttachments(s *attachments.Service) { a.attachments = s }

func New(ctx context.Context, store *sqlite.Store, reminderSvc *reminders.Service) (*App, error) {
	lang, _ := store.GetMeta(ctx, "language")
	rawSettings, _ := store.GetMeta(ctx, "settings")
	s := settings.Load(rawSettings)
	rawSync, _ := store.GetMeta(ctx, "sync_last")
	lastSync, _ := strconv.ParseInt(rawSync, 10, 64)
	a := &App{store: store, reminderSvc: reminderSvc, Language: i18n.Normalize(lang), Settings: s, SyncLast: lastSync}
	switch s.StartView {
	case "inbox":
		a.View = ViewInbox
	case "last":
		a.View = ViewProject
	default:
		a.View = ViewToday
	}
	if err := a.EnsureInbox(ctx); err != nil {
		return nil, err
	}
	if err := a.Reload(ctx); err != nil {
		return nil, err
	}
	if err := a.MergeInboxes(ctx); err != nil {
		return nil, err
	}
	return a, nil
}

// MergeInboxes folds the extra Inbox projects that devices created before
// pairing into the oldest one. Every device picks the same winner, so their
// edits converge after the moves and the deletion sync.
func (a *App) MergeInboxes(ctx context.Context) error {
	inboxes := make([]domain.Project, 0, 2)
	for _, p := range a.Projects {
		if isInboxName(p.Name) {
			inboxes = append(inboxes, p)
		}
	}
	if len(inboxes) < 2 {
		return nil
	}
	sort.Slice(inboxes, func(i, j int) bool {
		if inboxes[i].CreatedAt != inboxes[j].CreatedAt {
			return inboxes[i].CreatedAt < inboxes[j].CreatedAt
		}
		return inboxes[i].ID < inboxes[j].ID
	})
	winner := inboxes[0]
	s := a.Settings
	settingsChanged := false
	for _, p := range inboxes[1:] {
		if err := a.store.DeleteProject(ctx, p.ID, winner.ID); err != nil {
			return err
		}
		if s.DefaultProject == p.ID {
			s.DefaultProject = ""
			settingsChanged = true
		}
		if _, ok := s.ProjectColors[p.ID]; ok {
			delete(s.ProjectColors, p.ID)
			settingsChanged = true
		}
		if a.SelectedProject == p.ID {
			a.SelectedProject = winner.ID
		}
	}
	if settingsChanged {
		if err := a.store.SetMeta(ctx, "settings", s.JSON()); err != nil {
			return err
		}
		a.Settings = s
	}
	return a.Reload(ctx)
}

// EnsureInbox makes sure the app always has a project to put todos in.
func (a *App) EnsureInbox(ctx context.Context) error {
	projects, err := a.store.ListProjects(ctx)
	if err != nil {
		return err
	}
	if len(projects) > 0 {
		return nil
	}
	_, err = a.store.CreateProject(ctx, "Inbox")
	return err
}

// SetLanguage remembers the language and reports it to the UI.
func (a *App) SetLanguage(ctx context.Context, lang i18n.Lang) error {
	if err := a.store.SetMeta(ctx, "language", string(lang)); err != nil {
		return err
	}
	a.Language = lang
	return nil
}

func (a *App) Reload(ctx context.Context) error {
	projects, err := a.store.ListProjects(ctx)
	if err != nil {
		return err
	}
	a.Projects = projects
	if len(projects) > 0 {
		found := false
		for _, p := range projects {
			if p.ID == a.SelectedProject {
				found = true
				break
			}
		}
		if !found {
			a.SelectedProject = projects[0].ID
		}
	} else {
		a.SelectedProject = ""
	}

	if a.View == ViewInbox {
		a.SelectedProject = a.inboxID()
	}
	a.AllTodos, err = a.store.ListAllTodos(ctx)
	if err != nil {
		return err
	}
	a.Comments = nil
	a.Reminders = nil
	if a.View == ViewSearch && a.SearchQuery != "" {
		if err := a.applySearch(ctx); err != nil {
			return err
		}
	} else {
		a.applyView()
	}
	if a.SelectedTodo != "" {
		comments, err := a.store.ListComments(ctx, a.SelectedTodo)
		if err != nil {
			return err
		}
		a.Comments = comments
	}
	reminders, err := a.store.ListReminders(ctx)
	if err != nil {
		return err
	}
	a.Reminders = reminders
	conflicts, err := a.store.ListConflicts(ctx)
	if err != nil {
		return err
	}
	a.Conflicts = conflicts
	a.syncReminders(ctx)
	return nil
}

// DismissConflict hides a field conflict from the UI.
func (a *App) DismissConflict(ctx context.Context, id string) error {
	if err := a.store.DismissConflict(ctx, id); err != nil {
		return err
	}
	kept := a.Conflicts[:0]
	for _, c := range a.Conflicts {
		if c.ID != id {
			kept = append(kept, c)
		}
	}
	a.Conflicts = kept
	return nil
}

func (a *App) syncReminders(ctx context.Context) {
	if a.reminderSvc == nil {
		return
	}
	if !a.Settings.Notifications {
		_ = a.reminderSvc.Sync(ctx, nil)
		return
	}
	byID := make(map[string]domain.Todo, len(a.AllTodos))
	for _, t := range a.AllTodos {
		byID[t.ID] = t
	}
	now := time.Now()
	items := make([]reminders.Item, 0, len(a.Reminders))
	for _, r := range a.Reminders {
		if !r.Enabled || r.FireAt <= 0 {
			continue
		}
		t, ok := byID[r.TodoID]
		if !ok || t.Status != 0 {
			continue
		}
		at := time.UnixMicro(r.FireAt)
		if !at.After(now) {
			continue
		}
		items = append(items, reminders.Item{
			ID: r.ID, TodoID: r.TodoID, Title: "Mallowen", Body: t.Title, At: at,
		})
	}
	if err := a.reminderSvc.Sync(ctx, items); err != nil {
		a.Status = "app.reminder_error"
	}
}

func (a *App) SetReminder(ctx context.Context, todoID string, at time.Time) error {
	if a.reminderSvc != nil {
		if err := a.reminderSvc.EnsureAuthorized(ctx); err != nil {
			return err
		}
	}
	if _, err := a.store.SetReminder(ctx, todoID, at.UnixMicro(), time.Local.String(), "local"); err != nil {
		return err
	}
	a.Status = "status.reminder_set"
	return a.Reload(ctx)
}

func (a *App) TestReminder(ctx context.Context, todoID string) error {
	if a.reminderSvc == nil {
		return errors.New("reminders are unavailable")
	}
	if err := a.reminderSvc.EnsureAuthorized(ctx); err != nil {
		return err
	}
	t, err := a.store.GetTodo(ctx, todoID)
	if err != nil {
		return err
	}
	return a.reminderSvc.ScheduleOnce(ctx, "test-"+todoID, time.Now().Add(5*time.Second), "Mallowen", t.Title, todoID)
}

func (a *App) ClearReminder(ctx context.Context, todoID string) error {
	if err := a.store.DeleteReminderForTodo(ctx, todoID); err != nil {
		return err
	}
	a.Status = "status.reminder_cleared"
	return a.Reload(ctx)
}

func (a *App) ReminderFor(todoID string) *domain.Reminder {
	for i := range a.Reminders {
		if a.Reminders[i].TodoID == todoID {
			return &a.Reminders[i]
		}
	}
	return nil
}

func (a *App) OpenTodo(ctx context.Context, todoID string) error {
	t, err := a.store.GetTodo(ctx, todoID)
	if err != nil {
		return err
	}
	a.View = ViewProject
	a.SelectedProject = t.ProjectID
	a.SelectedTodo = t.ID
	return a.Reload(ctx)
}

func (a *App) PendingNotification(ctx context.Context) (string, error) {
	if a.reminderSvc == nil {
		return "", nil
	}
	return a.reminderSvc.Pending(ctx)
}

func (a *App) SelectProject(ctx context.Context, id string) error {
	a.View = ViewProject
	a.QuickDue = time.Time{}
	a.SelectedProject = id
	a.SelectedTodo = ""
	a.Status = ""
	return a.Reload(ctx)
}

// ClearSelection closes the detail panel.
func (a *App) ClearSelection(ctx context.Context) error {
	a.SelectedTodo = ""
	return a.Reload(ctx)
}

func (a *App) SelectTodo(ctx context.Context, id string) error {
	a.SelectedTodo = id
	a.Status = ""
	return a.Reload(ctx)
}

func (a *App) AddProject(ctx context.Context, name string) error {
	name = strings.TrimSpace(name)
	if isInboxName(name) {
		return errors.New("this name is reserved")
	}
	p, err := a.store.CreateProject(ctx, name)
	if err != nil {
		return err
	}
	a.View = ViewProject
	a.SelectedProject = p.ID
	a.SelectedTodo = ""
	a.Status = "status.project_created"
	return a.Reload(ctx)
}

// MoveToProject moves a todo and its subtasks into another project. Moving
// a task out of the Inbox is how a capture gets organized.
func (a *App) MoveToProject(ctx context.Context, todoID, projectID string) error {
	if todoID == "" || projectID == "" {
		return errors.New("missing todo or project")
	}
	if a.Project(projectID) == nil {
		return errors.New("unknown project")
	}
	if err := a.store.MoveTodoToProject(ctx, todoID, projectID); err != nil {
		return err
	}
	if a.SelectedTodo == todoID && (a.View == ViewInbox || a.View == ViewProject) && projectID != a.SelectedProject {
		a.SelectedTodo = ""
	}
	a.Status = "status.moved"
	return a.Reload(ctx)
}

// ReparentTodo moves a todo under another, or to the top level when
// parentID is empty, keeping its subtasks with it.
func (a *App) ReparentTodo(ctx context.Context, todoID, parentID string) error {
	if todoID == "" {
		return errors.New("missing todo")
	}
	if todoID == parentID {
		return nil
	}
	if err := a.store.ReparentTodo(ctx, todoID, parentID); err != nil {
		return err
	}
	a.Status = "status.moved"
	return a.Reload(ctx)
}

// MoveTodoBeside places a todo directly before or after another among its
// siblings, keeping the todo's subtasks with it.
func (a *App) MoveTodoBeside(ctx context.Context, todoID, targetID string, after bool) error {
	if todoID == "" || targetID == "" {
		return errors.New("missing todo")
	}
	if err := a.store.MoveTodoBeside(ctx, todoID, targetID, after); err != nil {
		return err
	}
	a.Status = "status.moved"
	return a.Reload(ctx)
}

// RebaseSync clears local sync history and records the live data as new
// creations, so it can be uploaded to a different relay.
func (a *App) RebaseSync(ctx context.Context) error {
	a.clearBlobCache()
	if err := a.store.RebaseSync(ctx); err != nil {
		return err
	}
	return a.Reload(ctx)
}

func (a *App) AddTodo(ctx context.Context, title, parentID string) (string, error) {
	projectID := a.SelectedProject
	if parentID == "" && a.View != ViewProject && a.Settings.DefaultProject != "" {
		projectID = a.Settings.DefaultProject
	}
	if projectID == "" {
		return "", errors.New("no project selected")
	}
	t, err := a.store.CreateTodo(ctx, projectID, parentID, title)
	if err != nil {
		return "", err
	}
	now := time.Now()
	var due int64
	switch a.View {
	case ViewToday:
		due = defaultTodayDue(now).UnixMicro()
	case ViewUpcoming:
		if !a.QuickDue.IsZero() {
			due = a.QuickDue.UnixMicro()
		} else {
			due = defaultDue(now.AddDate(0, 0, 1)).UnixMicro()
		}
	}
	if due != 0 {
		if err := a.store.UpdateTodo(ctx, t.ID, "due_at", due); err != nil {
			return "", err
		}
	}
	if a.Settings.DefaultPriority != 0 {
		if err := a.store.UpdateTodo(ctx, t.ID, "priority", a.Settings.DefaultPriority); err != nil {
			return "", err
		}
	}
	if parentID == "" {
		a.SelectedTodo = t.ID
	}
	a.Status = ""
	if err := a.Reload(ctx); err != nil {
		return "", err
	}
	return t.ID, nil
}

func (a *App) SetTitle(ctx context.Context, id, title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return errors.New("title is empty")
	}
	if err := a.store.UpdateTodo(ctx, id, "title", title); err != nil {
		return err
	}
	a.Status = ""
	return a.Reload(ctx)
}

// SetDone completes or restores a todo and its whole subtree: completing a
// parent completes every unfinished descendant with it, so none of them is
// left behind as a stray root, and restoring brings them back.
func (a *App) SetDone(ctx context.Context, id string, done bool) error {
	todos, err := a.store.ListAllTodos(ctx)
	if err != nil {
		return err
	}
	byID := make(map[string]domain.Todo, len(todos))
	for _, t := range todos {
		byID[t.ID] = t
	}
	parentCompleted := byID[id].CompletedAt
	ids := append([]string{id}, descendantIDs(todos, id)...)
	targets := make([]string, 0, len(ids))
	for _, tid := range ids {
		t, ok := byID[tid]
		if !ok || t.DeletedAt != 0 {
			continue
		}
		if done {
			if t.Status == 1 {
				continue
			}
		} else {
			if t.Status == 0 {
				continue
			}
			// Only restore children that were completed with the parent,
			// leaving ones completed on their own done.
			if tid != id && t.CompletedAt != parentCompleted {
				continue
			}
		}
		targets = append(targets, tid)
	}
	if len(targets) > 0 {
		if err := a.store.SetTodosDone(ctx, targets, done); err != nil {
			return err
		}
	}
	return a.Reload(ctx)
}

// descendantIDs returns the ids of every todo below id, breadth first.
func descendantIDs(todos []domain.Todo, id string) []string {
	children := make(map[string][]string)
	for _, t := range todos {
		if t.DeletedAt != 0 || t.ParentID == "" {
			continue
		}
		children[t.ParentID] = append(children[t.ParentID], t.ID)
	}
	seen := map[string]bool{id: true}
	queue := []string{id}
	var out []string
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, child := range children[cur] {
			if seen[child] {
				continue
			}
			seen[child] = true
			out = append(out, child)
			queue = append(queue, child)
		}
	}
	return out
}

// SetPriority sets a todo's priority: 0 none, 1 low, 2 medium, 3 high.
func (a *App) SetPriority(ctx context.Context, id string, priority int) error {
	if priority < 0 || priority > 3 {
		return errors.New("priority out of range")
	}
	if err := a.store.UpdateTodo(ctx, id, "priority", priority); err != nil {
		return err
	}
	a.Status = ""
	return a.Reload(ctx)
}

func (a *App) SetDue(ctx context.Context, id string, due time.Time) error {
	var at int64
	if !due.IsZero() {
		at = due.UnixMicro()
	}
	if err := a.store.UpdateTodo(ctx, id, "due_at", at); err != nil {
		return err
	}
	a.Status = ""
	return a.Reload(ctx)
}

// DuplicateTodo copies a todo with its subtree, notes, tags, schedule and
// comments, places the copy right after the original and selects it.
func (a *App) DuplicateTodo(ctx context.Context, id string) (string, error) {
	newID, err := a.store.DuplicateTodo(ctx, id)
	if err != nil {
		return "", err
	}
	a.SelectedTodo = newID
	a.Status = "status.todo_duplicated"
	if err := a.Reload(ctx); err != nil {
		return "", err
	}
	return newID, nil
}

func (a *App) DeleteTodo(ctx context.Context, id string) error {
	_, err := a.DeleteTodoWithUndo(ctx, id)
	return err
}

// DeleteTodoWithUndo deletes a todo and returns the deletion marker that
// RestoreTodo takes to bring the subtree back.
func (a *App) DeleteTodoWithUndo(ctx context.Context, id string) (int64, error) {
	deletedAt, err := a.store.DeleteTodoAt(ctx, id)
	if err != nil {
		return 0, err
	}
	if a.SelectedTodo == id {
		a.SelectedTodo = ""
	}
	a.Status = "status.todo_deleted"
	if err := a.Reload(ctx); err != nil {
		return 0, err
	}
	return deletedAt, nil
}

// RestoreTodo undoes a deletion made by DeleteTodoWithUndo.
func (a *App) RestoreTodo(ctx context.Context, deletedAt int64) error {
	if err := a.store.RestoreTodo(ctx, deletedAt); err != nil {
		return err
	}
	a.Status = ""
	return a.Reload(ctx)
}

func (a *App) AddComment(ctx context.Context, todoID, body string) error {
	if _, err := a.store.AddComment(ctx, todoID, body); err != nil {
		return err
	}
	a.Status = ""
	return a.Reload(ctx)
}

// EditComment replaces a comment's body.
func (a *App) EditComment(ctx context.Context, id, body string) error {
	if strings.TrimSpace(body) == "" {
		return errors.New("comment is empty")
	}
	if err := a.store.UpdateComment(ctx, id, body); err != nil {
		return err
	}
	a.Status = "status.comment_edited"
	return a.Reload(ctx)
}

// RestoreComment brings back a comment deleted by mistake.
func (a *App) RestoreComment(ctx context.Context, id string) error {
	if err := a.store.RestoreComment(ctx, id); err != nil {
		return err
	}
	a.Status = "status.comment_restored"
	return a.Reload(ctx)
}

func (a *App) DeleteComment(ctx context.Context, id string) error {
	if err := a.store.DeleteComment(ctx, id); err != nil {
		return err
	}
	return a.Reload(ctx)
}

// SetCommentPinned pins a comment to the top of its task's comments, or
// unpins it.
func (a *App) SetCommentPinned(ctx context.Context, id string, pinned bool) error {
	var at int64
	if pinned {
		at = time.Now().UnixMicro()
	}
	if err := a.store.SetCommentPinned(ctx, id, at); err != nil {
		return err
	}
	a.Status = ""
	return a.Reload(ctx)
}

// ReorderPinnedComments moves a todo's pinned comments into the order of
// ids, highest first.
func (a *App) ReorderPinnedComments(ctx context.Context, todoID string, ids []string) error {
	if err := a.store.ReorderPinnedComments(ctx, todoID, ids); err != nil {
		return err
	}
	a.Status = ""
	return a.Reload(ctx)
}

// Roots returns the rows at the top of the current view.
func (a *App) Roots() []string {
	if a.View.Flat() {
		out := make([]string, 0, len(a.Todos))
		for _, t := range a.Todos {
			out = append(out, t.ID)
		}
		return out
	}
	known := make(map[string]bool, len(a.Todos))
	for _, t := range a.Todos {
		known[t.ID] = true
	}
	out := make([]string, 0)
	for _, t := range a.Todos {
		if t.ParentID == "" || !known[t.ParentID] {
			out = append(out, t.ID)
		}
	}
	return out
}

// Children returns the todo's children in rank order.
func (a *App) Children(id string) []string {
	if a.View.Flat() {
		return nil
	}
	var out []string
	for _, t := range a.Todos {
		if t.ParentID == id {
			out = append(out, t.ID)
		}
	}
	return out
}

// UpdateSettings stores the preferences and applies the ones the data layer
// owns, such as whether reminders are scheduled.
func (a *App) UpdateSettings(ctx context.Context, s settings.Settings) error {
	if err := a.store.SetMeta(ctx, "settings", s.JSON()); err != nil {
		return err
	}
	a.Settings = s
	return a.Reload(ctx)
}

// Changes reports how many local operations have been recorded, so the UI
// can debounce a sync after edits.
func (a *App) Changes() uint64 { return a.store.Changes() }

// DataVersion reports the store's SQLite data_version, used to notice
// writes made by another process such as mallowen-cli.
func (a *App) DataVersion(ctx context.Context) (int64, error) {
	return a.store.DataVersion(ctx)
}

// PendingCount reports how many local operations have not reached the relay.
func (a *App) PendingCount(ctx context.Context) (int, error) {
	return a.store.PendingOpCount(ctx)
}

// SetSyncedAt remembers the last successful sync, or clears it at zero.
func (a *App) SetSyncedAt(ctx context.Context, at time.Time) error {
	raw := ""
	if !at.IsZero() {
		raw = strconv.FormatInt(at.UnixMicro(), 10)
	}
	if err := a.store.SetMeta(ctx, "sync_last", raw); err != nil {
		return err
	}
	if at.IsZero() {
		a.SyncLast = 0
	} else {
		a.SyncLast = at.UnixMicro()
	}
	return nil
}

func (a *App) Todo(id string) *domain.Todo {
	for i := range a.Todos {
		if a.Todos[i].ID == id {
			return &a.Todos[i]
		}
	}
	return nil
}

func (a *App) Project(id string) *domain.Project {
	for i := range a.Projects {
		if a.Projects[i].ID == id {
			return &a.Projects[i]
		}
	}
	return nil
}
