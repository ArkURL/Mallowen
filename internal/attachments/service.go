package attachments

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"time"

	"github.com/arkurl/Mallowen/internal/domain"
	"github.com/arkurl/Mallowen/internal/store/sqlite"
)

// Service stores images in a content-addressed directory and their metadata in
// SQLite.
type Service struct {
	store *sqlite.Store
	dir   string
}

func New(store *sqlite.Store, dir string) (*Service, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Service{store: store, dir: dir}, nil
}

// Add writes data to the blob store and records its metadata.
func (s *Service) Add(ctx context.Context, filename, mime string, data []byte, width, height int) (domain.Attachment, error) {
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	if err := s.write(sha, data); err != nil {
		return domain.Attachment{}, err
	}
	a := domain.Attachment{
		ID: domain.NewID(), Sha256: sha, Mime: mime, Bytes: int64(len(data)),
		Width: width, Height: height, Filename: filename, CreatedAt: time.Now().UnixMicro(),
	}
	if err := s.store.CreateAttachment(ctx, a); err != nil {
		return domain.Attachment{}, err
	}
	return a, nil
}

func (s *Service) Get(ctx context.Context, id string) (domain.Attachment, []byte, error) {
	a, err := s.store.GetAttachment(ctx, id)
	if err != nil {
		return domain.Attachment{}, nil, err
	}
	data, err := os.ReadFile(s.path(a.Sha256))
	if err != nil {
		return domain.Attachment{}, nil, err
	}
	return a, data, nil
}

func (s *Service) write(sha string, data []byte) error {
	path := s.path(sha)
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Service) path(sha string) string {
	if len(sha) < 2 {
		return filepath.Join(s.dir, sha)
	}
	return filepath.Join(s.dir, sha[:2], sha)
}
