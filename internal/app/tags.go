package app

import (
	"context"
	"errors"
	"sort"

	"github.com/arkurl/Mallowen/internal/domain"
)

func normalizeTag(name string) string {
	tags := domain.SplitTags(name)
	if len(tags) == 0 {
		return ""
	}
	return tags[0]
}

// SetTags replaces a todo's tags, normalizing them first.
func (a *App) SetTags(ctx context.Context, todoID string, tags []string) error {
	normalized := domain.SplitTags(domain.JoinTags(tags))
	if err := a.store.UpdateTodo(ctx, todoID, "tags", domain.JoinTags(normalized)); err != nil {
		return err
	}
	a.Status = "status.tags_saved"
	return a.Reload(ctx)
}

// Tags returns every tag in the app's order: the saved order first, then
// tags found on todos that are not in it, most used first.
func (a *App) Tags() []string {
	counts := make(map[string]int)
	for _, t := range a.AllTodos {
		if t.DeletedAt != 0 {
			continue
		}
		for _, tag := range domain.SplitTags(t.Tags) {
			counts[tag]++
		}
	}
	seen := make(map[string]bool)
	out := make([]string, 0, len(counts)+len(a.Settings.TagOrder))
	for _, tag := range a.Settings.TagOrder {
		tag = normalizeTag(tag)
		if tag == "" || seen[tag] {
			continue
		}
		seen[tag] = true
		out = append(out, tag)
	}
	rest := make([]string, 0, len(counts))
	for tag := range counts {
		if !seen[tag] {
			rest = append(rest, tag)
		}
	}
	sort.Slice(rest, func(i, j int) bool {
		if counts[rest[i]] != counts[rest[j]] {
			return counts[rest[i]] > counts[rest[j]]
		}
		return rest[i] < rest[j]
	})
	return append(out, rest...)
}

// TagCount returns how many tasks carry a tag.
func (a *App) TagCount(name string) int {
	n := 0
	for _, t := range a.AllTodos {
		if t.DeletedAt != 0 {
			continue
		}
		for _, tag := range domain.SplitTags(t.Tags) {
			if tag == name {
				n++
				break
			}
		}
	}
	return n
}

// AddTag adds a tag to the order and the pickers, without using it on a
// task yet.
func (a *App) AddTag(ctx context.Context, name string) error {
	tag := normalizeTag(name)
	if tag == "" {
		return errors.New("tag name is empty")
	}
	for _, existing := range a.Tags() {
		if existing == tag {
			return nil
		}
	}
	order := append(a.Tags(), tag)
	s := a.Settings
	s.TagOrder = order
	a.Settings = s
	a.Status = "status.tag_added"
	return a.UpdateSettings(ctx, s)
}

// RenameTag renames a tag on every task. Renaming it to an existing tag
// merges the two.
func (a *App) RenameTag(ctx context.Context, old, new string) error {
	old, new = normalizeTag(old), normalizeTag(new)
	if old == "" || new == "" {
		return errors.New("tag name is empty")
	}
	if old == new {
		return nil
	}
	if err := a.store.RenameTag(ctx, old, new); err != nil {
		return err
	}
	seen := make(map[string]bool)
	order := make([]string, 0, len(a.Settings.TagOrder)+1)
	for _, tag := range a.Tags() {
		if tag == old {
			tag = new
		}
		if tag == "" || seen[tag] {
			continue
		}
		seen[tag] = true
		order = append(order, tag)
	}
	s := a.Settings
	s.TagOrder = order
	a.Settings = s
	a.Status = "status.tag_renamed"
	return a.UpdateSettings(ctx, s)
}

// DeleteTag removes a tag from every task and from the order.
func (a *App) DeleteTag(ctx context.Context, name string) error {
	tag := normalizeTag(name)
	if tag == "" {
		return errors.New("tag name is empty")
	}
	if err := a.store.DeleteTag(ctx, tag); err != nil {
		return err
	}
	order := make([]string, 0, len(a.Settings.TagOrder))
	for _, existing := range a.Tags() {
		if existing != tag {
			order = append(order, existing)
		}
	}
	s := a.Settings
	s.TagOrder = order
	a.Settings = s
	a.Status = "status.tag_deleted"
	return a.UpdateSettings(ctx, s)
}

// MoveTag swaps a tag with its neighbor in the app's tag order.
func (a *App) MoveTag(ctx context.Context, name string, delta int) error {
	if delta == 0 {
		return nil
	}
	tags := a.Tags()
	idx := -1
	for i, tag := range tags {
		if tag == name {
			idx = i
			break
		}
	}
	if idx < 0 {
		return errors.New("unknown tag")
	}
	target := idx + delta
	if target < 0 || target >= len(tags) {
		return nil
	}
	tags[idx], tags[target] = tags[target], tags[idx]
	s := a.Settings
	s.TagOrder = tags
	a.Settings = s
	a.Status = "status.tag_moved"
	return a.UpdateSettings(ctx, s)
}
