package platform

import (
	"errors"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
)

// RealHome returns the user's home directory from the system account, not
// HOME, which a launcher may point into a sandbox or workspace.
func RealHome() string {
	if u, err := user.Current(); err == nil && u.HomeDir != "" {
		return u.HomeDir
	}
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return ""
}

// UserDataDir returns the app's data directory under the real home. On macOS
// that is ~/Library/Application Support/<app>; other systems return an error so
// callers keep mygo's own path.
func UserDataDir(app string) (string, error) {
	if override := os.Getenv("MALLOWEN_DATA_DIR"); override != "" {
		if err := os.MkdirAll(override, 0o755); err != nil {
			return "", err
		}
		return override, nil
	}
	if runtime.GOOS != "darwin" {
		return "", errors.New("not macOS")
	}
	home := RealHome()
	if home == "" {
		return "", errors.New("no home directory")
	}
	dir := filepath.Join(home, "Library", "Application Support", app)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// Migrate copies oldDir to newDir when the new directory has no database and
// the old one does. It never overwrites a database that already exists.
func Migrate(oldDir, newDir string) error {
	if oldDir == "" || newDir == "" || oldDir == newDir {
		return nil
	}
	if _, err := os.Stat(filepath.Join(newDir, "mallowen.db")); err == nil {
		return nil
	}
	if _, err := os.Stat(filepath.Join(oldDir, "mallowen.db")); err != nil {
		return nil
	}
	return copyDir(oldDir, newDir)
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		info, err := d.Info()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}
