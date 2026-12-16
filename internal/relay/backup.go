package relay

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	mysqlite "github.com/egoist/mygo/plugins/sqlite"
)

const (
	backupVersion = 1
	backupDBName  = "mallowen-sync.db"
	backupPrefix  = "mallowen-sync-"
)

// backupManifest describes an archive without opening its database.
type backupManifest struct {
	Version   int    `json:"version"`
	Workspace string `json:"workspace"`
	CreatedAt int64  `json:"created_at"`
}

// BackupArchive writes the database and every attachment into a zip at path.
// The store checkpoints its write-ahead log first, so the copy holds every
// committed write. The archive is written beside path and renamed when done.
func BackupArchive(ctx context.Context, store *Store, blobDir, path string) error {
	if store == nil {
		return errors.New("relay: no store to back up")
	}
	if strings.TrimSpace(path) == "" {
		return errors.New("relay: empty backup path")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "mallowen-sync-backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	dbCopy := filepath.Join(work, backupDBName)
	if err := store.BackupTo(ctx, dbCopy); err != nil {
		return err
	}
	// The copy is made while the relay may still be writing, so check it
	// before it becomes an archive.
	if err := verifyDatabase(ctx, dbCopy); err != nil {
		return err
	}

	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	writeErr := func() error {
		manifest, err := json.Marshal(backupManifest{
			Version: backupVersion, Workspace: store.WorkspaceID(), CreatedAt: time.Now().UnixMicro(),
		})
		if err != nil {
			return err
		}
		if err := addZipFile(zw, "manifest.json", bytesReader(manifest)); err != nil {
			return err
		}
		if err := addZipPath(zw, backupDBName, dbCopy); err != nil {
			return err
		}
		return addZipTree(zw, "blobs", blobDir)
	}()
	if writeErr == nil {
		writeErr = zw.Close()
	}
	if closeErr := f.Close(); writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		_ = os.Remove(tmp)
		return writeErr
	}
	return os.Rename(tmp, path)
}

// verifyDatabase opens a database read-only and checks its pages.
func verifyDatabase(ctx context.Context, path string) error {
	db, err := mysqlite.Open(ctx, path, mysqlite.OpenOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("open backup database: %w", err)
	}
	defer db.Close()
	rows, err := db.Query(ctx, "PRAGMA quick_check")
	if err != nil {
		return fmt.Errorf("check backup database: %w", err)
	}
	if len(rows.Values) != 1 || len(rows.Values[0]) != 1 || asString(rows.Values[0][0]) != "ok" {
		return errors.New("relay: backup database failed its integrity check")
	}
	return nil
}

// RestoreArchive replaces dbPath and blobDir with the data in archive. The
// relay must be stopped, and the caller decides whether replacing existing
// data is allowed.
func RestoreArchive(ctx context.Context, dbPath, blobDir, archive string) error {
	if strings.TrimSpace(dbPath) == "" || strings.TrimSpace(blobDir) == "" {
		return errors.New("relay: empty database or blob path")
	}
	if strings.TrimSpace(archive) == "" {
		return errors.New("relay: empty backup path")
	}
	work, err := os.MkdirTemp("", "mallowen-sync-restore-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	if err := unzipInto(archive, work); err != nil {
		return fmt.Errorf("read backup: %w", err)
	}

	raw, err := os.ReadFile(filepath.Join(work, "manifest.json"))
	if err != nil {
		return fmt.Errorf("backup has no manifest: %w", err)
	}
	var manifest backupManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return fmt.Errorf("backup manifest: %w", err)
	}
	if manifest.Version != backupVersion {
		return fmt.Errorf("unsupported backup version %d", manifest.Version)
	}
	dbFile := filepath.Join(work, backupDBName)
	if _, err := os.Stat(dbFile); err != nil {
		return fmt.Errorf("backup has no database: %w", err)
	}
	check, err := mysqlite.Open(ctx, dbFile, mysqlite.OpenOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("open backup database: %w", err)
	}
	rows, queryErr := check.Query(ctx, "SELECT COUNT(*) FROM workspace")
	closeErr := check.Close()
	if queryErr == nil {
		queryErr = closeErr
	}
	if queryErr != nil {
		return fmt.Errorf("read backup database: %w", queryErr)
	}
	if len(rows.Values) == 0 || len(rows.Values[0]) == 0 || asInt(rows.Values[0][0]) != 1 {
		return errors.New("backup database has no workspace")
	}

	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return err
	}
	// Stale write-ahead and shared-memory files belong to the old database.
	for _, suffix := range []string{"-wal", "-shm"} {
		_ = os.Remove(dbPath + suffix)
	}
	if err := copyFile(dbFile, dbPath); err != nil {
		return fmt.Errorf("restore database: %w", err)
	}
	if err := replaceTree(filepath.Join(work, "blobs"), blobDir); err != nil {
		return fmt.Errorf("restore blobs: %w", err)
	}
	return nil
}

