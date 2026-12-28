package sqlite

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	mysqlite "github.com/egoist/mygo/plugins/sqlite"

	"github.com/arkurl/Mallowen/internal/domain"
	"github.com/arkurl/Mallowen/internal/op"
)

//go:embed schema.sql
var schemaSQL string

var ErrNotFound = errors.New("not found")

type Store struct {
	db      *mysqlite.DB
	changes atomic.Uint64
	path    string
	clock   *op.Clock
	device  string
}

func Open(ctx context.Context, path string) (*Store, error) {
	db, err := mysqlite.Open(ctx, path, mysqlite.OpenOptions{})
	if err != nil {
		return nil, err
	}
	if _, err := db.Query(ctx, "PRAGMA journal_mode=WAL"); err != nil {
		_ = db.Close()
		return nil, err
	}
	for _, stmt := range strings.Split(schemaSQL, ";") {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}
		if _, err := db.Execute(ctx, stmt); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("schema: %w", err)
		}
	}
	s := &Store{db: db, path: path}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.init(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// migration upgrades the local schema to a version. Versions are recorded in
// SQLite's user_version pragma, so each upgrade runs once in order.
type migration struct {
	version int
	apply   func(ctx context.Context, s *Store) error
}

// migrations is append-only: add new versions at the end and never edit a
// released one. Version 1 is the baseline that brings databases from earlier
// builds up to the current schema; every step is idempotent so fresh
// databases and old ones both pass through it.
var migrations = []migration{
	{version: 1, apply: migrateV1},
	{version: 2, apply: migrateV2},
	{version: 3, apply: migrateV3},
}

func latestSchemaVersion() int {
	return migrations[len(migrations)-1].version
}

func (s *Store) schemaVersion(ctx context.Context) (int, error) {
	rows, err := s.db.Query(ctx, "PRAGMA user_version")
	if err != nil {
		return 0, err
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return 0, nil
	}
	return int(asInt(rows.Values[0][0])), nil
}

// migrate upgrades the schema and refuses databases written by a newer build.
func (s *Store) migrate(ctx context.Context) error {
	current, err := s.schemaVersion(ctx)
	if err != nil {
		return err
	}
	latest := latestSchemaVersion()
	if current > latest {
		return fmt.Errorf("schema version %d is newer than supported version %d", current, latest)
	}
	for _, m := range migrations {
		if m.version <= current {
			continue
		}
		if err := m.apply(ctx, s); err != nil {
			return fmt.Errorf("migrate schema to version %d: %w", m.version, err)
		}
		if _, err := s.db.Execute(ctx, fmt.Sprintf("PRAGMA user_version = %d", m.version)); err != nil {
			return err
		}
	}
	return nil
}

// migrateV1 adds columns to databases made by earlier versions.
func migrateV1(ctx context.Context, s *Store) error {
	rows, err := s.db.Query(ctx, "PRAGMA table_info(reminder)")
	if err != nil {
		return err
	}
	hasChannels := false
	for _, r := range rows.Values {
		if len(r) > 1 && asString(r[1]) == "channels" {
			hasChannels = true
			break
		}
	}
	if !hasChannels {
		if _, err := s.db.Execute(ctx, "ALTER TABLE reminder ADD COLUMN channels TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
	}
	todoCols, err := s.db.Query(ctx, "PRAGMA table_info(todo)")
	if err != nil {
		return err
	}
	hasTags := false
	for _, r := range todoCols.Values {
		if len(r) > 1 && asString(r[1]) == "tags" {
			hasTags = true
			break
		}
	}
	if !hasTags {
		if _, err := s.db.Execute(ctx, "ALTER TABLE todo ADD COLUMN tags TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
	}
	opCols, err := s.db.Query(ctx, "PRAGMA table_info(op)")
	if err != nil {
		return err
	}
	hasServerSeq := false
	for _, r := range opCols.Values {
		if len(r) > 1 && asString(r[1]) == "server_seq" {
			hasServerSeq = true
			break
		}
	}
	if !hasServerSeq {
		if _, err := s.db.Execute(ctx, "ALTER TABLE op ADD COLUMN server_seq INTEGER NOT NULL DEFAULT 0"); err != nil {
			return err
		}
	}
	hasRemote := false
	for _, r := range opCols.Values {
		if len(r) > 1 && asString(r[1]) == "remote" {
			hasRemote = true
			break
		}
	}
	if !hasRemote {
		if _, err := s.db.Execute(ctx, "ALTER TABLE op ADD COLUMN remote INTEGER NOT NULL DEFAULT 0"); err != nil {
			return err
		}
	}
	if _, err := s.db.Execute(ctx, "CREATE INDEX IF NOT EXISTS op_pending ON op(server_seq, created_at)"); err != nil {
		return err
	}
	return nil
}

// migrateV2 adds the local conflict log used to show silent LWW overwrites.
func migrateV2(ctx context.Context, s *Store) error {
	for _, stmt := range []string{
		`CREATE TABLE IF NOT EXISTS conflict (
			id TEXT PRIMARY KEY,
			entity TEXT NOT NULL,
			entity_id TEXT NOT NULL,
			field TEXT NOT NULL,
			kept_value TEXT NOT NULL DEFAULT '',
			other_value TEXT NOT NULL DEFAULT '',
			kept_hlc TEXT NOT NULL DEFAULT '',
			other_hlc TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			dismissed_at INTEGER NOT NULL DEFAULT 0
		)`,
		"CREATE UNIQUE INDEX IF NOT EXISTS conflict_pair ON conflict(entity, entity_id, field, kept_hlc, other_hlc)",
		"CREATE INDEX IF NOT EXISTS conflict_entity ON conflict(entity, entity_id, dismissed_at)",
	} {
		if _, err := s.db.Execute(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

// migrateV3 adds pinned comments.
func migrateV3(ctx context.Context, s *Store) error {
	rows, err := s.db.Query(ctx, "PRAGMA table_info(comment)")
	if err != nil {
		return err
	}
	hasPinned := false
	for _, r := range rows.Values {
		if len(r) > 1 && asString(r[1]) == "pinned_at" {
			hasPinned = true
			break
		}
	}
	if !hasPinned {
		if _, err := s.db.Execute(ctx, "ALTER TABLE comment ADD COLUMN pinned_at INTEGER NOT NULL DEFAULT 0"); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) init(ctx context.Context) error {
	rows, err := s.db.Query(ctx, "SELECT value FROM meta WHERE key = 'device_id'")
	if err != nil {
		return err
	}
	var device string
	if len(rows.Values) == 1 && len(rows.Values[0]) == 1 {
		device = asString(rows.Values[0][0])
	}
	if device == "" {
		var b [8]byte
		if _, err := rand.Read(b[:]); err != nil {
			return err
		}
		device = hex.EncodeToString(b[:])
		if _, err := s.db.Execute(ctx, "INSERT INTO meta(key, value) VALUES('device_id', ?)", device); err != nil {
			return err
		}
	}
	s.device, s.clock = device, op.NewClock(device)
	return nil
}

func (s *Store) ListProjects(ctx context.Context) ([]domain.Project, error) {
	rows, err := s.db.Query(ctx, `SELECT id, name, color, rank, archived_at, created_at, updated_at, deleted_at
		FROM project WHERE deleted_at = 0 ORDER BY rank`)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Project, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, domain.Project{
			ID: asString(r[0]), Name: asString(r[1]), Color: asString(r[2]), Rank: asString(r[3]),
			ArchivedAt: asInt(r[4]), CreatedAt: asInt(r[5]), UpdatedAt: asInt(r[6]), DeletedAt: asInt(r[7]),
		})
	}
	return out, nil
}

func (s *Store) CreateProject(ctx context.Context, name string) (domain.Project, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return domain.Project{}, errors.New("project name is empty")
	}
	rows, err := s.db.Query(ctx, "SELECT COALESCE(MAX(rank), '') FROM project WHERE deleted_at = 0")
	if err != nil {
		return domain.Project{}, err
	}
	last := ""
	if len(rows.Values) == 1 && len(rows.Values[0]) == 1 {
		last = asString(rows.Values[0][0])
	}
	now := time.Now().UnixMicro()
	p := domain.Project{
		ID: domain.NewID(), Name: name, Rank: domain.RankAfter(last),
		CreatedAt: now, UpdatedAt: now,
	}
	stmts := []mysqlite.Statement{{
		SQL:  "INSERT INTO project(id, name, color, rank, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?)",
		Args: []any{p.ID, p.Name, p.Color, p.Rank, p.CreatedAt, p.UpdatedAt},
	}}
	stmts = append(stmts, s.record("project", p.ID, "created", p)...)
	if _, err := s.db.Transaction(ctx, stmts); err != nil {
		return domain.Project{}, err
	}
	return p, nil
}

var projectFields = map[string]string{
	"name":  "name",
	"rank":  "rank",
	"color": "color",
}

// UpdateProject changes one editable field of a project.
func (s *Store) UpdateProject(ctx context.Context, id, field, value string) error {
	col, ok := projectFields[field]
	if !ok {
		return fmt.Errorf("unknown project field %q", field)
	}
	stmts := []mysqlite.Statement{{
		SQL:  "UPDATE project SET " + col + " = ?, updated_at = ? WHERE id = ?",
		Args: []any{value, time.Now().UnixMicro(), id},
	}}
	stmts = append(stmts, s.record("project", id, field, value)...)
	_, err := s.db.Transaction(ctx, stmts)
	return err
}

// SetProjectArchived sets or clears a project's archive timestamp. A
// non-zero value archives the project; zero restores it.
func (s *Store) SetProjectArchived(ctx context.Context, id string, archivedAt int64) error {
	stmts := []mysqlite.Statement{{
		SQL:  "UPDATE project SET archived_at = ?, updated_at = ? WHERE id = ?",
		Args: []any{archivedAt, time.Now().UnixMicro(), id},
	}}
	stmts = append(stmts, s.record("project", id, "archived_at", archivedAt)...)
	_, err := s.db.Transaction(ctx, stmts)
	return err
}

// SetProjectRanks gives the projects ranks in the order of ids, so the
// sidebar shows them in that order.
func (s *Store) SetProjectRanks(ctx context.Context, ids []string) error {
	now := time.Now().UnixMicro()
	last := ""
	stmts := make([]mysqlite.Statement, 0, len(ids)*2)
	for _, id := range ids {
		rank := domain.RankAfter(last)
		last = rank
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "UPDATE project SET rank = ?, updated_at = ? WHERE id = ?",
			Args: []any{rank, now, id},
		})
		stmts = append(stmts, s.record("project", id, "rank", rank)...)
	}
	if len(stmts) == 0 {
		return nil
	}
	_, err := s.db.Transaction(ctx, stmts)
	return err
}

// DeleteProject soft-deletes a project and moves its live todos to moveTo,
// keeping their tree and comments.
func (s *Store) DeleteProject(ctx context.Context, id, moveTo string) error {
	rows, err := s.db.Query(ctx, "SELECT id FROM todo WHERE project_id = ? AND deleted_at = 0", id)
	if err != nil {
		return err
	}
	now := time.Now().UnixMicro()
	stmts := make([]mysqlite.Statement, 0, len(rows.Values)*2+2)
	for _, r := range rows.Values {
		tid := asString(r[0])
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "UPDATE todo SET project_id = ?, updated_at = ? WHERE id = ?",
			Args: []any{moveTo, now, tid},
		})
		stmts = append(stmts, s.record("todo", tid, "project_id", moveTo)...)
	}
	stmts = append(stmts, mysqlite.Statement{
		SQL:  "UPDATE project SET deleted_at = ?, updated_at = ? WHERE id = ?",
		Args: []any{now, now, id},
	})
	stmts = append(stmts, s.record("project", id, "deleted_at", now)...)
	_, err = s.db.Transaction(ctx, stmts)
	return err
}

