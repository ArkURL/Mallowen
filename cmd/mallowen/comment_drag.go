//go:build darwin || windows || linux

package main

import (
	"context"
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/internal/domain"
)

// commentDrag is a pinned comment dragged to reorder the pinned comments.
type commentDrag struct {
	ID string
}

const (
	commentMoveDuration = 220 * time.Millisecond
	commentCardGap      = float32(12)
)

// commentSlide is how a comment card moves after pinning or reordering: it
// starts at from (its old position minus its new one, in DIPs) and glides to
// zero. pulse marks the comment just pinned for an accent flash.
type commentSlide struct {
	from  float32
	at    time.Time
	pulse bool
}

// pinnedComments returns the task's pinned comments in display order.
func (u *uiApp) pinnedComments() []domain.Comment {
	out := make([]domain.Comment, 0, len(u.app.Comments))
	for _, cm := range u.app.Comments {
		if cm.PinnedAt > 0 {
			out = append(out, cm)
		}
	}
	return out
}

func (u *uiApp) commentPinned(id string) bool {
	for _, cm := range u.app.Comments {
		if cm.ID == id {
			return cm.PinnedAt > 0
		}
	}
	return false
}

// snapshotCommentBounds copies the last rendered card bounds, which are kept
// in the scroll content's coordinates so a scroll change does not skew the
// glide.
func (u *uiApp) snapshotCommentBounds() map[string]ui.Rect {
	old := make(map[string]ui.Rect, len(u.commentBounds))
	for id, r := range u.commentBounds {
		if r.H > 0 {
			old[id] = r
		}
	}
	return old
}

// recordCommentBounds remembers where a comment card was laid out for the
// next pin or reorder animation.
func (u *uiApp) recordCommentBounds(id string, card ui.Element) {
	r := card.Bounds()
	if r.H <= 0 {
		return
	}
	if u.commentBounds == nil {
		u.commentBounds = make(map[string]ui.Rect)
	}
	u.commentBounds[id] = ui.Rect{X: r.X, Y: r.Y + u.commentsScroll.Y, W: r.W, H: r.H}
}

// animateCommentOrder glides the comment cards from the positions in old to
// the current order. pinnedID, when set, flashes the accent on that card.
func (u *uiApp) animateCommentOrder(old map[string]ui.Rect, pinnedID string) {
	if u.win == nil {
		return
	}
	now := time.Now()
	slides := make(map[string]commentSlide)
	if pinnedID != "" {
		slides[pinnedID] = commentSlide{at: now, pulse: true}
	}
	known := true
	top := float32(math.MaxFloat32)
	for _, cm := range u.app.Comments {
		r, ok := old[cm.ID]
		if !ok {
			known = false
			break
		}
		if r.Y < top {
			top = r.Y
		}
	}
	if known && top < float32(math.MaxFloat32) {
		y := top
		for _, cm := range u.app.Comments {
			r := old[cm.ID]
			if offset := r.Y - y; offset > 0.5 || offset < -0.5 {
				slide := slides[cm.ID]
				slide.from = offset
				slide.at = now
				slides[cm.ID] = slide
			}
			y += r.H + commentCardGap
		}
	}
	if len(slides) == 0 {
		return
	}
	u.commentSlides = slides
	u.commentAnimGen++
	gen := u.commentAnimGen
	const steps = 14
	for i := 1; i <= steps; i++ {
		time.AfterFunc(commentMoveDuration*time.Duration(i)/steps, func() {
			win := u.win
			if win == nil {
				return
			}
			win.Update(func() {
				if u.commentAnimGen != gen {
					return
				}
				for id, s := range u.commentSlides {
					if time.Since(s.at) >= commentMoveDuration {
						delete(u.commentSlides, id)
					}
				}
			})
		})
	}
}

// commentSlideAt returns how far the card still has to glide and how strong
// its pin flash is, both at the current moment.
func (u *uiApp) commentSlideAt(id string) (offset, pulse float32, ok bool) {
	s, found := u.commentSlides[id]
	if !found {
		return 0, 0, false
	}
	p := float32(time.Since(s.at)) / float32(commentMoveDuration)
	if p < 0 {
		p = 0
	}
	if p >= 1 {
		return 0, 0, false
	}
	ease := 1 - float32(math.Pow(float64(1-p), 3))
	if s.pulse {
		pulse = 1 - p
	}
	return s.from * (1 - ease), pulse, s.from != 0 || s.pulse
}

// commentDropAfter reads whether the pointer is over the lower half of a
// pinned comment card, meaning the dragged comment goes after it.
func (u *uiApp) commentDropAfter(card ui.Element) bool {
	if _, y, ok := card.PointerPosition(); ok {
		if h := card.Bounds().H; h > 0 {
			return y > h/2
		}
	}
	return false
}

// dropPinnedComment moves dragID before or after targetID among the pinned
// comments and animates the cards to their new places.
func (u *uiApp) dropPinnedComment(dragID, targetID string, after bool) {
	if dragID == "" || dragID == targetID {
		return
	}
	pinned := u.pinnedComments()
	rest := make([]string, 0, len(pinned))
	for _, cm := range pinned {
		if cm.ID != dragID {
			rest = append(rest, cm.ID)
		}
	}
	at := -1
	for i, id := range rest {
		if id == targetID {
			at = i
			break
		}
	}
	if at < 0 {
		return
	}
	if after {
		at++
	}
	ids := make([]string, 0, len(pinned))
	ids = append(ids, rest[:at]...)
	ids = append(ids, dragID)
	ids = append(ids, rest[at:]...)
	changed := false
	for i, cm := range pinned {
		if i >= len(ids) || ids[i] != cm.ID {
			changed = true
			break
		}
	}
	if !changed {
		return
	}
	old := u.snapshotCommentBounds()
	if err := u.app.ReorderPinnedComments(context.Background(), u.app.SelectedTodo, ids); err != nil {
		u.fail(err)
		return
	}
	u.commentFollow = false
	u.animateCommentOrder(old, "")
}
