//go:build darwin || windows || linux

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestCommentTypedMarkdownRenders(t *testing.T) {
	u := previewUI(t)
	u.syncDrafts()
	tt := openCommentEditor(t, u)
	tt.Type("**粗体** 和 `代码`")
	tt.Frame()
	tt.Key(shortcutMod(), ui.KeyEnter)
	tt.Frame()
	if len(u.app.Comments) == 0 {
		t.Fatal("comment not sent")
	}
	body := u.app.Comments[len(u.app.Comments)-1].BodyMD
	if body != "**粗体** 和 `代码`" {
		t.Fatalf("stored markdown = %q, want raw Markdown", body)
	}
	if !tt.HasText("粗体") || !tt.HasText("代码") {
		t.Fatalf("markdown not rendered: %q", tt.Texts())
	}
	if tt.HasText("**粗体**") || tt.HasText("`代码`") {
		t.Fatalf("markdown markers leaked into the comment: %q", tt.Texts())
	}
}

func TestCommentImagePreviewOpensAndCloses(t *testing.T) {
	u := previewUI(t)
	u.syncDrafts()
	tt := openCommentEditor(t, u)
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
		t.Fatal("insert image failed")
	}
	tt.Frame()
	tt.Key(shortcutMod(), ui.KeyEnter)
	tt.Frame()
	if _, ok := tt.Find("pasted"); !ok {
		t.Fatalf("comment image missing: %q", tt.Texts())
	}
	if err := tt.Click("pasted"); err != nil {
		t.Fatalf("click comment image: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find(u.t("app.close_preview")); !ok {
		t.Fatalf("image preview did not open: %q", tt.Texts())
	}
	tt.Advance(previewOpenDuration + 100*time.Millisecond)
	tt.Frame()
	if err := tt.Click(u.t("app.close_preview")); err != nil {
		t.Fatalf("close preview: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find(u.t("app.close_preview")); !ok {
		t.Fatal("image preview closed without its exit animation")
	}
	tt.Advance(previewCloseDuration + 100*time.Millisecond)
	if _, ok := tt.Find(u.t("app.close_preview")); ok {
		t.Fatal("image preview stayed open after its exit animation")
	}
}
