package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	mysqlite "github.com/egoist/mygo/plugins/sqlite"

	"github.com/arkurl/Mallowen/internal/domain"
	"github.com/arkurl/Mallowen/internal/op"
)

// Applied fields of an entity, as the op log names them. Creation is the
// special field "created", holding the whole entity.
var remoteFields = map[string]map[string]string{
	"project": {
		"name": "name", "color": "color", "rank": "rank",
		"archived_at": "archived_at", "deleted_at": "deleted_at",
	},
	"todo": {
		"title": "title", "note_md": "note_md", "tags": "tags",
		"status": "status", "priority": "priority", "due_at": "due_at",
		"start_at": "start_at", "completed_at": "completed_at",
		"parent_id": "parent_id", "rank": "rank", "project_id": "project_id",
		"archived_at": "archived_at", "deleted_at": "deleted_at",
	},
	"comment": {
		"body_md": "body_md", "pinned_at": "pinned_at", "deleted_at": "deleted_at",
	},
	"reminder": {
		"fire_at": "fire_at", "timezone": "timezone", "channels": "channels",
		"deleted_at": "deleted_at",
	},
}

var remoteTextFields = map[string]bool{
	"name": true, "color": true, "rank": true, "title": true, "note_md": true,
	"tags": true, "parent_id": true, "project_id": true, "body_md": true,
	"timezone": true, "channels": true,
}

// conflictFields are the user-visible fields worth showing when two devices
// overwrite each other. Internal ordering and lifecycle fields are skipped.
var conflictFields = map[string]bool{
	"name": true, "color": true, "title": true, "note_md": true, "tags": true,
	"status": true, "priority": true, "due_at": true, "start_at": true,
	"body_md": true, "fire_at": true, "timezone": true, "channels": true,
}

// ApplyRemoteOps applies a pulled batch with field-level LWW. Stale operations
// are ignored; accepted ones update their entity, field clock and remote op
// log in one transaction. When an incoming operation disagrees with the
// stored value of a visible field, a conflict row records both versions.
func (s *Store) ApplyRemoteOps(ctx context.Context, ops []domain.Op) error {
	if len(ops) == 0 {
		return nil
	}
	clocks := make(map[string]string)
	values := make(map[string]string)
	valueLoaded := make(map[string]bool)
	stmts := make([]mysqlite.Statement, 0, len(ops)*4)
	for _, o := range ops {
		if o.ID == "" {
			return fmt.Errorf("remote op has no id")
		}
		s.clock.Observe(o.HLC)
		key := o.Entity + "\x00" + o.EntityID + "\x00" + o.Field
		current, ok := clocks[key]
		if !ok {
			rows, err := s.db.Query(ctx, "SELECT hlc FROM field_clock WHERE entity = ? AND entity_id = ? AND field = ?", o.Entity, o.EntityID, o.Field)
			if err != nil {
				return err
			}
			if len(rows.Values) == 1 && len(rows.Values[0]) == 1 {
				current = asString(rows.Values[0][0])
			}
			clocks[key] = current
		}
		if current != "" {
			cmp := op.Compare(current, o.HLC)
			if cmp == 0 {
				continue
			}
			if _, syncable := remoteFields[o.Entity][o.Field]; syncable && conflictFields[o.Field] {
				if !valueLoaded[key] {
					val, found, err := s.currentFieldValue(ctx, o.Entity, o.EntityID, o.Field)
					if err != nil {
						return err
					}
					if found {
						values[key] = val
					}
					valueLoaded[key] = found
				}
				if valueLoaded[key] && !sameFieldValue(o.Field, values[key], o.Value) {
					kept, other := values[key], o.Value
					keptHLC, otherHLC := current, o.HLC
					if cmp < 0 {
						kept, other = o.Value, values[key]
						keptHLC, otherHLC = o.HLC, current
					}
					stmts = append(stmts, mysqlite.Statement{
						SQL: `INSERT OR IGNORE INTO conflict(id, entity, entity_id, field, kept_value, other_value, kept_hlc, other_hlc, created_at, dismissed_at)
							VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, 0)`,
						Args: []any{domain.NewID(), o.Entity, o.EntityID, o.Field, kept, other, keptHLC, otherHLC, time.Now().UnixMicro()},
					})
				}
			}
			if cmp > 0 {
				continue
			}
		}
		var entityStmts []mysqlite.Statement
		var err error
		if o.Field == "created" {
			entityStmts, err = createdStatements(o)
		} else {
			entityStmts, err = changedStatements(o)
		}
		if err != nil {
			return err
		}
		if len(entityStmts) == 0 {
			continue
		}
		stmts = append(stmts, entityStmts...)
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "INSERT INTO op(id, device_id, entity, entity_id, field, value, hlc, server_seq, remote, created_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, 1, ?) ON CONFLICT(id) DO NOTHING",
			Args: []any{o.ID, o.DeviceID, o.Entity, o.EntityID, o.Field, o.Value, o.HLC, o.ServerSeq, o.CreatedAt},
		})
		stmts = append(stmts, mysqlite.Statement{
			SQL:  "INSERT INTO field_clock(entity, entity_id, field, hlc) VALUES(?, ?, ?, ?) ON CONFLICT(entity, entity_id, field) DO UPDATE SET hlc = excluded.hlc",
			Args: []any{o.Entity, o.EntityID, o.Field, o.HLC},
		})
		clocks[key] = o.HLC
		values[key] = o.Value
		valueLoaded[key] = true
	}
	if len(stmts) == 0 {
		return nil
	}
	_, err := s.db.Transaction(ctx, stmts)
	return err
}