// RenameTag replaces a tag on every live todo, merging it with a tag of the
// new name that already exists.
func (s *Store) RenameTag(ctx context.Context, old, new string) error {
	rows, err := s.db.Query(ctx, "SELECT id, tags FROM todo WHERE deleted_at = 0")
	if err != nil {
		return err
	}
	now := time.Now().UnixMicro()
	stmts := make([]mysqlite.Statement, 0, len(rows.Values)*2)
	for _, r := range rows.Values {
		id := asString(r[0])
		tags := domain.SplitTags(asString(r[1]))
		changed := false
		for i, tag := range tags {
			if tag == old {
				tags[i] = new
				changed = true
			}
		}
		if !changed {
			continue
		}
		value := domain.JoinTags(domain.SplitTags(domain.JoinTags(tags)))
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "UPDATE todo SET tags = ?, updated_at = ? WHERE id = ?",
			Args: []any{value, now, id},
		})
		stmts = append(stmts, s.record("todo", id, "tags", value)...)
	}
	if len(stmts) == 0 {
		return nil
	}
	_, err = s.db.Transaction(ctx, stmts)
	return err
}

// DeleteTag removes a tag from every live todo.
func (s *Store) DeleteTag(ctx context.Context, tag string) error {
	rows, err := s.db.Query(ctx, "SELECT id, tags FROM todo WHERE deleted_at = 0")
	if err != nil {
		return err
	}
	now := time.Now().UnixMicro()
	stmts := make([]mysqlite.Statement, 0, len(rows.Values)*2)
	for _, r := range rows.Values {
		id := asString(r[0])
		tags := domain.SplitTags(asString(r[1]))
		kept := make([]string, 0, len(tags))
		for _, existing := range tags {
			if existing != tag {
				kept = append(kept, existing)
			}
		}
		if len(kept) == len(tags) {
			continue
		}
		value := domain.JoinTags(kept)
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "UPDATE todo SET tags = ?, updated_at = ? WHERE id = ?",
			Args: []any{value, now, id},
		})
		stmts = append(stmts, s.record("todo", id, "tags", value)...)
	}
	if len(stmts) == 0 {
		return nil
	}
	_, err = s.db.Transaction(ctx, stmts)
	return err
}

