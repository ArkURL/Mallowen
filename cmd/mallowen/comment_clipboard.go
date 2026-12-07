package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/jpeg"
	"strings"

	xdraw "golang.org/x/image/draw"

	"github.com/egoist/mygo/ui/richtext"

	"github.com/arkurl/Mallowen/internal/domain"
)

// clipboardPreviewSide is how large, in pixels, a picture embedded in the
// rich clipboard copy may be: apps as Notes draw it as they paste, and a
// smaller picture keeps that quick. The separate picture items keep the
// stored size.
const clipboardPreviewSide = 1024

// commentClipboard returns a comment as rich HTML, its pictures embedded as
// data URLs so the clipboard carries them, and as plain text.
func (u *uiApp) commentClipboard(cm domain.Comment) (string, string) {
	doc := richtext.NewDocument(richtext.ParseMarkdown(cm.BodyMD))
	txt := doc.Text()
	html := txt.HTML()
	if u.attachments != nil {
		ctx := context.Background()
		for _, run := range txt.Runs(0, txt.Len()) {
			at := run.Attributes.Attachment
			if at == nil {
				continue
			}
			id, ok := strings.CutPrefix(at.URL, attachmentPrefix)
			if !ok {
				continue
			}
			_, data, err := u.attachments.Get(ctx, id)
			if err != nil {
				continue
			}
			preview := u.clipPreviews[id]
			if preview == nil {
				preview = clipboardPreview(data)
				if u.clipPreviews == nil {
					u.clipPreviews = make(map[string][]byte)
				}
				u.clipPreviews[id] = preview
			}
			dataURL := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(preview)
			html = strings.ReplaceAll(html, "src=\""+at.URL+"\"", "src=\""+dataURL+"\"")
		}
	}
	return html, txt.PlainText()
}

// clipboardPreview returns data as a JPEG no larger than clipboardPreviewSide
// on its longest side, or data itself when it is small enough already.
func clipboardPreview(data []byte) []byte {
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return data
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= clipboardPreviewSide && h <= clipboardPreviewSide {
		return data
	}
	scale := float64(clipboardPreviewSide) / float64(max(w, h))
	nw, nh := max(1, int(float64(w)*scale+0.5)), max(1, int(float64(h)*scale+0.5))
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Over, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 78}); err != nil {
		return data
	}
	return out.Bytes()
}

// commentPictures returns a comment's pictures as the JPEG stored, for apps
// that take a picture from the clipboard rather than rich text.
func (u *uiApp) commentPictures(cm domain.Comment) [][]byte {
	if u.attachments == nil {
		return nil
	}
	doc := richtext.NewDocument(richtext.ParseMarkdown(cm.BodyMD))
	txt := doc.Text()
	var out [][]byte
	seen := make(map[string]bool)
	for _, run := range txt.Runs(0, txt.Len()) {
		at := run.Attributes.Attachment
		if at == nil {
			continue
		}
		id, ok := strings.CutPrefix(at.URL, attachmentPrefix)
		if !ok || seen[id] {
			continue
		}
		seen[id] = true
		_, data, err := u.attachments.Get(context.Background(), id)
		if err != nil {
			continue
		}
		out = append(out, data)
		if len(out) == 8 {
			break
		}
	}
	return out
}
