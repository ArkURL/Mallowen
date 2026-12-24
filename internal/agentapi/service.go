// Package agentapi is the local, UI-independent service behind mallowen-cli
// and its MCP server. It reads and writes the same SQLite store as the
// desktop app, so every change is recorded in the op log and syncs.
package agentapi

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/arkurl/Mallowen/internal/app"
	"github.com/arkurl/Mallowen/internal/domain"
	"github.com/arkurl/Mallowen/internal/platform"
	"github.com/arkurl/Mallowen/internal/settings"
	"github.com/arkurl/Mallowen/internal/store/sqlite"
)

// ResolveDataDir picks the data directory: --data-dir, then
// MALLOWEN_DATA_DIR, then the standard macOS Application Support directory.
func ResolveDataDir(override string, dev bool) (string, error) {
	if dir := strings.TrimSpace(override); dir != "" {
		return ensureDir(dir)
	}
	if dir := strings.TrimSpace(os.Getenv("MALLOWEN_DATA_DIR")); dir != "" {
		return ensureDir(dir)
	}
	name := "Mallowen"
	if dev {
		name = "Mallowen Dev"
	}
	if runtime.GOOS == "darwin" {
		return platform.UserDataDir(name)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", errors.New("cannot determine data directory; pass --data-dir")
	}
	return ensureDir(filepath.Join(home, ".local", "share", name))
}

func ensureDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return "", err
	}
	return abs, nil
}

// Service opens a data directory and exposes typed local operations.
type Service struct {
	store   *sqlite.Store
	app     *app.App
	dataDir string
}

// Open opens the database in dataDir. The caller must Close it.
func Open(ctx context.Context, dataDir string) (*Service, error) {
	dir, err := ensureDir(dataDir)
	if err != nil {
		return nil, err
	}
	st, err := sqlite.Open(ctx, filepath.Join(dir, "mallowen.db"))
	if err != nil {
		return nil, err
	}
	a, err := app.New(ctx, st, nil)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	return &Service{store: st, app: a, dataDir: dir}, nil
}

func (s *Service) Close() error { return s.store.Close() }

func (s *Service) DataDir() string { return s.dataDir }

// Project is a project as shown to a CLI or agent.
type Project struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Color     string    `json:"color,omitempty"`
	Archived  bool      `json:"archived"`
	CreatedAt time.Time `json:"created_at"`
}

