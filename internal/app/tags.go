package app

import (
	"context"

	"github.com/arkurl/Mallowen/internal/domain"
)

// SetTags replaces a todo's tags, normalizing them first.
func (a *App) SetTags(ctx context.Context, todoID string, tags []string) error {
	normalized := domain.SplitTags(domain.JoinTags(tags))
	if err := a.store.UpdateTodo(ctx, todoID, "tags", domain.JoinTags(normalized)); err != nil {
		return err
	}
	a.Status = "status.tags_saved"
	return a.Reload(ctx)
}
