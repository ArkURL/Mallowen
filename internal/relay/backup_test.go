package relay

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/arkurl/Mallowen/internal/syncer"
	protocol "github.com/arkurl/mallowen-protocol"
)

func TestBackupRestoreRoundTrip(t *testing.T) {
	ctx := context.Background()
	srcDir := t.TempDir()
	dbPath := filepath.Join(srcDir, "relay.db")
	store, err := OpenStore(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	device, err := store.AddDevice(ctx, "Mac", "macOS", "token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.PushOps(ctx, device, []protocol.Op{syncer.FromDomain(todoOp("op-1", "1000.0.mac"))}); err != nil {
		t.Fatal(err)
	}
	blobDir := filepath.Join(srcDir, "blobs")
	picture := []byte("a picture")
	sha := blobHash(picture)
	if err := os.MkdirAll(filepath.Join(blobDir, sha[:2]), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blobDir, sha[:2], sha), picture, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordBlob(ctx, sha, int64(len(picture))); err != nil {
		t.Fatal(err)
	}
	workspace := store.WorkspaceID()

	archive := filepath.Join(t.TempDir(), "backup.zip")
	if err := BackupArchive(ctx, store, blobDir, archive); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	dstDir := t.TempDir()
	restoredDB := filepath.Join(dstDir, "relay.db")
	restoredBlobs := filepath.Join(dstDir, "blobs")
	if err := RestoreArchive(ctx, restoredDB, restoredBlobs, archive); err != nil {
		t.Fatal(err)
	}

	restored, err := OpenStore(ctx, restoredDB)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if got := restored.WorkspaceID(); got != workspace {
		t.Fatalf("workspace = %q, want %q", got, workspace)
	}
	if _, err := restored.Authenticate(ctx, "token"); err != nil {
		t.Fatalf("device token did not survive: %v", err)
	}
	pulled, err := restored.PullOps(ctx, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(pulled.Ops) != 1 || pulled.Ops[0].ID != "op-1" {
		t.Fatalf("operations = %+v", pulled.Ops)
	}
	data, err := os.ReadFile(filepath.Join(restoredBlobs, sha[:2], sha))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(picture) {
		t.Fatalf("blob = %q", data)
	}
}

func TestRestoreRejectsInvalidArchive(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	plain := filepath.Join(dir, "not-a-backup.zip")
	if err := os.WriteFile(plain, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RestoreArchive(ctx, filepath.Join(dir, "a.db"), filepath.Join(dir, "blobs"), plain); err == nil {
		t.Fatal("restored a file that is not an archive")
	}

	// A zip without the manifest is refused before anything is written.
	partial := filepath.Join(dir, "partial.zip")
	f, err := os.Create(partial)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	if _, err := zw.Create("mallowen-sync.db"); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := RestoreArchive(ctx, filepath.Join(dir, "a.db"), filepath.Join(dir, "blobs"), partial); err == nil {
		t.Fatal("restored an archive without a manifest")
	}
}

func TestPruneBackupsKeepsNewest(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"mallowen-sync-20260101T000000Z.zip",
		"mallowen-sync-20260102T000000Z.zip",
		"mallowen-sync-20260103T000000Z.zip",
		"notes.txt",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := pruneBackups(dir, 2); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	want := []string{"mallowen-sync-20260102T000000Z.zip", "mallowen-sync-20260103T000000Z.zip", "notes.txt"}
	if len(names) != len(want) {
		t.Fatalf("files = %v", names)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("files = %v, want %v", names, want)
		}
	}
}

func TestBackupLoopWritesImmediately(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "relay.db")
	store, err := OpenStore(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	blobDir := filepath.Join(dir, "blobs")
	backups := filepath.Join(dir, "backups")
	go BackupLoop(ctx, store, blobDir, backups, time.Hour, 3, nil)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		entries, err := os.ReadDir(backups)
		if err == nil && len(entries) == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the backup loop wrote no archive")
}
