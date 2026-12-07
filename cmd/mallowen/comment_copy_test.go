//go:build darwin || windows || linux

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/richtext"
)

func TestCommentClipboardEmbedsImages(t *testing.T) {
	u := previewUI(t)
	u.syncDrafts()
	img := image.NewRGBA(image.Rect(0, 0, 90, 60))
	for y := 0; y < 60; y++ {
		for x := 0; x < 90; x++ {
			img.Set(x, y, color.RGBA{R: 20, G: 120, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if !u.insertImage(u.doc, buf.Bytes(), "粘贴的图片") {
		t.Fatal("insert failed")
	}
	md := u.doc.Text().Markdown()
	u.doc = richtext.NewDocument(richtext.ParseMarkdown("接到安排：" + md + "转发给同事处理。"))
	u.submitComment(u.app.SelectedTodo)
	if len(u.app.Comments) == 0 {
		t.Fatal("no comment")
	}

	html, text := u.commentClipboard(u.app.Comments[len(u.app.Comments)-1])
	if !strings.Contains(html, "data:image/jpeg;base64,") {
		t.Fatalf("html has no embedded picture: %q", html)
	}
	if strings.Contains(html, "mallowen://") {
		t.Fatalf("html still points at the app: %q", html)
	}
	if !strings.Contains(html, "接到安排") || !strings.Contains(html, "转发给同事处理") {
		t.Fatalf("html lost the words: %q", html)
	}
	if !strings.Contains(html, "</p><p><img") {
		t.Fatalf("the picture shares a paragraph with the words: %q", html)
	}
	if !strings.Contains(text, "接到安排") || !strings.Contains(text, "转发给同事处理") {
		t.Fatalf("plain text = %q", text)
	}
	if strings.Contains(text, "粘贴的图片") {
		t.Fatalf("plain text kept the picture's name: %q", text)
	}
	if !strings.Contains(text, "接到安排：\n\n") {
		t.Fatalf("plain text has no line break where the picture is: %q", text)
	}

	// Apps that take a picture from the clipboard rather than rich text.
	images := u.commentPictures(u.app.Comments[len(u.app.Comments)-1])
	if len(images) == 0 {
		t.Fatal("no picture for a picture-taking app")
	}
	if _, err := jpeg.Decode(bytes.NewReader(images[0])); err != nil {
		t.Fatalf("picture is not JPEG: %v", err)
	}
}
