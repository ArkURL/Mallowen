package relay

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	// ErrBackupNotConfigured means no backup directory was configured.
	ErrBackupNotConfigured = errors.New("relay: backup directory is not configured")
	// ErrBackupRunning means another backup is already running.
	ErrBackupRunning = errors.New("relay: backup is already running")
)

// BackupStatus describes the backup loop and last backup result.
type BackupStatus struct {
	Configured     bool   `json:"configured"`
	Directory      string `json:"directory,omitempty"`
	EverySeconds   int64  `json:"every_seconds,omitempty"`
	Keep           int    `json:"keep,omitempty"`
	Running        bool   `json:"running"`
	LastBackupAt   int64  `json:"last_backup_at,omitempty"`
	LastBackupFile string `json:"last_backup_file,omitempty"`
	LastError      string `json:"last_error,omitempty"`
}

// SetBackupConfig configures automatic backups for RunBackupLoop and the
// admin panel. An empty dir disables backups.
func (s *Server) SetBackupConfig(dir string, every time.Duration, keep int) {
	dir = strings.TrimSpace(dir)
	if every <= 0 {
		every = 24 * time.Hour
	}
	if keep <= 0 {
		keep = 7
	}
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	s.backupDir = dir
	s.backupEvery = every
	s.backupKeep = keep
}

// BackupStatus returns the current backup state.
func (s *Server) BackupStatus() BackupStatus {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	return BackupStatus{
		Configured:     s.backupDir != "",
		Directory:      s.backupDir,
		EverySeconds:   int64(s.backupEvery / time.Second),
		Keep:           s.backupKeep,
		Running:        s.backupRunning,
		LastBackupAt:   s.lastBackupAt,
		LastBackupFile: s.lastBackupFile,
		LastError:      s.lastBackupErr,
	}
}

// RunBackupLoop writes an initial backup and then one every backupEvery
// until ctx is canceled.
func (s *Server) RunBackupLoop(ctx context.Context) {
	status := s.BackupStatus()
	if !status.Configured {
		return
	}
	every := time.Duration(status.EverySeconds) * time.Second
	if every <= 0 {
		every = 24 * time.Hour
	}
	if err := s.BackupNow(ctx); err != nil && ctx.Err() == nil {
		s.logger.Error("backup", "error", err)
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.BackupNow(ctx); err != nil && ctx.Err() == nil {
				s.logger.Error("backup", "error", err)
			}
		}
	}
}

// BackupNow writes one backup archive synchronously and updates status.
func (s *Server) BackupNow(ctx context.Context) error {
	s.backupMu.Lock()
	dir := s.backupDir
	keep := s.backupKeep
	if dir == "" {
		s.backupMu.Unlock()
		return ErrBackupNotConfigured
	}
	if s.backupRunning {
		s.backupMu.Unlock()
		return ErrBackupRunning
	}
	s.backupRunning = true
	s.backupMu.Unlock()

	finish := func(err error) error {
		s.backupMu.Lock()
		s.backupRunning = false
		if err != nil {
			s.lastBackupErr = truncateBackupError(err.Error())
		} else {
			s.lastBackupErr = ""
		}
		s.backupMu.Unlock()
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return finish(err)
	}
	name := filepath.Join(dir, backupPrefix+time.Now().UTC().Format("20060102T150405Z")+".zip")
	if err := BackupArchive(ctx, s.store, s.blobs, name); err != nil {
		s.logger.Error("backup", "error", err)
		return finish(err)
	}
	if err := pruneBackups(dir, keep); err != nil {
		s.logger.Error("prune backups", "error", err)
	}
	s.backupMu.Lock()
	s.backupRunning = false
	s.lastBackupAt = time.Now().UnixMicro()
	s.lastBackupFile = filepath.Base(name)
	s.lastBackupErr = ""
	s.backupMu.Unlock()
	s.logger.Info("backup written", "path", name)
	return nil
}

// TriggerBackup starts a backup in the background for the admin panel.
func (s *Server) TriggerBackup() error {
	status := s.BackupStatus()
	if !status.Configured {
		return ErrBackupNotConfigured
	}
	if status.Running {
		return ErrBackupRunning
	}
	go func() {
		if err := s.BackupNow(context.Background()); err != nil {
			s.logger.Error("backup", "error", err)
		}
	}()
	return nil
}

func truncateBackupError(msg string) string {
	msg = strings.TrimSpace(msg)
	if len(msg) > 500 {
		msg = msg[:500]
	}
	return msg
}
