package sqlite

import (
	"context"
	"time"

	"github.com/arkurl/Mallowen/internal/domain"
)

// ListConflicts returns unresolved field conflicts, newest first.
func (s *Store) ListConflicts(ctx context.Context) ([]domain.Conflict, error) {
	rows, err := s.db.Query(ctx, `SELECT id, entity, entity_id, field, kept_value, other_value, kept_hlc, other_hlc, created_at, dismissed_at
		FROM conflict WHERE dismissed_at = 0 ORDER BY created_at DESC, id`)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Conflict, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, conflictFromRow(r))
	}
	return out, nil
}

// ConflictsFor returns unresolved conflicts for one entity.
func (s *Store) ConflictsFor(ctx context.Context, entity, entityID string) ([]domain.Conflict, error) {
	rows, err := s.db.Query(ctx, `SELECT id, entity, entity_id, field, kept_value, other_value, kept_hlc, other_hlc, created_at, dismissed_at
		FROM conflict WHERE entity = ? AND entity_id = ? AND dismissed_at = 0 ORDER BY created_at DESC, id`, entity, entityID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Conflict, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, conflictFromRow(r))
	}
	return out, nil
}

// DismissConflict hides a conflict from the UI.
func (s *Store) DismissConflict(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	_, err := s.db.Execute(ctx, "UPDATE conflict SET dismissed_at = ? WHERE id = ? AND dismissed_at = 0", time.Now().UnixMicro(), id)
	return err
}

func conflictFromRow(r []any) domain.Conflict {
	return domain.Conflict{
		ID: asString(r[0]), Entity: asString(r[1]), EntityID: asString(r[2]), Field: asString(r[3]),
		KeptValue: asString(r[4]), OtherValue: asString(r[5]),
		KeptHLC: asString(r[6]), OtherHLC: asString(r[7]),
		CreatedAt: asInt(r[8]), DismissedAt: asInt(r[9]),
	}
}