// currentFieldValue reads a stored field as the same JSON value an operation
// carries, so incoming and stored values can be compared directly.
func (s *Store) currentFieldValue(ctx context.Context, entity, entityID, field string) (string, bool, error) {
	col, ok := remoteFields[entity][field]
	if !ok {
		return "", false, nil
	}
	rows, err := s.db.Query(ctx, "SELECT "+col+" FROM "+entity+" WHERE id = ?", entityID)
	if err != nil {
		return "", false, err
	}
	if len(rows.Values) != 1 || len(rows.Values[0]) != 1 {
		return "", false, nil
	}
	var raw []byte
	if remoteTextFields[field] {
		raw, err = json.Marshal(asString(rows.Values[0][0]))
	} else {
		raw, err = json.Marshal(asInt(rows.Values[0][0]))
	}
	if err != nil {
		return "", false, err
	}
	return string(raw), true, nil
}

func decodeFieldValue(field, raw string) (any, bool) {
	if remoteTextFields[field] {
		var text string
		if err := json.Unmarshal([]byte(raw), &text); err != nil {
			return nil, false
		}
		return text, true
	}
	var number int64
	if err := json.Unmarshal([]byte(raw), &number); err != nil {
		return nil, false
	}
	return number, true
}

func sameFieldValue(field, a, b string) bool {
	va, okA := decodeFieldValue(field, a)
	vb, okB := decodeFieldValue(field, b)
	if !okA || !okB {
		return a == b
	}
	return va == vb
}