// Todo is a todo as shown to a CLI or agent.
type Todo struct {
	ID          string     `json:"id"`
	ProjectID   string     `json:"project_id"`
	Project     string     `json:"project"`
	ParentID    string     `json:"parent_id,omitempty"`
	Title       string     `json:"title"`
	Note        string     `json:"note,omitempty"`
	Tags        []string   `json:"tags,omitempty"`
	Status      string     `json:"status"`
	Priority    string     `json:"priority"`
	DueAt       *time.Time `json:"due_at,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// Comment is a comment as shown to a CLI or agent.
type Comment struct {
	ID        string    `json:"id"`
	TodoID    string    `json:"todo_id"`
	Body      string    `json:"body"`
	Pinned    bool      `json:"pinned"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TodoDetail is a todo with its comments and direct children.
type TodoDetail struct {
	Todo
	Comments []Comment `json:"comments"`
	Children []Todo    `json:"children,omitempty"`
}

// ListOptions filters and sorts a todo list.
type ListOptions struct {
	View     string `json:"view,omitempty"`
	Project  string `json:"project,omitempty"`
	Tag      string `json:"tag,omitempty"`
	Priority string `json:"priority,omitempty"`
	Search   string `json:"search,omitempty"`
	Limit    int    `json:"limit,omitempty"`
}

// AddTodoInput is the input of AddTodo.
type AddTodoInput struct {
	Title    string     `json:"title"`
	Project  string     `json:"project,omitempty"`
	Parent   string     `json:"parent,omitempty"`
	Due      *time.Time `json:"due,omitempty"`
	Priority string     `json:"priority,omitempty"`
	Tags     []string   `json:"tags,omitempty"`
}

// UpdateTodoInput is the input of UpdateTodo. Nil fields are left unchanged.
type UpdateTodoInput struct {
	ID       string     `json:"id"`
	Title    *string    `json:"title,omitempty"`
	Due      *time.Time `json:"due,omitempty"`
	ClearDue bool       `json:"clear_due,omitempty"`
	Priority *string    `json:"priority,omitempty"`
	Project  *string    `json:"project,omitempty"`
	Parent   *string    `json:"parent,omitempty"`
	Tags     *[]string  `json:"tags,omitempty"`
}

// DoctorInfo describes the local data directory and database.
type DoctorInfo struct {
	DataDir        string `json:"data_dir"`
	DBPath         string `json:"db_path"`
	DBExists       bool   `json:"db_exists"`
	SchemaVersion  int    `json:"schema_version"`
	Projects       int    `json:"projects"`
	Todos          int    `json:"todos"`
	OpenTodos      int    `json:"open_todos"`
	CompletedTodos int    `json:"completed_todos"`
	Comments       int    `json:"comments"`
	PendingOps     int    `json:"pending_ops"`
	SyncConfigured bool   `json:"sync_configured"`
}

// Inspect reports the state of dataDir without creating a database.
func Inspect(ctx context.Context, dataDir string) (DoctorInfo, error) {
	dir, err := ensureDir(dataDir)
	if err != nil {
		return DoctorInfo{}, err
	}
	dbPath := filepath.Join(dir, "mallowen.db")
	info := DoctorInfo{DataDir: dir, DBPath: dbPath}
	if _, err := os.Stat(dbPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return info, nil
		}
		return DoctorInfo{}, err
	}
	info.DBExists = true
	st, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		return DoctorInfo{}, err
	}
	defer st.Close()
	if v, err := st.SchemaVersion(ctx); err == nil {
		info.SchemaVersion = v
	}
	if ps, err := st.ListProjects(ctx); err == nil {
		info.Projects = len(ps)
	}
	if ts, err := st.ListAllTodos(ctx); err == nil {
		info.Todos = len(ts)
		for _, t := range ts {
			switch t.Status {
			case 0:
				info.OpenTodos++
			case 1:
				info.CompletedTodos++
			}
		}
	}
	if cs, err := st.ListAllComments(ctx); err == nil {
		info.Comments = len(cs)
	}
	if n, err := st.PendingOpCount(ctx); err == nil {
		info.PendingOps = n
	}
	if raw, err := st.GetMeta(ctx, "settings"); err == nil {
		info.SyncConfigured = strings.TrimSpace(settings.Load(raw).SyncURL) != ""
	}
	return info, nil
}

func (s *Service) projectName(id string) string {
	for _, p := range s.app.Projects {
		if p.ID == id {
			return p.Name
		}
	}
	return ""
}

func mapProject(p domain.Project) Project {
	return Project{
		ID: p.ID, Name: p.Name, Color: p.Color, Archived: p.ArchivedAt != 0,
		CreatedAt: time.UnixMicro(p.CreatedAt),
	}
}

func mapTodo(t domain.Todo, project string) Todo {
	out := Todo{
		ID: t.ID, ProjectID: t.ProjectID, Project: project, ParentID: t.ParentID,
		Title: t.Title, Note: t.NoteMD, Tags: domain.SplitTags(t.Tags),
		Status: statusName(t.Status), Priority: PriorityName(t.Priority),
		CreatedAt: time.UnixMicro(t.CreatedAt), UpdatedAt: time.UnixMicro(t.UpdatedAt),
	}
	if t.DueAt != 0 {
		due := time.UnixMicro(t.DueAt)
		out.DueAt = &due
	}
	if t.CompletedAt != 0 {
		at := time.UnixMicro(t.CompletedAt)
		out.CompletedAt = &at
	}
	return out
}

func mapComment(c domain.Comment) Comment {
	return Comment{
		ID: c.ID, TodoID: c.TodoID, Body: c.BodyMD, Pinned: c.PinnedAt > 0,
		CreatedAt: time.UnixMicro(c.CreatedAt), UpdatedAt: time.UnixMicro(c.UpdatedAt),
	}
}

func statusName(status int) string {
	switch status {
	case 1:
		return "done"
	case 2:
		return "canceled"
	default:
		return "open"
	}
}

// PriorityName maps 0..3 to none/low/medium/high.
func PriorityName(p int) string {
	switch p {
	case 1:
		return "low"
	case 2:
		return "medium"
	case 3:
		return "high"
	default:
		return "none"
	}
}