func (s *Store) ListTodos(ctx context.Context, projectID string) ([]domain.Todo, error) {
	rows, err := s.db.Query(ctx, `SELECT id, project_id, parent_id, rank, title, note_md, tags, status, priority,
		due_at, start_at, completed_at, archived_at, created_at, updated_at
		FROM todo WHERE project_id = ? AND deleted_at = 0 ORDER BY rank`, projectID)
	if err != nil {
		return nil, err
	}
	return scanTodos(rows), nil
}

func (s *Store) ListAllTodos(ctx context.Context) ([]domain.Todo, error) {
	rows, err := s.db.Query(ctx, `SELECT id, project_id, parent_id, rank, title, note_md, tags, status, priority,
		due_at, start_at, completed_at, archived_at, created_at, updated_at
		FROM todo WHERE deleted_at = 0 ORDER BY due_at, rank`)
	if err != nil {
		return nil, err
	}
	return scanTodos(rows), nil
}

func scanTodos(rows mysqlite.Rows) []domain.Todo {
	out := make([]domain.Todo, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, domain.Todo{
			ID: asString(r[0]), ProjectID: asString(r[1]), ParentID: asString(r[2]), Rank: asString(r[3]),
			Title: asString(r[4]), NoteMD: asString(r[5]), Tags: asString(r[6]), Status: int(asInt(r[7])), Priority: int(asInt(r[8])),
			DueAt: asInt(r[9]), StartAt: asInt(r[10]), CompletedAt: asInt(r[11]), ArchivedAt: asInt(r[12]),
			CreatedAt: asInt(r[13]), UpdatedAt: asInt(r[14]),
		})
	}
	return out
}

// SearchTodos returns todos whose title or note contains query, or that have a
// comment containing it. Matching is case-insensitive for ASCII.
func (s *Store) SearchTodos(ctx context.Context, query string) ([]domain.Todo, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}
	rows, err := s.db.Query(ctx, `SELECT t.id, t.project_id, t.parent_id, t.rank, t.title, t.note_md, t.tags, t.status, t.priority,
		t.due_at, t.start_at, t.completed_at, t.archived_at, t.created_at, t.updated_at
		FROM todo t
		WHERE t.deleted_at = 0 AND (
			instr(lower(t.title), lower(?)) > 0 OR
			instr(lower(t.note_md), lower(?)) > 0 OR
			instr(lower(t.tags), lower(?)) > 0 OR
			EXISTS (SELECT 1 FROM comment c WHERE c.todo_id = t.id AND c.deleted_at = 0
				AND instr(lower(c.body_md), lower(?)) > 0)
		)
		ORDER BY t.due_at, t.rank`, q, q, q, q)
	if err != nil {
		return nil, err
	}
	return scanTodos(rows), nil
}