func createdStatements(o domain.Op) ([]mysqlite.Statement, error) {
	var stmt mysqlite.Statement
	switch o.Entity {
	case "project":
		var p domain.Project
		if err := json.Unmarshal([]byte(o.Value), &p); err != nil {
			return nil, err
		}
		if p.ID == "" {
			p.ID = o.EntityID
		}
		stmt = mysqlite.Statement{
			SQL:  "INSERT INTO project(id, name, color, rank, archived_at, created_at, updated_at, deleted_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO NOTHING",
			Args: []any{p.ID, p.Name, p.Color, p.Rank, p.ArchivedAt, p.CreatedAt, p.UpdatedAt, p.DeletedAt},
		}
	case "todo":
		var t domain.Todo
		if err := json.Unmarshal([]byte(o.Value), &t); err != nil {
			return nil, err
		}
		if t.ID == "" {
			t.ID = o.EntityID
		}
		stmt = mysqlite.Statement{
			SQL:  "INSERT INTO todo(id, project_id, parent_id, rank, title, note_md, tags, status, priority, due_at, start_at, completed_at, archived_at, created_at, updated_at, deleted_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO NOTHING",
			Args: []any{t.ID, t.ProjectID, t.ParentID, t.Rank, t.Title, t.NoteMD, t.Tags, t.Status, t.Priority, t.DueAt, t.StartAt, t.CompletedAt, t.ArchivedAt, t.CreatedAt, t.UpdatedAt, t.DeletedAt},
		}
	case "comment":
		var c domain.Comment
		if err := json.Unmarshal([]byte(o.Value), &c); err != nil {
			return nil, err
		}
		if c.ID == "" {
			c.ID = o.EntityID
		}
		stmt = mysqlite.Statement{
			SQL:  "INSERT INTO comment(id, todo_id, body_md, pinned_at, created_at, updated_at, deleted_at) VALUES(?, ?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO NOTHING",
			Args: []any{c.ID, c.TodoID, c.BodyMD, c.PinnedAt, c.CreatedAt, c.UpdatedAt, c.DeletedAt},
		}
	case "reminder":
		var r domain.Reminder
		if err := json.Unmarshal([]byte(o.Value), &r); err != nil {
			return nil, err
		}
		if r.ID == "" {
			r.ID = o.EntityID
		}
		enabled := 0
		if r.Enabled {
			enabled = 1
		}
		stmt = mysqlite.Statement{
			SQL:  "INSERT INTO reminder(id, todo_id, fire_at, timezone, rrule, channels, enabled, created_at, updated_at, deleted_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO NOTHING",
			Args: []any{r.ID, r.TodoID, r.FireAt, r.Timezone, r.RRule, r.Channels, enabled, r.CreatedAt, r.UpdatedAt, r.DeletedAt},
		}
	case "attachment":
		var a domain.Attachment
		if err := json.Unmarshal([]byte(o.Value), &a); err != nil {
			return nil, err
		}
		if a.ID == "" {
			a.ID = o.EntityID
		}
		stmt = mysqlite.Statement{
			SQL:  "INSERT INTO attachment(id, sha256, mime, bytes, width, height, filename, created_at, deleted_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, 0) ON CONFLICT(id) DO NOTHING",
			Args: []any{a.ID, a.Sha256, a.Mime, a.Bytes, a.Width, a.Height, a.Filename, a.CreatedAt},
		}
	default:
		return nil, nil
	}
	return []mysqlite.Statement{stmt}, nil
}

func changedStatements(o domain.Op) ([]mysqlite.Statement, error) {
	fields, ok := remoteFields[o.Entity]
	if !ok {
		return nil, nil
	}
	col, ok := fields[o.Field]
	if !ok {
		return nil, nil
	}
	var value any
	if remoteTextFields[o.Field] {
		var text string
		if err := json.Unmarshal([]byte(o.Value), &text); err != nil {
			return nil, err
		}
		value = text
	} else {
		var number int64
		if err := json.Unmarshal([]byte(o.Value), &number); err != nil {
			return nil, err
		}
		value = number
	}
	now := time.Now().UnixMicro()
	if o.Entity == "reminder" && o.Field == "deleted_at" {
		return []mysqlite.Statement{{
			SQL:  "UPDATE reminder SET deleted_at = ?, enabled = 0, updated_at = ? WHERE id = ?",
			Args: []any{value, now, o.EntityID},
		}}, nil
	}
	return []mysqlite.Statement{{
		SQL:  "UPDATE " + o.Entity + " SET " + col + " = ?, updated_at = ? WHERE id = ?",
		Args: []any{value, now, o.EntityID},
	}}, nil
}