// ParsePriority maps none/low/medium/high or 0..3 to a priority value.
func ParsePriority(s string) (int, error) {
	v := strings.ToLower(strings.TrimSpace(s))
	switch v {
	case "", "none", "0":
		return 0, nil
	case "low", "1":
		return 1, nil
	case "medium", "med", "2":
		return 2, nil
	case "high", "3":
		return 3, nil
	}
	if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 3 {
		return n, nil
	}
	return 0, fmt.Errorf("unknown priority %q (want none, low, medium or high)", s)
}

// ParseDue parses an ISO-ish date/time or today/tomorrow/yesterday.
// A date without a time is an all-day style due at 08:00 local, as the app
// uses for scheduled tasks.
func ParseDue(value string, now time.Time) (time.Time, error) {
	v := strings.TrimSpace(value)
	if v == "" {
		return time.Time{}, errors.New("empty due date")
	}
	loc := now.Location()
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t.In(loc), nil
	}
	for _, layout := range []string{
		"2006-01-02T15:04:05", "2006-01-02T15:04",
		"2006-01-02 15:04:05", "2006-01-02 15:04",
	} {
		if t, err := time.ParseInLocation(layout, v, loc); err == nil {
			return t, nil
		}
	}
	day := now
	switch strings.ToLower(v) {
	case "today":
		v = now.Format("2006-01-02")
	case "tomorrow":
		day = now.AddDate(0, 0, 1)
		v = day.Format("2006-01-02")
	case "yesterday":
		day = now.AddDate(0, 0, -1)
		v = day.Format("2006-01-02")
	}
	if d, err := time.ParseInLocation("2006-01-02", v, loc); err == nil {
		return time.Date(d.Year(), d.Month(), d.Day(), 8, 0, 0, 0, loc), nil
	}
	return time.Time{}, fmt.Errorf("invalid due date %q (use YYYY-MM-DD, YYYY-MM-DD HH:MM, RFC3339, today or tomorrow)", value)
}

func (s *Service) resolveProject(ctx context.Context, ref string) (domain.Project, error) {
	ps, err := s.store.ListProjects(ctx)
	if err != nil {
		return domain.Project{}, err
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		if id := s.app.Settings.DefaultProject; id != "" {
			for _, p := range ps {
				if p.ID == id && p.ArchivedAt == 0 {
					return p, nil
				}
			}
		}
		for _, p := range ps {
			if p.ArchivedAt == 0 && isInboxName(p.Name) {
				return p, nil
			}
		}
		for _, p := range ps {
			if p.ArchivedAt == 0 {
				return p, nil
			}
		}
		return domain.Project{}, errors.New("no project available")
	}
	for _, p := range ps {
		if p.ID == ref {
			return p, nil
		}
	}
	for _, p := range ps {
		if strings.EqualFold(p.Name, ref) {
			return p, nil
		}
	}
	var matches []domain.Project
	for _, p := range ps {
		if strings.HasPrefix(p.ID, ref) {
			matches = append(matches, p)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		return domain.Project{}, fmt.Errorf("project %q is ambiguous", ref)
	}
	return domain.Project{}, fmt.Errorf("project %q not found", ref)
}

func isInboxName(name string) bool { return name == "Inbox" || name == "收件箱" }

func (s *Service) resolveTodo(ctx context.Context, ref string) (domain.Todo, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return domain.Todo{}, errors.New("todo id is empty")
	}
	todos, err := s.store.ListAllTodos(ctx)
	if err != nil {
		return domain.Todo{}, err
	}
	for _, t := range todos {
		if t.ID == ref {
			return t, nil
		}
	}
	var matches []domain.Todo
	for _, t := range todos {
		if strings.HasPrefix(t.ID, ref) {
			matches = append(matches, t)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		return domain.Todo{}, fmt.Errorf("todo id %q is ambiguous", ref)
	}
	return domain.Todo{}, fmt.Errorf("todo %q not found", ref)
}

func (s *Service) resolveComment(ctx context.Context, ref string) (domain.Comment, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return domain.Comment{}, errors.New("comment id is empty")
	}
	cs, err := s.store.ListAllComments(ctx)
	if err != nil {
		return domain.Comment{}, err
	}
	for _, c := range cs {
		if c.ID == ref {
			return c, nil
		}
	}
	var matches []domain.Comment
	for _, c := range cs {
		if strings.HasPrefix(c.ID, ref) {
			matches = append(matches, c)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		return domain.Comment{}, fmt.Errorf("comment id %q is ambiguous", ref)
	}
	return domain.Comment{}, fmt.Errorf("comment %q not found", ref)
}

// ListProjects returns every live project.
func (s *Service) ListProjects(ctx context.Context) ([]Project, error) {
	ps, err := s.store.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Project, 0, len(ps))
	for _, p := range ps {
		out = append(out, mapProject(p))
	}
	return out, nil
}

