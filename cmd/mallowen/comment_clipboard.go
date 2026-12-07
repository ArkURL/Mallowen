package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"image/jpeg"
	"image/png"
	"strings"

	"github.com/egoist/mygo/ui/richtext"

	"github.com/arkurl/Mallowen/internal/domain"
)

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
			dataURL := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data)
			html = strings.ReplaceAll(html, "src=\""+at.URL+"\"", "src=\""+dataURL+"\"")
		}
	}
	return html, txt.PlainText()
}

// commentImages returns a comment's pictures as PNG, for apps that take a
// picture from the clipboard rather than rich text.
func (u *uiApp) commentImages(cm domain.Comment) [][]byte {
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
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			continue
		}
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			continue
		}
		out = append(out, b.Bytes())
		if len(out) == 8 {
			break
		}
	}
	return out
}