func (s *Store) CreateTodo(ctx context.Context, projectID, parentID, title string) (domain.Todo, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return domain.Todo{}, errors.New("todo title is empty")
	}
	if parentID != "" {
		rows, err := s.db.Query(ctx, "SELECT project_id FROM todo WHERE id = ? AND deleted_at = 0", parentID)
		if err != nil {
			return domain.Todo{}, err
		}
		if len(rows.Values) == 0 {
			return domain.Todo{}, ErrNotFound
		}
		projectID = asString(rows.Values[0][0])
	}
	last, err := s.lastSiblingRank(ctx, projectID, parentID)
	if err != nil {
		return domain.Todo{}, err
	}
	now := time.Now().UnixMicro()
	t := domain.Todo{
		ID: domain.NewID(), ProjectID: projectID, ParentID: parentID,
		Rank: domain.RankAfter(last), Title: title, CreatedAt: now, UpdatedAt: now,
	}
	stmts := []mysqlite.Statement{{
		SQL: `INSERT INTO todo(id, project_id, parent_id, rank, title, note_md, created_at, updated_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
		Args: []any{t.ID, t.ProjectID, t.ParentID, t.Rank, t.Title, t.NoteMD, t.CreatedAt, t.UpdatedAt},
	}}
	stmts = append(stmts, s.record("todo", t.ID, "created", t)...)
	if _, err := s.db.Transaction(ctx, stmts); err != nil {
		return domain.Todo{}, err
	}
	return t, nil
}

func (s *Store) lastSiblingRank(ctx context.Context, projectID, parentID string) (string, error) {
	rows, err := s.db.Query(ctx, `SELECT COALESCE(MAX(rank), '') FROM todo
		WHERE project_id = ? AND parent_id = ? AND deleted_at = 0`, projectID, parentID)
	if err != nil {
		return "", err
	}
	if len(rows.Values) == 1 && len(rows.Values[0]) == 1 {
		return asString(rows.Values[0][0]), nil
	}
	return "", nil
}

var todoFields = map[string]string{
	"title":        "title",
	"note_md":      "note_md",
	"status":       "status",
	"priority":     "priority",
	"due_at":       "due_at",
	"start_at":     "start_at",
	"completed_at": "completed_at",
	"parent_id":    "parent_id",
	"rank":         "rank",
	"tags":         "tags",
}

func (s *Store) UpdateTodo(ctx context.Context, id, field string, value any) error {
	col, ok := todoFields[field]
	if !ok {
		return fmt.Errorf("unknown todo field %q", field)
	}
	stmts := []mysqlite.Statement{{
		SQL:  "UPDATE todo SET " + col + " = ?, updated_at = ? WHERE id = ?",
		Args: []any{value, time.Now().UnixMicro(), id},
	}}
	stmts = append(stmts, s.record("todo", id, field, value)...)
	_, err := s.db.Transaction(ctx, stmts)
	return err
}

// SetTodosDone sets status and completed_at for every id in a single
// transaction, so a parent and all of its descendants change together.
func (s *Store) SetTodosDone(ctx context.Context, ids []string, done bool) error {
	if len(ids) == 0 {
		return nil
	}
	now := time.Now().UnixMicro()
	status := 0
	var completedAt int64
	if done {
		status = 1
		completedAt = now
	}
	stmts := make([]mysqlite.Statement, 0, len(ids)*5)
	for _, id := range ids {
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "UPDATE todo SET status = ?, completed_at = ?, updated_at = ? WHERE id = ? AND deleted_at = 0",
			Args: []any{status, completedAt, now, id},
		})
		stmts = append(stmts, s.record("todo", id, "status", status)...)
		stmts = append(stmts, s.record("todo", id, "completed_at", completedAt)...)
	}
	_, err := s.db.Transaction(ctx, stmts)
	return err
}

func (s *Store) MoveTodo(ctx context.Context, id, parentID, rank string) error {
	now := time.Now().UnixMicro()
	stmts := []mysqlite.Statement{{
		SQL:  "UPDATE todo SET parent_id = ?, rank = ?, updated_at = ? WHERE id = ?",
		Args: []any{parentID, rank, now, id},
	}}
	stmts = append(stmts, s.record("todo", id, "parent_id", parentID)...)
	stmts = append(stmts, s.record("todo", id, "rank", rank)...)
	_, err := s.db.Transaction(ctx, stmts)
	return err
}

// ReparentTodo moves a todo under parentID, or to the top level of its
// project when parentID is empty. It appends the todo after its new siblings
// and moves its subtree to the parent's project. A todo cannot move under
// itself or one of its descendants.
func (s *Store) ReparentTodo(ctx context.Context, id, parentID string) error {
	if id == "" {
		return errors.New("todo id is empty")
	}
	rows, err := s.db.Query(ctx, "SELECT project_id FROM todo WHERE id = ? AND deleted_at = 0", id)
	if err != nil {
		return err
	}
	if len(rows.Values) == 0 {
		return ErrNotFound
	}
	projectID := asString(rows.Values[0][0])
	if parentID != "" {
		if parentID == id {
			return errors.New("todo cannot be its own parent")
		}
		prows, err := s.db.Query(ctx, "SELECT project_id FROM todo WHERE id = ? AND deleted_at = 0", parentID)
		if err != nil {
			return err
		}
		if len(prows.Values) == 0 {
			return ErrNotFound
		}
		cycle, err := s.db.Query(ctx, "WITH RECURSIVE tree(id) AS (SELECT id FROM todo WHERE id = ? UNION ALL SELECT t.id FROM todo t JOIN tree ON t.parent_id = tree.id) SELECT id FROM tree WHERE id = ?", id, parentID)
		if err != nil {
			return err
		}
		if len(cycle.Values) > 0 {
			return errors.New("todo cannot move under its descendant")
		}
		projectID = asString(prows.Values[0][0])
	}
	last, err := s.lastSiblingRank(ctx, projectID, parentID)
	if err != nil {
		return err
	}
	rank := domain.RankAfter(last)
	now := time.Now().UnixMicro()
	stmts := make([]mysqlite.Statement, 0, 8)
	if projectID != asString(rows.Values[0][0]) {
		tree, err := s.db.Query(ctx, "WITH RECURSIVE tree(id) AS (SELECT id FROM todo WHERE id = ? UNION ALL SELECT t.id FROM todo t JOIN tree ON t.parent_id = tree.id) SELECT id FROM tree", id)
		if err != nil {
			return err
		}
		for _, r := range tree.Values {
			rid := asString(r[0])
			stmts = append(stmts, mysqlite.Statement{
				SQL:  "UPDATE todo SET project_id = ?, updated_at = ? WHERE id = ?",
				Args: []any{projectID, now, rid},
			})
			stmts = append(stmts, s.record("todo", rid, "project_id", projectID)...)
		}
	}
	stmts = append(stmts, mysqlite.Statement{
		SQL:  "UPDATE todo SET parent_id = ?, rank = ?, updated_at = ? WHERE id = ?",
		Args: []any{parentID, rank, now, id},
	})
	stmts = append(stmts, s.record("todo", id, "parent_id", parentID)...)
	stmts = append(stmts, s.record("todo", id, "rank", rank)...)
	_, err = s.db.Transaction(ctx, stmts)
	return err
}

// MoveTodoBeside moves a todo next to targetID among its siblings, before
// or after it. The todo takes the target's parent and project, and its
// subtree moves with it. It refuses to move a todo beside itself or one of
// its descendants.
func (s *Store) MoveTodoBeside(ctx context.Context, id, targetID string, after bool) error {
	if id == "" || targetID == "" {
		return errors.New("todo id is empty")
	}
	if id == targetID {
		return nil
	}
	rows, err := s.db.Query(ctx, "SELECT project_id FROM todo WHERE id = ? AND deleted_at = 0", id)
	if err != nil {
		return err
	}
	if len(rows.Values) == 0 {
		return ErrNotFound
	}
	currentProject := asString(rows.Values[0][0])
	trows, err := s.db.Query(ctx, "SELECT project_id, parent_id, rank FROM todo WHERE id = ? AND deleted_at = 0", targetID)
	if err != nil {
		return err
	}
	if len(trows.Values) == 0 {
		return ErrNotFound
	}
	projectID := asString(trows.Values[0][0])
	parentID := asString(trows.Values[0][1])
	cycle, err := s.db.Query(ctx, "WITH RECURSIVE tree(id) AS (SELECT id FROM todo WHERE id = ? UNION ALL SELECT t.id FROM todo t JOIN tree ON t.parent_id = tree.id) SELECT id FROM tree WHERE id = ?", id, targetID)
	if err != nil {
		return err
	}
	if len(cycle.Values) > 0 {
		return errors.New("todo cannot move beside its descendant")
	}

	srows, err := s.db.Query(ctx, "SELECT id, rank FROM todo WHERE project_id = ? AND parent_id = ? AND deleted_at = 0 ORDER BY rank, id", projectID, parentID)
	if err != nil {
		return err
	}
	type sibling struct{ id, rank string }
	list := make([]sibling, 0, len(srows.Values))
	old := make(map[string]string, len(srows.Values))
	for _, r := range srows.Values {
		sid := asString(r[0])
		if sid == id {
			continue
		}
		s := sibling{id: sid, rank: asString(r[1])}
		list = append(list, s)
		old[s.id] = s.rank
	}
	at := -1
	for i := range list {
		if list[i].id == targetID {
			at = i
			break
		}
	}
	if at < 0 {
		return ErrNotFound
	}
	if after {
		at++
	}
	order := make([]string, 0, len(list)+1)
	for i, s := range list {
		if i == at {
			order = append(order, id)
		}
		order = append(order, s.id)
	}
	if at == len(list) {
		order = append(order, id)
	}

	lower, upper := "", ""
	if at > 0 {
		lower = list[at-1].rank
	}
	if at < len(list) {
		upper = list[at].rank
	}
	rank, ok := domain.RankBetween(lower, upper)
	ranked := map[string]string{id: rank}
	if !ok {
		last := ""
		for _, rid := range order {
			last = domain.RankAfter(last)
			ranked[rid] = last
		}
		rank = ranked[id]
	}

	now := time.Now().UnixMicro()
	stmts := make([]mysqlite.Statement, 0, len(list)*2+6)
	if projectID != currentProject {
		tree, err := s.db.Query(ctx, "WITH RECURSIVE tree(id) AS (SELECT id FROM todo WHERE id = ? UNION ALL SELECT t.id FROM todo t JOIN tree ON t.parent_id = tree.id) SELECT id FROM tree", id)
		if err != nil {
			return err
		}
		for _, r := range tree.Values {
			rid := asString(r[0])
			stmts = append(stmts, mysqlite.Statement{
				SQL:  "UPDATE todo SET project_id = ?, updated_at = ? WHERE id = ?",
				Args: []any{projectID, now, rid},
			})
			stmts = append(stmts, s.record("todo", rid, "project_id", projectID)...)
		}
	}
	stmts = append(stmts, mysqlite.Statement{
		SQL:  "UPDATE todo SET parent_id = ?, rank = ?, updated_at = ? WHERE id = ?",
		Args: []any{parentID, rank, now, id},
	})
	stmts = append(stmts, s.record("todo", id, "parent_id", parentID)...)
	stmts = append(stmts, s.record("todo", id, "rank", rank)...)
	if !ok {
		for _, sib := range list {
			next := ranked[sib.id]
			if next == "" || next == old[sib.id] {
				continue
			}
			stmts = append(stmts, mysqlite.Statement{
				SQL:  "UPDATE todo SET rank = ?, updated_at = ? WHERE id = ?",
				Args: []any{next, now, sib.id},
			})
			stmts = append(stmts, s.record("todo", sib.id, "rank", next)...)
		}
	}
	_, err = s.db.Transaction(ctx, stmts)
	return err
}

// MoveTodoToProject changes the project of a todo and its descendants, and
// detaches the todo from its parent so it becomes a root of the new project.
func (s *Store) MoveTodoToProject(ctx context.Context, id, projectID string) error {
	rows, err := s.db.Query(ctx, `WITH RECURSIVE tree(id) AS (
		SELECT id FROM todo WHERE id = ?
		UNION ALL
		SELECT t.id FROM todo t JOIN tree ON t.parent_id = tree.id
	) SELECT id FROM tree`, id)
	if err != nil {
		return err
	}
	now := time.Now().UnixMicro()
	stmts := make([]mysqlite.Statement, 0, len(rows.Values)*2+2)
	for _, r := range rows.Values {
		rid := asString(r[0])
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "UPDATE todo SET project_id = ?, updated_at = ? WHERE id = ?",
			Args: []any{projectID, now, rid},
		})
		stmts = append(stmts, s.record("todo", rid, "project_id", projectID)...)
	}
	stmts = append(stmts, mysqlite.Statement{
		SQL:  "UPDATE todo SET parent_id = '', updated_at = ? WHERE id = ?",
		Args: []any{now, id},
	})
	stmts = append(stmts, s.record("todo", id, "parent_id", "")...)
	_, err = s.db.Transaction(ctx, stmts)
	return err
}

func (s *Store) DeleteTodo(ctx context.Context, id string) error {
	_, err := s.DeleteTodoAt(ctx, id)
	return err
}

// DeleteTodoAt soft-deletes a todo and its live subtree and reminders. It
// returns the deleted_at marker so the caller can offer an undo that restores
// exactly this deletion.
func (s *Store) DeleteTodoAt(ctx context.Context, id string) (int64, error) {
	rows, err := s.db.Query(ctx, `WITH RECURSIVE tree(id) AS (
		SELECT id FROM todo WHERE id = ? AND deleted_at = 0
		UNION ALL
		SELECT t.id FROM todo t JOIN tree ON t.parent_id = tree.id AND t.deleted_at = 0
	) SELECT id FROM tree`, id)
	if err != nil {
		return 0, err
	}
	now := time.Now().UnixMicro()
	stmts := make([]mysqlite.Statement, 0, len(rows.Values)*2)
	for _, r := range rows.Values {
		rid := asString(r[0])
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "UPDATE todo SET deleted_at = ?, updated_at = ? WHERE id = ?",
			Args: []any{now, now, rid},
		})
		stmts = append(stmts, s.record("todo", rid, "deleted_at", now)...)
		rems, err := s.db.Query(ctx, "SELECT id FROM reminder WHERE todo_id = ? AND deleted_at = 0", rid)
		if err != nil {
			return 0, err
		}
		for _, rr := range rems.Values {
			reid := asString(rr[0])
			stmts = append(stmts, mysqlite.Statement{
				SQL:  "UPDATE reminder SET deleted_at = ?, updated_at = ?, enabled = 0 WHERE id = ?",
				Args: []any{now, now, reid},
			})
			stmts = append(stmts, s.record("reminder", reid, "deleted_at", now)...)
		}
	}
	if len(stmts) == 0 {
		return 0, ErrNotFound
	}
	if _, err := s.db.Transaction(ctx, stmts); err != nil {
		return 0, err
	}
	return now, nil
}

// RestoreTodo brings back the todos and reminders deleted with deletedAt.
func (s *Store) RestoreTodo(ctx context.Context, deletedAt int64) error {
	if deletedAt == 0 {
		return nil
	}
	todoRows, err := s.db.Query(ctx, "SELECT id FROM todo WHERE deleted_at = ?", deletedAt)
	if err != nil {
		return err
	}
	remRows, err := s.db.Query(ctx, "SELECT id FROM reminder WHERE deleted_at = ?", deletedAt)
	if err != nil {
		return err
	}
	now := time.Now().UnixMicro()
	stmts := make([]mysqlite.Statement, 0, len(todoRows.Values)*2+len(remRows.Values)*2)
	for _, r := range todoRows.Values {
		rid := asString(r[0])
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "UPDATE todo SET deleted_at = 0, updated_at = ? WHERE id = ?",
			Args: []any{now, rid},
		})
		stmts = append(stmts, s.record("todo", rid, "deleted_at", 0)...)
	}
	for _, r := range remRows.Values {
		reid := asString(r[0])
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "UPDATE reminder SET deleted_at = 0, enabled = 1, updated_at = ? WHERE id = ?",
			Args: []any{now, reid},
		})
		stmts = append(stmts, s.record("reminder", reid, "deleted_at", 0)...)
	}
	if len(stmts) == 0 {
		return nil
	}
	_, err = s.db.Transaction(ctx, stmts)
	return err
}

// ListAllComments returns every live comment, oldest first.
func (s *Store) ListAllComments(ctx context.Context) ([]domain.Comment, error) {
	rows, err := s.db.Query(ctx, `SELECT id, todo_id, body_md, pinned_at, created_at, updated_at
		FROM comment WHERE deleted_at = 0 ORDER BY todo_id, created_at`)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Comment, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, domain.Comment{
			ID: asString(r[0]), TodoID: asString(r[1]), BodyMD: asString(r[2]), PinnedAt: asInt(r[3]),
			CreatedAt: asInt(r[4]), UpdatedAt: asInt(r[5]),
		})
	}
	return out, nil
}

// ListOps returns the newest operations first, at most limit.
func (s *Store) ListOps(ctx context.Context, limit int) ([]domain.Op, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.Query(ctx, `SELECT id, device_id, entity, entity_id, field, value, hlc, created_at, server_seq, remote
		FROM op ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Op, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, domain.Op{
			ID: asString(r[0]), DeviceID: asString(r[1]), Entity: asString(r[2]), EntityID: asString(r[3]),
			Field: asString(r[4]), Value: asString(r[5]), HLC: asString(r[6]), CreatedAt: asInt(r[7]),
			ServerSeq: asInt(r[8]), Remote: asInt(r[9]) != 0,
		})
	}
	return out, nil
}

