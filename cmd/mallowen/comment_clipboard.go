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

// clipboardPreviewSide is how large, in pixels, a copied picture may be.
// Apps as Notes draw it as they paste, and a smaller picture keeps that
// quick; a comment's own picture in the app keeps its size.
const clipboardPreviewSide = 800

// commentClipboard returns a comment as rich HTML, its pictures embedded as
// data URLs so the clipboard carries them, and as plain text.
func (u *uiApp) commentClipboard(cm domain.Comment) (string, string) {
	// Each picture a paragraph of its own, as it is read in the app, so the
	// words around it do not keep it in their line when pasted.
	doc := richtext.NewDocument(richtext.ParseMarkdown(blockImages(cm.BodyMD)))
	txt := doc.Text()
	html := txt.HTML()
	for _, at := range commentAttachments(txt) {
		id, ok := strings.CutPrefix(at.URL, attachmentPrefix)
		if !ok {
			continue
		}
		preview := u.clipPreview(id)
		if preview == nil {
			continue
		}
		dataURL := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(preview)
		html = strings.ReplaceAll(html, "src=\""+at.URL+"\"", "src=\""+dataURL+"\"")
	}
	return html, txt.PlainText()
}

// clipPreview returns the picture of attachment id as a small JPEG, cached,
// or nil when it is not there.
func (u *uiApp) clipPreview(id string) []byte {
	if u.attachments == nil {
		return nil
	}
	if p := u.clipPreviews[id]; p != nil {
		return p
	}
	_, data, err := u.attachments.Get(context.Background(), id)
	if err != nil {
		return nil
	}
	p := clipboardPreview(data)
	if u.clipPreviews == nil {
		u.clipPreviews = make(map[string][]byte)
	}
	u.clipPreviews[id] = p
	return p
}

// commentAttachments returns the attachments of txt, each once.
func commentAttachments(txt richtext.Text) []*richtext.Attachment {
	var out []*richtext.Attachment
	seen := make(map[string]bool)
	for _, run := range txt.Runs(0, txt.Len()) {
		at := run.Attributes.Attachment
		if at == nil || seen[at.URL] {
			continue
		}
		seen[at.URL] = true
		out = append(out, at)
	}
	return out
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
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 72}); err != nil {
		return data
	}
	return out.Bytes()
}

// commentPictures returns a comment's pictures as small JPEGs, for apps
// that take a picture from the clipboard rather than rich text.
func (u *uiApp) commentPictures(cm domain.Comment) [][]byte {
	doc := richtext.NewDocument(richtext.ParseMarkdown(separateLinkedImages(cm.BodyMD)))
	txt := doc.Text()
	var out [][]byte
	for _, at := range commentAttachments(txt) {
		id, ok := strings.CutPrefix(at.URL, attachmentPrefix)
		if !ok {
			continue
		}
		if p := u.clipPreview(id); p != nil {
			out = append(out, p)
			if len(out) == 8 {
				break
			}
		}
	}
	return out
}
