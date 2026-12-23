package main

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"

	"github.com/arkurl/Mallowen/internal/domain"
)

// Todo priorities, as stored in todo.priority.
const (
	priorityNone   = 0
	priorityLow    = 1
	priorityMedium = 2
	priorityHigh   = 3
)

func priorityValues() []int {
	return []int{priorityNone, priorityLow, priorityMedium, priorityHigh}
}

func (u *uiApp) priorityLabel(p int) string {
	switch p {
	case priorityLow:
		return u.t("app.priority_low")
	case priorityMedium:
		return u.t("app.priority_medium")
	case priorityHigh:
		return u.t("app.priority_high")
	default:
		return u.t("app.priority_none")
	}
}

func priorityColor(c *ui.Context, p int) ui.Color {
	switch p {
	case priorityHigh:
		return c.Theme().Danger
	case priorityMedium:
		return warningColor(c)
	default:
		return c.Theme().TextMuted
	}
}

// priorityChip is the small flag badge a row shows for a prioritized todo.
func (u *uiApp) priorityChip(c *ui.Context, p int) ui.Element {
	color := priorityColor(c, p)
	row := ui.Row(c).Height(20).Padding(0, 6).Gap(4).Radius(5).Background(color.Alpha(0.12))
	row.Children(func() {
		components.Icon(c, lucide.Flag).Size(10, 10).TextColor(color)
		ui.Text(c, u.priorityLabel(p)).FontSize(9.5).TextColor(color)
	})
	return row
}

// prioritySelect is the detail panel's priority dropdown.
func (u *uiApp) prioritySelect(c *ui.Context, t *domain.Todo) {
	values := priorityValues()
	names := make([]string, len(values))
	selected := u.priorityLabel(t.Priority)
	for i, p := range values {
		names[i] = u.priorityLabel(p)
	}
	iconColor := c.Theme().TextMuted
	if t.Priority > 0 {
		iconColor = priorityColor(c, t.Priority)
	}
	ui.Row(c).Gap(6).AlignSelf(ui.Stretch).AlignItems(ui.Center).Children(func() {
		components.Icon(c, lucide.Flag).Size(13, 13).TextColor(iconColor)
		sel := ui.Select(c, &selected, names).Grow(1).Label(u.t("app.priority"))
		if sel.Changed() {
			for i, name := range names {
				if name != selected {
					continue
				}
				if err := u.app.SetPriority(context.Background(), t.ID, values[i]); err != nil {
					u.fail(err)
				}
				break
			}
		}
	})
}

// prioritySubmenu adds the priority choices to a todo's context menu.
func (u *uiApp) prioritySubmenu(m *ui.Menu, t domain.Todo) {
	m.Submenu(u.t("app.priority"), func(sub *ui.Menu) {
		for _, p := range []int{priorityHigh, priorityMedium, priorityLow, priorityNone} {
			p := p
			if sub.Item(u.priorityLabel(p)).ID(fmt.Sprintf("priority-%d", p)).Radio(t.Priority == p).Chosen() {
				if err := u.app.SetPriority(context.Background(), t.ID, p); err != nil {
					u.fail(err)
				}
			}
		}
	})
}
