package main

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/egoist/mygo/ui/richtext"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// commentMarkdown returns the Markdown stored for a comment edited in the
// rich text editor. The editor escapes Markdown punctuation typed as text,
// so "**bold**" comes out as "\*\*bold\*\*"; unescaping it back lets comments
// typed as Markdown render as Markdown.
func commentMarkdown(txt richtext.Text) string {
	return unescapeMarkdown(txt.Markdown())
}

// unescapeMarkdown removes the backslashes richtext.Markdown puts before
// Markdown punctuation, leaving code spans and code blocks verbatim.
func unescapeMarkdown(src string) string {
	const escapable = "\\*_`[]<~&#>+-=.)!"
	var b strings.Builder
	b.Grow(len(src))
	for i := 0; i < len(src); {
		c := src[i]
		if c == '`' {
			n := 0
			for i+n < len(src) && src[i+n] == '`' {
				n++
			}
			// A code span ends at a run of exactly n backticks.
			end := -1
			for j := i + n; j < len(src); {
				if src[j] != '`' {
					j++
					continue
				}
				m := 0
				for j+m < len(src) && src[j+m] == '`' {
					m++
				}
				if m == n {
					end = j + m
					break
				}
				j += m
			}
			if end < 0 {
				b.WriteString(src[i:])
				break
			}
			b.WriteString(src[i:end])
			i = end
			continue
		}
		if c == '\\' && i+1 < len(src) && strings.IndexByte(escapable, src[i+1]) >= 0 {
			b.WriteByte(src[i+1])
			i += 2
			continue
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

// commentMarkdownView renders a comment's Markdown, building paragraphs of
// images alone as pictures that open the image preview when clicked. The
// other blocks go to markdown.View in runs, so Markdown stays rendered by
// mygo without the Options.Block hook, which keeps a following editor from
// taking focus.
func (u *uiApp) commentMarkdownView(c *ui.Context, src string) {
	src = blockImages(src)
	d := parser.Parse(src)
	runStart, runEnd := -1, -1
	flush := func() {
		if runStart < 0 {
			return
		}
		markdown.View(c, src[runStart:runEnd], &u.md)
		runStart, runEnd = -1, -1
	}
	root := d.Block(0)
	for j := 1; j < root.Next; j = d.Block(j).Next {
		b := d.Block(j)
		if b.Kind == parser.Paragraph && markdownImagesOnly(d.Inlines(j)) {
			flush()
			u.commentImageRow(c, d.Inlines(j))
			continue
		}
		if runStart < 0 {
			runStart = b.Start
		}
		runEnd = b.End
	}
	flush()
}

// commentImageRow builds the pictures of a paragraph of images alone.
func (u *uiApp) commentImageRow(c *ui.Context, in []parser.Inline) {
	row := ui.Row(c).Wrap().Gap(6).AlignSelf(ui.Stretch)
	row.Children(func() {
		for k := 0; k < len(in); k = in[k].Next {
			n := in[k]
			if n.Kind != parser.Image || n.Pending {
				continue
			}
			alt := parser.PlainText(in[k+1 : n.Next])
			label := alt
			if label == "" {
				label = u.t("app.preview_image")
			}
			src, err := u.loadImage(n.Dest)
			if err != nil || src == nil {
				ui.Text(c, label).FontSize(11).TextColor(c.Theme().TextMuted)
				continue
			}
			img := ui.Image(c, src).Radius(6).MaxWidthPercent(100).
				Label(label).Cursor(ui.CursorPointer)
			if w, h := ui.ImageSize(src); h > 0 {
				img.AspectRatio(w / h)
			}
			if n.Title != "" {
				img.Tooltip(n.Title)
			}
			url := n.Dest
			img.OnClick(func() { u.openImagePreview(url, alt) })
		}
	})
}

func markdownImagesOnly(in []parser.Inline) bool {
	n := 0
	for k := 0; k < len(in); k = in[k].Next {
		switch in[k].Kind {
		case parser.Image:
			n++
		case parser.SoftBreak, parser.LineBreak:
		case parser.Text:
			if strings.TrimSpace(in[k].Text) != "" {
				return false
			}
		default:
			return false
		}
	}
	return n > 0
}

const (
	previewOpenDuration  = 320 * time.Millisecond
	previewCloseDuration = 180 * time.Millisecond
)

// previewOpenAnimation is a spring with a slight overshoot: the picture
// grows a touch past its size and settles back.
var previewOpenAnimation = ui.Animation{Spring: ui.SpringOptions{
	Duration: previewOpenDuration,
	Bounce:   0.18,
}}

func (u *uiApp) openImagePreview(url, alt string) {
	u.previewImage = url
	u.previewImageAlt = alt
	u.previewStarted = false
	u.previewClosing = false
}

func (u *uiApp) closeImagePreview() {
	if u.previewImage == "" || u.previewClosing {
		return
	}
	u.previewClosing = true
}

func (u *uiApp) clearImagePreview() {
	u.previewImage = ""
	u.previewImageAlt = ""
	u.previewStarted = false
	u.previewClosing = false
}

// imagePreviewDialog shows the clicked comment image large over the window,
// fading and scaling it in; closing fades and shrinks it back before the
// overlay goes. Clicking the backdrop, the close button or Escape closes it.
func (u *uiApp) imagePreviewDialog(c *ui.Context) {
	if u.previewImage == "" {
		return
	}
	src, err := u.loadImage(u.previewImage)
	if err != nil || src == nil {
		u.clearImagePreview()
		return
	}
	alt := u.previewImageAlt
	ui.Overlay(c, func() {
		back := ui.Box(c).Key("image-preview").Absolute().Left(0).Top(0).Right(0).Bottom(0).Center().Modal()
		if !u.previewStarted {
			u.previewStarted = true
			back.Jump("image-preview", 0)
		}
		if !u.previewClosing {
			if back.Clicked() || back.OverlayShortcut(0, ui.KeyEscape) {
				u.closeImagePreview()
			}
		}
		target := float32(1)
		anim := previewOpenAnimation
		if u.previewClosing {
			target = 0
			anim = ui.Animation{Duration: previewCloseDuration, Ease: ui.EaseInOut}
		}
		p := back.AnimateTo("image-preview", target, anim)
		if u.previewClosing && back.Settled("image-preview") {
			u.clearImagePreview()
			// Rebuild once more so the invisible overlay does not stay in
			// the committed frame and keep taking wheel and pointer input.
			c.Invalidate()
		}
		fade := min(max(p, 0), 1)
		back.Background(ui.RGBA(0, 0, 0, 0.72*fade))
		w, h := ui.ImageSize(src)
		winW, winH := c.Size()
		maxW, maxH := winW*0.88, winH*0.88
		if maxW <= 0 {
			maxW = 900
		}
		if maxH <= 0 {
			maxH = 600
		}
		scale := float32(1)
		if w > 0 && h > 0 {
			scale = min(maxW/w, maxH/h)
			if scale > 2 {
				scale = 2
			}
		} else {
			w, h = 320, 240
		}
		imgW, imgH := w*scale, h*scale
		zoom := 0.92 + 0.08*p
		back.Children(func() {
			panel := ui.Column(c).Width(imgW).Height(imgH).Radius(10).
				Scale(zoom, zoom).Opacity(fade).Translate(0, 10*(1-p))
			panel.Children(func() {
				ui.Image(c, src).Width(imgW).Height(imgH).Fit(ui.Contain).Label(alt)
				close := ui.Column(c).Width(30).Height(30).Center().Radius(15).
					Background(ui.RGBA(0, 0, 0, 0.55)).Cursor(ui.CursorPointer).
					Label(u.t("app.close_preview")).Absolute().Top(10).Right(10)
				close.Children(func() {
					components.Icon(c, lucide.X).Size(14, 14).TextColor(ui.Hex("#ffffff"))
				})
				if close.Clicked() {
					u.closeImagePreview()
				}
			})
			panel.Clicked()
		})
	})
}
