package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arkurl/Mallowen/internal/attachments"
	"github.com/arkurl/Mallowen/internal/store/sqlite"
)

func newTestAppWithAttachments(t *testing.T) (*App, *attachments.Service) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := sqlite.Open(ctx, filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	a, err := New(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := attachments.New(st, filepath.Join(dir, "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	a.SetAttachments(svc)
	return a, svc
}

func TestExportImportRoundTripWithAttachments(t *testing.T) {
	ctx := context.Background()
	a, svc := newTestAppWithAttachments(t)
	todo, err := a.AddTodo(ctx, "Parent", "")
	if err != nil {
		t.Fatal(err)
	}
	image := []byte("a small picture")
	att, err := svc.Add(ctx, "shot.png", "image/png", image, 10, 20)
	if err != nil {
		t.Fatal(err)
	}
	body := "progress\n\n![shot](mallowen://attachment/" + att.ID + ")"
	if err := a.AddComment(ctx, todo, body); err != nil {
		t.Fatal(err)
	}

	raw, err := a.ExportJSON(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var file exportFile
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if file.Version != 2 || len(file.Attachments) != 1 || !bytes.Equal(file.Attachments[0].Data, image) {
		t.Fatalf("export = version %d, attachments %+v", file.Version, file.Attachments)
	}

	b, bsvc := newTestAppWithAttachments(t)
	if err := b.ImportJSON(ctx, raw); err != nil {
		t.Fatal(err)
	}
	if len(b.AllTodos) != 1 || b.AllTodos[0].ID != todo {
		t.Fatalf("imported todos = %+v", b.AllTodos)
	}
	comments, err := b.store.ListComments(ctx, todo)
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 1 || !strings.Contains(comments[0].BodyMD, att.ID) {
		t.Fatalf("imported comments = %+v", comments)
	}
	_, data, err := bsvc.Get(ctx, att.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, image) {
		t.Fatalf("imported picture = %q", data)
	}
}

func TestImportJSONLeavesDataOnInvalidFile(t *testing.T) {
	ctx := context.Background()
	a, _ := newTestAppWithAttachments(t)
	if _, err := a.AddTodo(ctx, "keep", ""); err != nil {
		t.Fatal(err)
	}
	before := len(a.AllTodos)
	cases := [][]byte{
		[]byte("not json"),
		[]byte(`{"version":99,"projects":[]}`),
		[]byte(`{"version":2,"projects":[],"todos":[{"ID":"t","ProjectID":"missing"}]}`),
	}
	for _, raw := range cases {
		if err := a.ImportJSON(ctx, raw); err == nil {
			t.Fatalf("accepted invalid import %s", raw)
		}
		if len(a.AllTodos) != before {
			t.Fatalf("invalid import changed data: %d", len(a.AllTodos))
		}
	}
}

func TestRestoreArchiveRejectsArchiveWithoutDatabase(t *testing.T) {
	ctx := context.Background()
	a, _ := newTestAppWithAttachments(t)
	if _, err := a.AddTodo(ctx, "keep", ""); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "empty.mallowen.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("notes.txt")
	if err == nil {
		_, err = w.Write([]byte("no database here"))
	}
	if closeErr := zw.Close(); err == nil {
		err = closeErr
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RestoreArchive(ctx, path); err == nil {
		t.Fatal("accepted an archive without a database")
	}
	if len(a.AllTodos) != 1 || a.AllTodos[0].Title != "keep" {
		t.Fatalf("invalid restore changed data: %+v", a.AllTodos)
	}
}

func TestBackupArchiveRoundTrip(t *testing.T) {
	ctx := context.Background()
	a, svc := newTestAppWithAttachments(t)
	todo, err := a.AddTodo(ctx, "backup me", "")
	if err != nil {
		t.Fatal(err)
	}
	image := []byte("backup picture")
	att, err := svc.Add(ctx, "shot.png", "image/png", image, 10, 20)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.AddComment(ctx, todo, "![shot](mallowen://attachment/"+att.ID+")"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "backup.mallowen.zip")
	if err := a.BackupArchive(ctx, path); err != nil {
		t.Fatal(err)
	}

	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	names := make(map[string]bool)
	for _, f := range zr.File {
		names[f.Name] = true
	}
	_ = zr.Close()
	if !names["mallowen.db"] || !names[filepath.ToSlash(filepath.Join("blobs", att.Sha256[:2], att.Sha256))] {
		t.Fatalf("backup entries = %v", names)
	}

	if _, err := a.AddTodo(ctx, "after backup", ""); err != nil {
		t.Fatal(err)
	}
	if err := a.RestoreArchive(ctx, path); err != nil {
		t.Fatal(err)
	}
	if len(a.AllTodos) != 1 || a.AllTodos[0].ID != todo {
		t.Fatalf("restored todos = %+v", a.AllTodos)
	}
	_, data, err := svc.Get(ctx, att.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, image) {
		t.Fatalf("restored picture = %q", data)
	}
}

func TestRestoreArchiveLeavesDataOnInvalidFile(t *testing.T) {
	ctx := context.Background()
	a, _ := newTestAppWithAttachments(t)
	if _, err := a.AddTodo(ctx, "keep", ""); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "bad.mallowen.zip")
	if err := os.WriteFile(path, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.RestoreArchive(ctx, path); err == nil {
		t.Fatal("accepted an invalid backup")
	}
	if len(a.AllTodos) != 1 || a.AllTodos[0].Title != "keep" {
		t.Fatalf("invalid restore changed data: %+v", a.AllTodos)
	}
}