// AddProject creates a project and returns it.
func (s *Service) AddProject(ctx context.Context, name string) (Project, error) {
	if err := s.app.AddProject(ctx, name); err != nil {
		return Project{}, err
	}
	p := s.app.Project(s.app.SelectedProject)
	if p == nil {
		return Project{}, errors.New("project was not created")
	}
	return mapProject(*p), nil
}

// ListTodos filters and sorts todos.
func (s *Service) ListTodos(ctx context.Context, opts ListOptions) ([]Todo, error) {
	todos, err := s.store.ListAllTodos(ctx)
	if err != nil {
		return nil, err
	}
	projects, err := s.store.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]domain.Project, len(projects))
	for _, p := range projects {
		byID[p.ID] = p
	}
	var projectFilter string
	if strings.TrimSpace(opts.Project) != "" {
		p, err := s.resolveProject(ctx, opts.Project)
		if err != nil {
			return nil, err
		}
		projectFilter = p.ID
	}
	view := strings.ToLower(strings.TrimSpace(opts.View))
	if view == "" {
		view = "open"
	}
	now := time.Now()
	eod := endOfDay(now)
	var priorityFilter = -1
	if strings.TrimSpace(opts.Priority) != "" {
		p, err := ParsePriority(opts.Priority)
		if err != nil {
			return nil, err
		}
		priorityFilter = p
	}
	var searchIDs map[string]bool
	if q := strings.TrimSpace(opts.Search); q != "" {
		found, err := s.store.SearchTodos(ctx, q)
		if err != nil {
			return nil, err
		}
		searchIDs = make(map[string]bool, len(found))
		for _, t := range found {
			searchIDs[t.ID] = true
		}
	}
	inboxID := ""
	for _, p := range projects {
		if isInboxName(p.Name) {
			inboxID = p.ID
			break
		}
	}
	out := make([]Todo, 0, len(todos))
	for _, t := range todos {
		proj, ok := byID[t.ProjectID]
		if !ok {
			continue
		}
		// Hide archived projects unless the caller selected that project.
		if proj.ArchivedAt != 0 && projectFilter != t.ProjectID {
			continue
		}
		if projectFilter != "" && t.ProjectID != projectFilter {
			continue
		}
		switch view {
		case "open":
			if t.Status != 0 {
				continue
			}
		case "today":
			if t.Status != 0 || t.DueAt == 0 || time.UnixMicro(t.DueAt).After(eod) {
				continue
			}
		case "upcoming":
			if t.Status != 0 || t.DueAt == 0 {
				continue
			}
			due := time.UnixMicro(t.DueAt)
			if !due.After(eod) || !due.Before(eod.AddDate(0, 0, 7)) {
				continue
			}
		case "inbox":
			if t.Status != 0 || (inboxID != "" && t.ProjectID != inboxID) {
				continue
			}
		case "project":
			if t.Status != 0 {
				continue
			}
			if projectFilter == "" {
				return nil, errors.New("--project is required for the project view")
			}
		case "completed", "done":
			if t.Status != 1 {
				continue
			}
		case "all":
		default:
			return nil, fmt.Errorf("unknown view %q (want open, today, upcoming, inbox, project, completed or all)", opts.View)
		}
		if tag := strings.TrimSpace(opts.Tag); tag != "" {
			found := false
			for _, tg := range domain.SplitTags(t.Tags) {
				if tg == tag {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		if priorityFilter >= 0 && t.Priority != priorityFilter {
			continue
		}
		if searchIDs != nil && !searchIDs[t.ID] {
			continue
		}
		out = append(out, mapTodo(t, proj.Name))
	}
	sort.SliceStable(out, func(i, j int) bool {
		di, dj := int64(0), int64(0)
		if out[i].DueAt != nil {
			di = out[i].DueAt.UnixMicro()
		}
		if out[j].DueAt != nil {
			dj = out[j].DueAt.UnixMicro()
		}
		if (di == 0) != (dj == 0) {
			return dj == 0
		}
		if di != dj {
			return di < dj
		}
		pi, pj := priorityValue(out[i].Priority), priorityValue(out[j].Priority)
		if pi != pj {
			return pi > pj
		}
		return out[i].ID < out[j].ID
	})
	if opts.Limit > 0 && len(out) > opts.Limit {
		out = out[:opts.Limit]
	}
	return out, nil
}

func priorityValue(name string) int {
	switch name {
	case "low":
		return 1
	case "medium":
		return 2
	case "high":
		return 3
	default:
		return 0
	}
}

func endOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 23, 59, 59, 0, t.Location())
}

