//go:build darwin || windows || linux

package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"

	"github.com/arkurl/Mallowen/internal/app"
	"github.com/arkurl/Mallowen/internal/attachments"
	"github.com/arkurl/Mallowen/internal/store/sqlite"
)

func TestInsertAndLoadImage(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 640, 320))
	for y := 0; y < 320; y++ {
		for x := 0; x < 640; x++ {
			img.Set(x, y, color.RGBA{R: 20, G: 120, B: 220, A: 255})
		}
	}
	var src bytes.Buffer
	if err := png.Encode(&src, img); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc, err := attachments.New(st, filepath.Join(t.TempDir(), "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	u := &uiApp{
		app:         &app.App{},
		attachments: svc,
		bits:        map[string]*ui.Bitmap{},
		doc:         richtext.NewDocument(richtext.NewText("")),
	}
	u.insertImage(u.doc, src.Bytes(), "blue.png")
	if u.app.Status != "status.image_added" {
		t.Fatalf("status = %q", u.app.Status)
	}
	md := u.doc.Text().Markdown()
	start := strings.Index(md, attachmentPrefix)
	if start < 0 {
		t.Fatalf("no attachment URL in %q", md)
	}
	url := md[start:]
	if i := strings.IndexAny(url, ")"); i >= 0 {
		url = url[:i]
	}
	srcImg, err := u.loadImage(url)
	if err != nil {
		t.Fatal(err)
	}
	if srcImg == nil {
		t.Fatal("nil image source")
	}
}