const syncCursorKey = "sync_cursor"

// PendingOps returns local operations the server has not accepted yet,
// oldest first, so a sync client can push them in order.
func (s *Store) PendingOps(ctx context.Context, limit int) ([]domain.Op, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(ctx, `SELECT id, device_id, entity, entity_id, field, value, hlc, created_at, server_seq, remote
		FROM op WHERE server_seq = 0 AND remote = 0 ORDER BY created_at, id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Op, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, domain.Op{
			ID: asString(r[0]), DeviceID: asString(r[1]), Entity: asString(r[2]), EntityID: asString(r[3]),
			Field: asString(r[4]), Value: asString(r[5]), HLC: asString(r[6]), CreatedAt: asInt(r[7]),
			ServerSeq: asInt(r[8]), Remote: asInt(r[9]) != 0,
		})
	}
	return out, nil
}

// PendingOpCount counts local operations the server has not accepted yet.
func (s *Store) PendingOpCount(ctx context.Context) (int, error) {
	rows, err := s.db.Query(ctx, "SELECT COUNT(*) FROM op WHERE server_seq = 0 AND remote = 0")
	if err != nil {
		return 0, err
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return 0, nil
	}
	return int(asInt(rows.Values[0][0])), nil
}

// AddRemoteOp stores an operation pulled from the server. It is kept out of
// the pending queue even when it had no server sequence from an older relay.
func (s *Store) AddRemoteOp(ctx context.Context, o domain.Op) error {
	if o.ID == "" {
		return errors.New("remote op has no id")
	}
	s.clock.Observe(o.HLC)
	_, err := s.db.Execute(ctx,
		"INSERT INTO op(id, device_id, entity, entity_id, field, value, hlc, server_seq, remote, created_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, 1, ?) ON CONFLICT(id) DO NOTHING",
		o.ID, o.DeviceID, o.Entity, o.EntityID, o.Field, o.Value, o.HLC, o.ServerSeq, o.CreatedAt)
	return err
}

// MarkOpPushed records the server's sequence for an op. It is the point at
// which a retried push is known to be safe.
func (s *Store) MarkOpPushed(ctx context.Context, id string, seq int64) error {
	if id == "" || seq <= 0 {
		return errors.New("invalid pushed op")
	}
	_, err := s.db.Execute(ctx, "UPDATE op SET server_seq = ? WHERE id = ?", seq, id)
	return err
}

// SyncCursor is the newest server sequence the local database has pulled.
func (s *Store) SyncCursor(ctx context.Context) (int64, error) {
	rows, err := s.db.Query(ctx, "SELECT value FROM meta WHERE key = ?", syncCursorKey)
	if err != nil {
		return 0, err
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return 0, nil
	}
	return asInt(rows.Values[0][0]), nil
}

// SetSyncCursor stores the newest server sequence pulled.
func (s *Store) SetSyncCursor(ctx context.Context, seq int64) error {
	if seq < 0 {
		return errors.New("negative sync cursor")
	}
	return s.SetMeta(ctx, syncCursorKey, strconv.FormatInt(seq, 10))
}

// BackupTo writes a consistent copy of the database to path. It checkpoints
// the write-ahead log first so the copy holds every committed write, then
// copies the file. An existing file at path is replaced.
// RebaseSync clears the operation log and field clocks, then records every
// live row as a creation. It lets the database move to a new relay without
// carrying the old server's history or cursor.
func (s *Store) RebaseSync(ctx context.Context) error {
	projects, err := s.ListProjects(ctx)
	if err != nil {
		return err
	}
	todos, err := s.ListAllTodos(ctx)
	if err != nil {
		return err
	}
	comments, err := s.ListAllComments(ctx)
	if err != nil {
		return err
	}
	reminders, err := s.ListReminders(ctx)
	if err != nil {
		return err
	}
	attachments, err := s.ListAttachments(ctx)
	if err != nil {
		return err
	}
	stmts := []mysqlite.Statement{
		{SQL: "DELETE FROM op"},
		{SQL: "DELETE FROM field_clock"},
		{SQL: "DELETE FROM conflict"},
		{SQL: "DELETE FROM meta WHERE key = 'sync_cursor'"},
	}
	for _, p := range projects {
		stmts = append(stmts, s.record("project", p.ID, "created", p)...)
	}
	for _, t := range todos {
		stmts = append(stmts, s.record("todo", t.ID, "created", t)...)
	}
	for _, c := range comments {
		stmts = append(stmts, s.record("comment", c.ID, "created", c)...)
	}
	for _, r := range reminders {
		stmts = append(stmts, s.record("reminder", r.ID, "created", r)...)
	}
	for _, a := range attachments {
		stmts = append(stmts, s.record("attachment", a.ID, "created", a)...)
	}
	_, err = s.db.Transaction(ctx, stmts)
	return err
}

// ReplaceAll clears the live data and writes the given rows in one
// transaction, preserving their ids, ranks and timestamps. Settings and the
// device's meta rows stay. It is used when a backup or export is restored.
func (s *Store) ReplaceAll(ctx context.Context, projects []domain.Project, todos []domain.Todo, comments []domain.Comment, reminders []domain.Reminder, attachments []domain.Attachment) error {
	stmts := []mysqlite.Statement{
		{SQL: "DELETE FROM comment"},
		{SQL: "DELETE FROM reminder"},
		{SQL: "DELETE FROM todo"},
		{SQL: "DELETE FROM project"},
		{SQL: "DELETE FROM attachment"},
		{SQL: "DELETE FROM op"},
		{SQL: "DELETE FROM field_clock"},
		{SQL: "DELETE FROM conflict"},
		{SQL: "DELETE FROM meta WHERE key = 'sync_cursor'"},
	}
	for _, p := range projects {
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "INSERT INTO project(id, name, color, rank, archived_at, created_at, updated_at, deleted_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?)",
			Args: []any{p.ID, p.Name, p.Color, p.Rank, p.ArchivedAt, p.CreatedAt, p.UpdatedAt, p.DeletedAt},
		})
	}
	for _, t := range todos {
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "INSERT INTO todo(id, project_id, parent_id, rank, title, note_md, tags, status, priority, due_at, start_at, completed_at, archived_at, created_at, updated_at, deleted_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			Args: []any{t.ID, t.ProjectID, t.ParentID, t.Rank, t.Title, t.NoteMD, t.Tags, t.Status, t.Priority, t.DueAt, t.StartAt, t.CompletedAt, t.ArchivedAt, t.CreatedAt, t.UpdatedAt, t.DeletedAt},
		})
	}
	for _, c := range comments {
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "INSERT INTO comment(id, todo_id, body_md, pinned_at, created_at, updated_at, deleted_at) VALUES(?, ?, ?, ?, ?, ?, ?)",
			Args: []any{c.ID, c.TodoID, c.BodyMD, c.PinnedAt, c.CreatedAt, c.UpdatedAt, c.DeletedAt},
		})
	}
	for _, r := range reminders {
		enabled := 0
		if r.Enabled {
			enabled = 1
		}
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "INSERT INTO reminder(id, todo_id, fire_at, timezone, rrule, channels, enabled, created_at, updated_at, deleted_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			Args: []any{r.ID, r.TodoID, r.FireAt, r.Timezone, r.RRule, r.Channels, enabled, r.CreatedAt, r.UpdatedAt, r.DeletedAt},
		})
	}
	for _, a := range attachments {
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "INSERT INTO attachment(id, sha256, mime, bytes, width, height, filename, created_at, deleted_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)",
			Args: []any{a.ID, a.Sha256, a.Mime, a.Bytes, a.Width, a.Height, a.Filename, a.CreatedAt, 0},
		})
	}
	_, err := s.db.Transaction(ctx, stmts)
	return err
}

func (s *Store) BackupTo(ctx context.Context, path string) error {
	if _, err := s.db.Execute(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return err
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Store) ListComments(ctx context.Context, todoID string) ([]domain.Comment, error) {
	rows, err := s.db.Query(ctx, `SELECT id, todo_id, body_md, pinned_at, created_at, updated_at
		FROM comment WHERE todo_id = ? AND deleted_at = 0
		ORDER BY (pinned_at > 0) DESC, pinned_at DESC, created_at`, todoID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Comment, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, domain.Comment{
			ID: asString(r[0]), TodoID: asString(r[1]), BodyMD: asString(r[2]), PinnedAt: asInt(r[3]),
			CreatedAt: asInt(r[4]), UpdatedAt: asInt(r[5]),
		})
	}
	return out, nil
}

func (s *Store) AddComment(ctx context.Context, todoID, bodyMD string) (domain.Comment, error) {
	bodyMD = strings.TrimSpace(bodyMD)
	if bodyMD == "" {
		return domain.Comment{}, errors.New("comment is empty")
	}
	now := time.Now().UnixMicro()
	c := domain.Comment{
		ID: domain.NewID(), TodoID: todoID, BodyMD: bodyMD,
		CreatedAt: now, UpdatedAt: now,
	}
	stmts := []mysqlite.Statement{{
		SQL:  "INSERT INTO comment(id, todo_id, body_md, pinned_at, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?)",
		Args: []any{c.ID, c.TodoID, c.BodyMD, c.PinnedAt, c.CreatedAt, c.UpdatedAt},
	}}
	stmts = append(stmts, s.record("comment", c.ID, "created", c)...)
	if _, err := s.db.Transaction(ctx, stmts); err != nil {
		return domain.Comment{}, err
	}
	return c, nil
}

// UpdateComment replaces a comment's body, keeping its creation time.
func (s *Store) UpdateComment(ctx context.Context, id, bodyMD string) error {
	bodyMD = strings.TrimSpace(bodyMD)
	if bodyMD == "" {
		return errors.New("comment is empty")
	}
	now := time.Now().UnixMicro()
	stmts := []mysqlite.Statement{{
		SQL:  "UPDATE comment SET body_md = ?, updated_at = ? WHERE id = ?",
		Args: []any{bodyMD, now, id},
	}}
	stmts = append(stmts, s.record("comment", id, "body_md", bodyMD)...)
	_, err := s.db.Transaction(ctx, stmts)
	return err
}

// SetCommentPinned sets or clears a comment's pin timestamp. A non-zero
// value pins the comment to the top; zero unpins it.
func (s *Store) SetCommentPinned(ctx context.Context, id string, pinnedAt int64) error {
	now := time.Now().UnixMicro()
	stmts := []mysqlite.Statement{{
		SQL:  "UPDATE comment SET pinned_at = ?, updated_at = ? WHERE id = ?",
		Args: []any{pinnedAt, now, id},
	}}
	stmts = append(stmts, s.record("comment", id, "pinned_at", pinnedAt)...)
	_, err := s.db.Transaction(ctx, stmts)
	return err
}

// ReorderPinnedComments sets the order of a todo's pinned comments, highest
// first. Pinned comments not named in ids keep their place after those named.
// The order is kept in pinned_at (larger sorts first), so it syncs through
// the existing pinned_at field.
func (s *Store) ReorderPinnedComments(ctx context.Context, todoID string, ids []string) error {
	rows, err := s.db.Query(ctx, `SELECT id, pinned_at FROM comment
		WHERE todo_id = ? AND deleted_at = 0 AND pinned_at > 0
		ORDER BY pinned_at DESC, created_at`, todoID)
	if err != nil {
		return err
	}
	if len(rows.Values) == 0 {
		return nil
	}
	pinned := make(map[string]int64, len(rows.Values))
	order := make([]string, 0, len(rows.Values))
	seen := make(map[string]bool, len(rows.Values))
	for _, r := range rows.Values {
		id := asString(r[0])
		pinned[id] = asInt(r[1])
	}
	for _, id := range ids {
		if _, ok := pinned[id]; ok && !seen[id] {
			seen[id] = true
			order = append(order, id)
		}
	}
	for _, r := range rows.Values {
		id := asString(r[0])
		if !seen[id] {
			seen[id] = true
			order = append(order, id)
		}
	}
	now := time.Now().UnixMicro()
	base := now
	for _, at := range pinned {
		if at > base {
			base = at
		}
	}
	stmts := make([]mysqlite.Statement, 0, len(order)*2)
	for i, id := range order {
		at := base - int64(i)
		if pinned[id] == at {
			continue
		}
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "UPDATE comment SET pinned_at = ?, updated_at = ? WHERE id = ?",
			Args: []any{at, now, id},
		})
		stmts = append(stmts, s.record("comment", id, "pinned_at", at)...)
	}
	if len(stmts) == 0 {
		return nil
	}
	_, err = s.db.Transaction(ctx, stmts)
	return err
}

// RestoreComment takes a comment back from deletion.
func (s *Store) RestoreComment(ctx context.Context, id string) error {
	now := time.Now().UnixMicro()
	stmts := []mysqlite.Statement{{
		SQL:  "UPDATE comment SET deleted_at = 0, updated_at = ? WHERE id = ?",
		Args: []any{now, id},
	}}
	stmts = append(stmts, s.record("comment", id, "deleted_at", 0)...)
	_, err := s.db.Transaction(ctx, stmts)
	return err
}

func (s *Store) DeleteComment(ctx context.Context, id string) error {
	now := time.Now().UnixMicro()
	stmts := []mysqlite.Statement{{
		SQL:  "UPDATE comment SET deleted_at = ?, updated_at = ? WHERE id = ?",
		Args: []any{now, now, id},
	}}
	stmts = append(stmts, s.record("comment", id, "deleted_at", now)...)
	_, err := s.db.Transaction(ctx, stmts)
	return err
}

// Changes counts local operations recorded since the store opened. Remote
// operations and sync bookkeeping do not change it.
func (s *Store) Changes() uint64 { return s.changes.Load() }

// SchemaVersion returns the database schema version.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	return s.schemaVersion(ctx)
}

// DataVersion returns SQLite's PRAGMA data_version, which changes when
// another connection commits to the same database file.
func (s *Store) DataVersion(ctx context.Context) (int64, error) {
	rows, err := s.db.Query(ctx, "PRAGMA data_version")
	if err != nil {
		return 0, err
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return 0, nil
	}
	return asInt(rows.Values[0][0]), nil
}

func (s *Store) record(entity, entityID, field string, value any) []mysqlite.Statement {
	s.changes.Add(1)
	hlc := s.clock.Now()
	b, _ := json.Marshal(value)
	now := time.Now().UnixMicro()
	return []mysqlite.Statement{
		{
			SQL:  "INSERT INTO op(id, device_id, entity, entity_id, field, value, hlc, created_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?)",
			Args: []any{domain.NewID(), s.device, entity, entityID, field, string(b), hlc, now},
		},
		{
			SQL:  "INSERT INTO field_clock(entity, entity_id, field, hlc) VALUES(?, ?, ?, ?) ON CONFLICT(entity, entity_id, field) DO UPDATE SET hlc = excluded.hlc",
			Args: []any{entity, entityID, field, hlc},
		},
	}
}

func asString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	case int64:
		return strconv.FormatInt(x, 10)
	default:
		return ""
	}
}

func asInt(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case float64:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	default:
		return 0
	}
}

func (s *Store) CreateAttachment(ctx context.Context, a domain.Attachment) error {
	stmts := []mysqlite.Statement{{
		SQL: `INSERT INTO attachment(id, sha256, mime, bytes, width, height, filename, created_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
		Args: []any{a.ID, a.Sha256, a.Mime, a.Bytes, a.Width, a.Height, a.Filename, a.CreatedAt},
	}}
	stmts = append(stmts, s.record("attachment", a.ID, "created", a)...)
	_, err := s.db.Transaction(ctx, stmts)
	return err
}