// SearchTodos returns todos matching query in title, note, tags or comments.
func (s *Service) SearchTodos(ctx context.Context, query string) ([]Todo, error) {
	ts, err := s.store.SearchTodos(ctx, query)
	if err != nil {
		return nil, err
	}
	projects, err := s.store.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]domain.Project, len(projects))
	for _, p := range projects {
		byID[p.ID] = p
	}
	out := make([]Todo, 0, len(ts))
	for _, t := range ts {
		p, ok := byID[t.ProjectID]
		if !ok || p.ArchivedAt != 0 {
			continue
		}
		out = append(out, mapTodo(t, p.Name))
	}
	return out, nil
}

// GetTodo returns a todo with its comments and direct children.
func (s *Service) GetTodo(ctx context.Context, ref string) (TodoDetail, error) {
	t, err := s.resolveTodo(ctx, ref)
	if err != nil {
		return TodoDetail{}, err
	}
	cs, err := s.store.ListComments(ctx, t.ID)
	if err != nil {
		return TodoDetail{}, err
	}
	all, err := s.store.ListAllTodos(ctx)
	if err != nil {
		return TodoDetail{}, err
	}
	detail := TodoDetail{Todo: mapTodo(t, s.projectName(t.ProjectID))}
	for _, c := range cs {
		detail.Comments = append(detail.Comments, mapComment(c))
	}
	for _, child := range all {
		if child.ParentID == t.ID {
			detail.Children = append(detail.Children, mapTodo(child, s.projectName(child.ProjectID)))
		}
	}
	return detail, nil
}

func (s *Service) todoByID(ctx context.Context, id string) (Todo, error) {
	t, err := s.store.GetTodo(ctx, id)
	if err != nil {
		return Todo{}, err
	}
	return mapTodo(t, s.projectName(t.ProjectID)), nil
}

// AddTodo creates a todo. Without a project it goes to the default project
// or Inbox.
func (s *Service) AddTodo(ctx context.Context, in AddTodoInput) (Todo, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return Todo{}, errors.New("title is empty")
	}
	var project domain.Project
	var err error
	parentID := ""
	if strings.TrimSpace(in.Parent) != "" {
		parent, err := s.resolveTodo(ctx, in.Parent)
		if err != nil {
			return Todo{}, err
		}
		parentID = parent.ID
		project, err = s.resolveProject(ctx, parent.ProjectID)
		if err != nil {
			return Todo{}, err
		}
	} else {
		project, err = s.resolveProject(ctx, in.Project)
		if err != nil {
			return Todo{}, err
		}
	}
	if err := s.app.SelectProject(ctx, project.ID); err != nil {
		return Todo{}, err
	}
	id, err := s.app.AddTodo(ctx, title, parentID)
	if err != nil {
		return Todo{}, err
	}
	if in.Due != nil {
		if err := s.app.SetDue(ctx, id, *in.Due); err != nil {
			return Todo{}, err
		}
	}
	if strings.TrimSpace(in.Priority) != "" {
		p, err := ParsePriority(in.Priority)
		if err != nil {
			return Todo{}, err
		}
		if err := s.app.SetPriority(ctx, id, p); err != nil {
			return Todo{}, err
		}
	}
	if len(in.Tags) > 0 {
		if err := s.app.SetTags(ctx, id, in.Tags); err != nil {
			return Todo{}, err
		}
	}
	return s.todoByID(ctx, id)
}

