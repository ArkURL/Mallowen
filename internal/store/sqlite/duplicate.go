package sqlite

import (
	"context"
	"sort"
	"time"

	mysqlite "github.com/egoist/mygo/plugins/sqlite"

	"github.com/arkurl/Mallowen/internal/domain"
)

type duplicateSource struct {
	id       string
	parentID string
	rank     string
	title    string
	noteMD   string
	tags     string
	priority int
	dueAt    int64
	startAt  int64
}

// DuplicateTodo copies a todo, its live subtree, notes, tags, priority,
// dates and comments. The copy gets new ids (so every row syncs as a new
// entity), starts open regardless of the original's completed state, and is
// placed directly after the original among its siblings. Reminders are not
// copied, so duplicating does not schedule a second notification.
func (s *Store) DuplicateTodo(ctx context.Context, id string) (string, error) {
	rows, err := s.db.Query(ctx, `SELECT project_id, parent_id, rank, title, note_md, tags, priority, due_at, start_at
		FROM todo WHERE id = ? AND deleted_at = 0`, id)
	if err != nil {
		return "", err
	}
	if len(rows.Values) == 0 {
		return "", ErrNotFound
	}
	r := rows.Values[0]
	projectID := asString(r[0])
	parentID := asString(r[1])
	srcRank := asString(r[2])

	// Find the sibling order around the original so the copy can sit right
	// after it.
	srows, err := s.db.Query(ctx, `SELECT id, rank FROM todo
		WHERE project_id = ? AND parent_id = ? AND deleted_at = 0
		ORDER BY rank, id`, projectID, parentID)
	if err != nil {
		return "", err
	}
	type sibling struct{ id, rank string }
	list := make([]sibling, 0, len(srows.Values))
	at := -1
	for _, sr := range srows.Values {
		sib := sibling{id: asString(sr[0]), rank: asString(sr[1])}
		if sib.id == id {
			at = len(list)
		}
		list = append(list, sib)
	}
	if at < 0 {
		return "", ErrNotFound
	}
	newRootID := domain.NewID()
	var upper string
	if at+1 < len(list) {
		upper = list[at+1].rank
	}
	rootRank, ok := domain.RankBetween(srcRank, upper)
	var rebalanced map[string]string
	if !ok {
		// No gap between the original and its next sibling: renumber the
		// siblings with the copy inserted after the original.
		order := make([]string, 0, len(list)+1)
		for i, sib := range list {
			order = append(order, sib.id)
			if i == at {
				order = append(order, newRootID)
			}
		}
		rebalanced = make(map[string]string, len(order))
		last := ""
		for _, oid := range order {
			last = domain.RankAfter(last)
			rebalanced[oid] = last
		}
		rootRank = rebalanced[newRootID]
	}

	trows, err := s.db.Query(ctx, `WITH RECURSIVE tree(id) AS (
		SELECT id FROM todo WHERE id = ? AND deleted_at = 0
		UNION ALL
		SELECT t.id FROM todo t JOIN tree ON t.parent_id = tree.id AND t.deleted_at = 0
	) SELECT id, parent_id, rank, title, note_md, tags, priority, due_at, start_at
	FROM todo WHERE id IN (SELECT id FROM tree)`, id)
	if err != nil {
		return "", err
	}
	sources := make(map[string]duplicateSource, len(trows.Values))
	children := make(map[string][]duplicateSource)
	for _, tr := range trows.Values {
		src := duplicateSource{
			id: asString(tr[0]), parentID: asString(tr[1]), rank: asString(tr[2]),
			title: asString(tr[3]), noteMD: asString(tr[4]), tags: asString(tr[5]),
			priority: int(asInt(tr[6])), dueAt: asInt(tr[7]), startAt: asInt(tr[8]),
		}
		sources[src.id] = src
		if src.parentID != "" {
			children[src.parentID] = append(children[src.parentID], src)
		}
	}
	for parent := range children {
		kids := children[parent]
		sort.SliceStable(kids, func(i, j int) bool {
			if kids[i].rank != kids[j].rank {
				return kids[i].rank < kids[j].rank
			}
			return kids[i].id < kids[j].id
		})
		children[parent] = kids
	}
	rootSrc, ok := sources[id]
	if !ok {
		return "", ErrNotFound
	}

	now := time.Now().UnixMicro()
	stmts := make([]mysqlite.Statement, 0, len(sources)*3)
	if rebalanced != nil {
		for _, sib := range list {
			next := rebalanced[sib.id]
			if next == "" || next == sib.rank {
				continue
			}
			stmts = append(stmts, mysqlite.Statement{
				SQL:  "UPDATE todo SET rank = ?, updated_at = ? WHERE id = ?",
				Args: []any{next, now, sib.id},
			})
			stmts = append(stmts, s.record("todo", sib.id, "rank", next)...)
		}
	}

	var walk func(src duplicateSource, newID, newParent, rank string) error
	walk = func(src duplicateSource, newID, newParent, rank string) error {
		nt := domain.Todo{
			ID: newID, ProjectID: projectID, ParentID: newParent, Rank: rank,
			Title: src.title, NoteMD: src.noteMD, Tags: src.tags,
			Status: 0, Priority: src.priority, DueAt: src.dueAt, StartAt: src.startAt,
			CreatedAt: now, UpdatedAt: now,
		}
		stmts = append(stmts, mysqlite.Statement{
			SQL: `INSERT INTO todo(id, project_id, parent_id, rank, title, note_md, tags, status, priority,
				due_at, start_at, completed_at, archived_at, created_at, updated_at)
				VALUES(?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, 0, 0, ?, ?)`,
			Args: []any{nt.ID, nt.ProjectID, nt.ParentID, nt.Rank, nt.Title, nt.NoteMD, nt.Tags,
				nt.Priority, nt.DueAt, nt.StartAt, nt.CreatedAt, nt.UpdatedAt},
		})
		stmts = append(stmts, s.record("todo", newID, "created", nt)...)

		crows, err := s.db.Query(ctx, `SELECT id, body_md, pinned_at FROM comment
			WHERE todo_id = ? AND deleted_at = 0 ORDER BY created_at, id`, src.id)
		if err != nil {
			return err
		}
		for _, cr := range crows.Values {
			nc := domain.Comment{
				ID: domain.NewID(), TodoID: newID, BodyMD: asString(cr[1]),
				PinnedAt: asInt(cr[2]), CreatedAt: now, UpdatedAt: now,
			}
			stmts = append(stmts, mysqlite.Statement{
				SQL:  "INSERT INTO comment(id, todo_id, body_md, pinned_at, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?)",
				Args: []any{nc.ID, nc.TodoID, nc.BodyMD, nc.PinnedAt, nc.CreatedAt, nc.UpdatedAt},
			})
			stmts = append(stmts, s.record("comment", nc.ID, "created", nc)...)
		}

		last := ""
		for _, child := range children[src.id] {
			last = domain.RankAfter(last)
			if err := walk(child, domain.NewID(), newID, last); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(rootSrc, newRootID, parentID, rootRank); err != nil {
		return "", err
	}
	if _, err := s.db.Transaction(ctx, stmts); err != nil {
		return "", err
	}
	return newRootID, nil
}
