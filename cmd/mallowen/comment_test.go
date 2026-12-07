//go:build darwin || windows || linux

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

func openCommentEditor(t *testing.T, u *uiApp) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(u.previewView, 1340, 840)
	styleTester(tt)
	tt.Frame()
	if err := tt.Click("Rich text"); err != nil {
		t.Fatalf("click editor: %v", err)
	}
	tt.Frame()
	return tt
}

func TestCommentEnterNewlineAndCmdEnterSend(t *testing.T) {
	u := previewUI(t)
	u.syncDrafts()
	tt := openCommentEditor(t, u)
	before := len(u.app.Comments)

	tt.Type("first line")
	tt.Key(0, ui.KeyEnter)
	tt.Type("second line")
	tt.Frame()
	if got := len(u.app.Comments); got != before {
		t.Fatalf("Enter submitted a comment: %d comments", got)
	}
	if md := u.doc.Text().Markdown(); !strings.Contains(md, "first line") || !strings.Contains(md, "second line") {
		t.Fatalf("Enter did not make a new line: %q", md)
	}

	tt.Key(shortcutMod(), ui.KeyEnter)
	tt.Frame()
	if got := len(u.app.Comments); got != before+1 {
		t.Fatalf("Cmd+Enter did not send: %d comments", got)
	}
	todo := u.app.Todo(u.app.SelectedTodo)
	if todo == nil || todo.Status != 0 {
		t.Fatalf("Cmd+Enter completed the todo instead of sending: %+v", todo)
	}
	if body := u.app.Comments[len(u.app.Comments)-1].BodyMD; !strings.Contains(body, "first line") || !strings.Contains(body, "second line") {
		t.Fatalf("comment body lost lines: %q", body)
	}
}

func TestCommentPastedLinkRendersImage(t *testing.T) {
	u := previewUI(t)
	u.syncDrafts()
	img := image.NewRGBA(image.Rect(0, 0, 160, 90))
	for y := 0; y < 90; y++ {
		for x := 0; x < 160; x++ {
			img.Set(x, y, color.RGBA{R: 40, G: 110, B: 230, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if !u.insertImage(u.doc, buf.Bytes(), "pasted") {
		t.Fatal("insert failed")
	}
	md := u.doc.Text().Markdown()
	// As a comment copied within the app pastes: a picture linked to its
	// stored file, without the bitmap the editor draws.
	u.doc = richtext.NewDocument(richtext.ParseMarkdown(md))
	u.hydrateAttachments(u.doc)
	found := false
	txt := u.doc.Text()
	for _, run := range txt.Runs(0, txt.Len()) {
		if at := run.Attributes.Attachment; at != nil {
			found = true
			if at.Image == nil {
				t.Fatalf("attachment %q still has no image", at.Name)
			}
		}
	}
	if !found {
		t.Fatalf("no attachment in %q", md)
	}
}
