package attachments

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arkurl/Mallowen/internal/store/sqlite"
)

func testImage(t *testing.T, r, g, b uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	for y := 0; y < 30; y++ {
		for x := 0; x < 40; x++ {
			img.Set(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	data, _, _, err := Prepare(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCleanupRemovesOrphans(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	dir := filepath.Join(t.TempDir(), "blobs")
	svc, err := New(st, dir)
	if err != nil {
		t.Fatal(err)
	}

	a := testImage(t, 200, 30, 30)
	b := testImage(t, 30, 120, 200)
	keep, err := svc.Add(ctx, "a.png", "image/jpeg", a, 40, 30)
	if err != nil {
		t.Fatal(err)
	}
	dup, err := svc.Add(ctx, "a.png", "image/jpeg", a, 40, 30)
	if err != nil {
		t.Fatal(err)
	}
	orphan, err := svc.Add(ctx, "b.png", "image/jpeg", b, 40, 30)
	if err != nil {
		t.Fatal(err)
	}
	if dup.Sha256 != keep.Sha256 {
		t.Fatal("the same picture was not deduplicated")
	}
	proj, err := st.CreateProject(ctx, "Work")
	if err != nil {
		t.Fatal(err)
	}
	todo, err := st.CreateTodo(ctx, proj.ID, "", "Task")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddComment(ctx, todo.ID, "![a](mallowen://attachment/"+keep.ID+")"); err != nil {
		t.Fatal(err)
	}

	// A paste made moments ago stays.
	if rows, files, err := svc.cleanup(ctx, cleanupGrace); err != nil || rows != 0 || files != 0 {
		t.Fatalf("cleanup within the grace period = %d %d %v", rows, files, err)
	}

	rows, files, err := svc.cleanup(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if rows != 2 || files != 1 {
		t.Fatalf("cleanup = %d rows, %d files; want 2, 1", rows, files)
	}
	list, err := st.ListAttachments(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != keep.ID {
		t.Fatalf("attachments left = %+v", list)
	}
	if _, _, err := svc.Get(ctx, keep.ID); err != nil {
		t.Fatalf("the used picture was removed: %v", err)
	}
	if _, _, err := svc.Get(ctx, orphan.ID); err == nil {
		t.Fatal("the unused picture's row was kept")
	}
	if _, err := os.Stat(svc.path(orphan.Sha256)); !os.IsNotExist(err) {
		t.Fatalf("unused picture file = %v, want missing", err)
	}
	if _, err := os.Stat(filepath.Join(dir, orphan.Sha256[:2])); !os.IsNotExist(err) {
		t.Fatal("the empty folder was kept")
	}

	// A file with no row at all goes too.
	stray := filepath.Join(dir, "ab", strings.Repeat("ab", 32)[:64])
	if err := os.MkdirAll(filepath.Dir(stray), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stray, []byte("stray"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, files, err := svc.cleanup(ctx, 0); err != nil || files != 1 {
		t.Fatalf("stray cleanup = %d files, %v", files, err)
	}
	if _, err := os.Stat(stray); !os.IsNotExist(err) {
		t.Fatal("the stray file was kept")
	}
}

func TestEachAttachmentID(t *testing.T) {
	body := `see ![one](mallowen://attachment/a1-b2) and <img src="mallowen://attachment/c3">. ![dup](mallowen://attachment/a1-b2)`
	var got []string
	eachAttachmentID(body, func(id string) { got = append(got, id) })
	want := []string{"a1-b2", "c3", "a1-b2"}
	if len(got) != len(want) {
		t.Fatalf("ids = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ids = %v, want %v", got, want)
		}
	}
	var plain []string
	eachAttachmentID("no pictures here", func(id string) { plain = append(plain, id) })
	if len(plain) != 0 {
		t.Fatalf("ids from plain text = %v", plain)
	}
}