// BackupLoop writes an archive at once and then every interval, keeping the
// newest keep files. It returns when ctx is canceled.
func BackupLoop(ctx context.Context, store *Store, blobDir, dir string, every time.Duration, keep int, logger *log.Logger) {
	if every <= 0 {
		every = 24 * time.Hour
	}
	if keep <= 0 {
		keep = 7
	}
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	log := slog.New(slog.NewJSONHandler(logger.Writer(), nil))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Error("backup directory", "error", err)
		return
	}
	write := func() {
		name := filepath.Join(dir, backupPrefix+time.Now().UTC().Format("20060102T150405Z")+".zip")
		if err := BackupArchive(ctx, store, blobDir, name); err != nil {
			log.Error("backup", "error", err)
			return
		}
		log.Info("backup written", "path", name)
		if err := pruneBackups(dir, keep); err != nil {
			log.Error("prune backups", "error", err)
		}
	}
	write()
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			write()
		}
	}
}

// pruneBackups keeps the newest keep archives the loop wrote.
func pruneBackups(dir string, keep int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, backupPrefix) || !strings.HasSuffix(name, ".zip") {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	for len(names) > keep {
		if err := os.Remove(filepath.Join(dir, names[0])); err != nil {
			return err
		}
		names = names[1:]
	}
	return nil
}

func addZipTree(zw *zip.Writer, prefix, dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return nil
	}
	return filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		return addZipPath(zw, filepath.ToSlash(filepath.Join(prefix, rel)), path)
	})
}

func addZipPath(zw *zip.Writer, name, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return addZipFile(zw, name, f)
}

func addZipFile(zw *zip.Writer, name string, r io.Reader) error {
	w, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r)
	return err
}

func bytesReader(data []byte) io.Reader { return bytes.NewReader(data) }

func unzipInto(archive, dir string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer zr.Close()
	root := filepath.Clean(dir) + string(os.PathSeparator)
	for _, f := range zr.File {
		name := filepath.Clean(f.Name)
		if name == "." || strings.HasPrefix(name, "..") || filepath.IsAbs(name) {
			return fmt.Errorf("invalid path %q", f.Name)
		}
		path := filepath.Join(root, name)
		if !strings.HasPrefix(path, root) {
			return fmt.Errorf("invalid path %q", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		src, err := f.Open()
		if err != nil {
			return err
		}
		dst, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			_ = src.Close()
			return err
		}
		_, copyErr := io.Copy(dst, src)
		closeErr := dst.Close()
		_ = src.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".restore"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	if copyErr == nil {
		copyErr = out.Sync()
	}
	if closeErr := out.Close(); copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		_ = os.Remove(tmp)
		return copyErr
	}
	return os.Rename(tmp, dst)
}

// replaceTree puts src at dst, replacing what was there.
func replaceTree(src, dst string) error {
	tmp := dst + ".restore"
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	if err := copyTree(src, tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	if err := os.RemoveAll(dst); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func copyTree(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return nil
	}
	return filepath.WalkDir(src, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target)
	})
}
