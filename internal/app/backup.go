package app

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/arkurl/Mallowen/internal/store/sqlite"
)

// BackupArchive writes a portable backup holding the database and every
// picture blob, as a zip. A database backup alone would leave the pictures
// behind, so the archive is what the settings' backup action writes.
func (a *App) BackupArchive(ctx context.Context, path string) error {
	tmp, err := os.MkdirTemp("", "mallowen-backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	if err := a.store.BackupTo(ctx, filepath.Join(tmp, "mallowen.db")); err != nil {
		return err
	}
	if a.attachments != nil {
		if err := a.attachments.CopyTo(filepath.Join(tmp, "blobs")); err != nil {
			return err
		}
	}

	out := path + ".tmp"
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	walkErr := filepath.WalkDir(tmp, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(tmp, p)
		if err != nil {
			return err
		}
		w, err := zw.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	})
	if walkErr == nil {
		walkErr = zw.Close()
	} else {
		_ = zw.Close()
	}
	if closeErr := f.Close(); walkErr == nil {
		walkErr = closeErr
	}
	if walkErr != nil {
		_ = os.Remove(out)
		return walkErr
	}
	return os.Rename(out, path)
}

// RestoreArchive replaces the live data with a backup archive, or with a
// bare SQLite backup from an older version. It validates the snapshot before
// touching the live store.
func (a *App) RestoreArchive(ctx context.Context, path string) error {
	tmp, err := os.MkdirTemp("", "mallowen-restore-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	dbPath := path
	blobsDir := ""
	if strings.EqualFold(filepath.Ext(path), ".zip") {
		if err := unzip(path, tmp); err != nil {
			return fmt.Errorf("read backup: %w", err)
		}
		dbPath = filepath.Join(tmp, "mallowen.db")
		blobsDir = filepath.Join(tmp, "blobs")
	}
	if _, err := os.Stat(dbPath); err != nil {
		return fmt.Errorf("backup has no database: %w", err)
	}
	st, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		return fmt.Errorf("open backup: %w", err)
	}
	snap, err := loadSnapshot(ctx, st)
	_ = st.Close()
	if err != nil {
		return err
	}
	if len(snap.Attachments) > 0 && blobsDir == "" {
		return fmt.Errorf("backup has no picture files")
	}
	for _, meta := range snap.Attachments {
		if len(meta.Sha256) < 2 {
			return fmt.Errorf("attachment %s has an invalid hash", meta.ID)
		}
		file := filepath.Join(blobsDir, meta.Sha256[:2], meta.Sha256)
		data, err := os.ReadFile(file)
		if err != nil {
			return fmt.Errorf("read attachment %s: %w", meta.ID, err)
		}
		snap.Blobs[meta.Sha256] = data
	}
	if err := validateSnapshot(snap); err != nil {
		return err
	}
	if err := a.replaceSnapshot(ctx, snap); err != nil {
		return err
	}
	a.Status = "status.restored"
	return nil
}

func unzip(path, dir string) error {
	zr, err := zip.OpenReader(path)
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
		target := filepath.Join(dir, name)
		if !strings.HasPrefix(target, root) {
			return fmt.Errorf("invalid path %q", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		src, err := f.Open()
		if err != nil {
			return err
		}
		dst, err := os.Create(target)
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