// ListAttachments returns the attachments not deleted, oldest first.
func (s *Store) ListAttachments(ctx context.Context) ([]domain.Attachment, error) {
	rows, err := s.db.Query(ctx, `SELECT id, sha256, mime, bytes, width, height, filename, created_at
		FROM attachment WHERE deleted_at = 0 ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Attachment, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, domain.Attachment{
			ID: asString(r[0]), Sha256: asString(r[1]), Mime: asString(r[2]),
			Bytes: asInt(r[3]), Width: int(asInt(r[4])), Height: int(asInt(r[5])),
			Filename: asString(r[6]), CreatedAt: asInt(r[7]),
		})
	}
	return out, nil
}

// DeleteAttachment removes an attachment's row. Its file goes when no row
// refers to it any more (see attachments.Service.Cleanup).
func (s *Store) DeleteAttachment(ctx context.Context, id string) error {
	_, err := s.db.Execute(ctx, "DELETE FROM attachment WHERE id = ?", id)
	return err
}

func (s *Store) GetAttachment(ctx context.Context, id string) (domain.Attachment, error) {
	rows, err := s.db.Query(ctx, `SELECT id, sha256, mime, bytes, width, height, filename, created_at
		FROM attachment WHERE id = ? AND deleted_at = 0`, id)
	if err != nil {
		return domain.Attachment{}, err
	}
	if len(rows.Values) == 0 {
		return domain.Attachment{}, ErrNotFound
	}
	r := rows.Values[0]
	return domain.Attachment{
		ID: asString(r[0]), Sha256: asString(r[1]), Mime: asString(r[2]), Bytes: asInt(r[3]),
		Width: int(asInt(r[4])), Height: int(asInt(r[5])), Filename: asString(r[6]), CreatedAt: asInt(r[7]),
	}, nil
}

func (s *Store) ListReminders(ctx context.Context) ([]domain.Reminder, error) {
	rows, err := s.db.Query(ctx, `SELECT id, todo_id, fire_at, timezone, rrule, channels, enabled, created_at, updated_at, deleted_at
		FROM reminder WHERE deleted_at = 0 ORDER BY fire_at`)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Reminder, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, domain.Reminder{
			ID: asString(r[0]), TodoID: asString(r[1]), FireAt: asInt(r[2]),
			Timezone: asString(r[3]), RRule: asString(r[4]), Channels: asString(r[5]),
			Enabled: asInt(r[6]) != 0, CreatedAt: asInt(r[7]), UpdatedAt: asInt(r[8]), DeletedAt: asInt(r[9]),
		})
	}
	return out, nil
}

func (s *Store) GetTodo(ctx context.Context, id string) (domain.Todo, error) {
	rows, err := s.db.Query(ctx, `SELECT id, project_id, parent_id, rank, title, note_md, tags, status, priority,
		due_at, start_at, completed_at, archived_at, created_at, updated_at
		FROM todo WHERE id = ? AND deleted_at = 0`, id)
	if err != nil {
		return domain.Todo{}, err
	}
	if len(rows.Values) == 0 {
		return domain.Todo{}, ErrNotFound
	}
	todos := scanTodos(rows)
	return todos[0], nil
}

func (s *Store) SetReminder(ctx context.Context, todoID string, fireAt int64, timezone, channels string) (domain.Reminder, error) {
	rows, err := s.db.Query(ctx, "SELECT id FROM reminder WHERE todo_id = ? AND deleted_at = 0 LIMIT 1", todoID)
	if err != nil {
		return domain.Reminder{}, err
	}
	now := time.Now().UnixMicro()
	if len(rows.Values) > 0 {
		id := asString(rows.Values[0][0])
		stmts := []mysqlite.Statement{{
			SQL:  "UPDATE reminder SET fire_at = ?, timezone = ?, channels = ?, enabled = 1, updated_at = ? WHERE id = ?",
			Args: []any{fireAt, timezone, channels, now, id},
		}}
		stmts = append(stmts, s.record("reminder", id, "fire_at", fireAt)...)
		stmts = append(stmts, s.record("reminder", id, "timezone", timezone)...)
		stmts = append(stmts, s.record("reminder", id, "channels", channels)...)
		if _, err := s.db.Transaction(ctx, stmts); err != nil {
			return domain.Reminder{}, err
		}
		return domain.Reminder{ID: id, TodoID: todoID, FireAt: fireAt, Timezone: timezone, Channels: channels, Enabled: true, UpdatedAt: now}, nil
	}
	r := domain.Reminder{
		ID: domain.NewID(), TodoID: todoID, FireAt: fireAt, Timezone: timezone,
		Channels: channels, Enabled: true, CreatedAt: now, UpdatedAt: now,
	}
	stmts := []mysqlite.Statement{{
		SQL:  "INSERT INTO reminder(id, todo_id, fire_at, timezone, channels, enabled, created_at, updated_at) VALUES(?, ?, ?, ?, ?, 1, ?, ?)",
		Args: []any{r.ID, r.TodoID, r.FireAt, r.Timezone, r.Channels, r.CreatedAt, r.UpdatedAt},
	}}
	stmts = append(stmts, s.record("reminder", r.ID, "created", r)...)
	if _, err := s.db.Transaction(ctx, stmts); err != nil {
		return domain.Reminder{}, err
	}
	return r, nil
}

func (s *Store) DeleteReminderForTodo(ctx context.Context, todoID string) error {
	rows, err := s.db.Query(ctx, "SELECT id FROM reminder WHERE todo_id = ? AND deleted_at = 0", todoID)
	if err != nil {
		return err
	}
	now := time.Now().UnixMicro()
	stmts := make([]mysqlite.Statement, 0, len(rows.Values)*2)
	for _, r := range rows.Values {
		id := asString(r[0])
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "UPDATE reminder SET deleted_at = ?, updated_at = ?, enabled = 0 WHERE id = ?",
			Args: []any{now, now, id},
		})
		stmts = append(stmts, s.record("reminder", id, "deleted_at", now)...)
	}
	if len(stmts) == 0 {
		return nil
	}
	_, err = s.db.Transaction(ctx, stmts)
	return err
}

func (s *Store) GetMeta(ctx context.Context, key string) (string, error) {
	rows, err := s.db.Query(ctx, "SELECT value FROM meta WHERE key = ?", key)
	if err != nil {
		return "", err
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 {
		return "", nil
	}
	return asString(rows.Values[0][0]), nil
}

func (s *Store) SetMeta(ctx context.Context, key, value string) error {
	_, err := s.db.Execute(ctx, "INSERT INTO meta(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", key, value)
	return err
}