// UpdateTodo changes the given fields of a todo.
func (s *Service) UpdateTodo(ctx context.Context, in UpdateTodoInput) (Todo, error) {
	t, err := s.resolveTodo(ctx, in.ID)
	if err != nil {
		return Todo{}, err
	}
	id := t.ID
	if in.Title != nil {
		if err := s.app.SetTitle(ctx, id, *in.Title); err != nil {
			return Todo{}, err
		}
	}
	if in.ClearDue {
		if err := s.app.SetDue(ctx, id, time.Time{}); err != nil {
			return Todo{}, err
		}
	} else if in.Due != nil {
		if err := s.app.SetDue(ctx, id, *in.Due); err != nil {
			return Todo{}, err
		}
	}
	if in.Priority != nil {
		p, err := ParsePriority(*in.Priority)
		if err != nil {
			return Todo{}, err
		}
		if err := s.app.SetPriority(ctx, id, p); err != nil {
			return Todo{}, err
		}
	}
	if in.Tags != nil {
		if err := s.app.SetTags(ctx, id, *in.Tags); err != nil {
			return Todo{}, err
		}
	}
	if in.Project != nil {
		p, err := s.resolveProject(ctx, *in.Project)
		if err != nil {
			return Todo{}, err
		}
		if err := s.app.MoveToProject(ctx, id, p.ID); err != nil {
			return Todo{}, err
		}
	}
	if in.Parent != nil {
		parentID := ""
		if strings.TrimSpace(*in.Parent) != "" {
			p, err := s.resolveTodo(ctx, *in.Parent)
			if err != nil {
				return Todo{}, err
			}
			parentID = p.ID
		}
		if err := s.app.ReparentTodo(ctx, id, parentID); err != nil {
			return Todo{}, err
		}
	}
	return s.todoByID(ctx, id)
}

// SetDone completes or restores a todo and its descendants.
func (s *Service) SetDone(ctx context.Context, ref string, done bool) (Todo, error) {
	t, err := s.resolveTodo(ctx, ref)
	if err != nil {
		return Todo{}, err
	}
	if err := s.app.SetDone(ctx, t.ID, done); err != nil {
		return Todo{}, err
	}
	return s.todoByID(ctx, t.ID)
}

// DeleteTodo soft-deletes a todo and its subtree.
func (s *Service) DeleteTodo(ctx context.Context, ref string) error {
	t, err := s.resolveTodo(ctx, ref)
	if err != nil {
		return err
	}
	return s.app.DeleteTodo(ctx, t.ID)
}

// ListComments returns a todo's comments.
func (s *Service) ListComments(ctx context.Context, todoRef string) ([]Comment, error) {
	t, err := s.resolveTodo(ctx, todoRef)
	if err != nil {
		return nil, err
	}
	cs, err := s.store.ListComments(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	out := make([]Comment, 0, len(cs))
	for _, c := range cs {
		out = append(out, mapComment(c))
	}
	return out, nil
}

// AddComment appends a Markdown comment to a todo.
func (s *Service) AddComment(ctx context.Context, todoRef, body string) (Comment, error) {
	t, err := s.resolveTodo(ctx, todoRef)
	if err != nil {
		return Comment{}, err
	}
	c, err := s.store.AddComment(ctx, t.ID, body)
	if err != nil {
		return Comment{}, err
	}
	if err := s.app.Reload(ctx); err != nil {
		return Comment{}, err
	}
	return mapComment(c), nil
}

// EditComment replaces a comment's Markdown body.
func (s *Service) EditComment(ctx context.Context, commentRef, body string) (Comment, error) {
	c, err := s.resolveComment(ctx, commentRef)
	if err != nil {
		return Comment{}, err
	}
	if err := s.store.UpdateComment(ctx, c.ID, body); err != nil {
		return Comment{}, err
	}
	if err := s.app.Reload(ctx); err != nil {
		return Comment{}, err
	}
	cs, err := s.store.ListAllComments(ctx)
	if err != nil {
		return Comment{}, err
	}
	for _, updated := range cs {
		if updated.ID == c.ID {
			return mapComment(updated), nil
		}
	}
	return Comment{}, errors.New("comment disappeared after edit")
}

// DeleteComment soft-deletes a comment.
func (s *Service) DeleteComment(ctx context.Context, commentRef string) error {
	c, err := s.resolveComment(ctx, commentRef)
	if err != nil {
		return err
	}
	if err := s.store.DeleteComment(ctx, c.ID); err != nil {
		return err
	}
	return s.app.Reload(ctx)
}
