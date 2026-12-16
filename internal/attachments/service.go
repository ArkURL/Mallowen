package attachments

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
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

// Has reports whether the blob store already holds the picture.
func (s *Service) Has(sha string) bool {
	if sha == "" {
		return false
	}
	_, err := os.Stat(s.path(sha))
	return err == nil
}

// PutBlob writes a picture into the blob store under its content hash, as
// an import or a restored backup does. Its metadata row is written with the
// rest of the snapshot.
func (s *Service) PutBlob(sha string, data []byte) error {
	if sha == "" {
		return os.ErrInvalid
	}
	sum := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), sha) {
		return fmt.Errorf("attachments: blob %s failed content hash check", sha)
	}
	return s.write(sha, data)
}

// CopyTo copies the blob files into dir, keeping their two-letter folders.
func (s *Service) CopyTo(dir string) error {
	return filepath.WalkDir(s.dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || strings.HasSuffix(d.Name(), ".tmp") {
			return nil
		}
		rel, err := filepath.Rel(s.dir, path)
		if err != nil {
			return err
		}
		dst := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o644)
	})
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

// attachmentURL is how a comment refers to a stored picture.
const attachmentURL = "mallowen://attachment/"

// cleanupGrace keeps a paste made moments ago from being swept by a cleanup
// running beside it: its file is written before its row.
const cleanupGrace = 10 * time.Minute

// Cleanup removes the attachments no comment refers to, then the picture
// files no attachment refers to. It reports how many of each it removed.
// Rows and files younger than the grace period stay, for a paste still in
// progress or a comment not sent yet.
func (s *Service) Cleanup(ctx context.Context) (rows, files int, err error) {
	return s.cleanup(ctx, cleanupGrace)
}

// cleanup is Cleanup with a caller's grace period, as a test keeping none.
func (s *Service) cleanup(ctx context.Context, grace time.Duration) (rows, files int, err error) {
	comments, err := s.store.ListAllComments(ctx)
	if err != nil {
		return 0, 0, err
	}
	referenced := make(map[string]bool)
	for _, c := range comments {
		eachAttachmentID(c.BodyMD, func(id string) {
			referenced[id] = true
		})
	}
	list, err := s.store.ListAttachments(ctx)
	if err != nil {
		return 0, 0, err
	}
	now := time.Now()
	live := make(map[string]bool, len(list))
	for _, a := range list {
		if referenced[a.ID] || now.Sub(time.UnixMicro(a.CreatedAt)) < grace {
			live[a.Sha256] = true
			continue
		}
		if err := s.store.DeleteAttachment(ctx, a.ID); err != nil {
			return rows, files, err
		}
		rows++
	}

	err = filepath.WalkDir(s.dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return nil
		}
		name := d.Name()
		if len(name) != 64 || strings.HasSuffix(name, ".tmp") {
			return nil
		}
		if live[name] {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil || now.Sub(info.ModTime()) < grace {
			return nil
		}
		if os.Remove(path) == nil {
			files++
		}
		return nil
	})
	if err != nil {
		return rows, files, err
	}
	// Keep the two-letter folders only while they hold pictures.
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return rows, files, err
	}
	for _, e := range entries {
		if e.IsDir() {
			_ = os.Remove(filepath.Join(s.dir, e.Name()))
		}
	}
	return rows, files, nil
}

// eachAttachmentID calls fn for each attachment a Markdown or HTML comment
// refers to, as ![name](mallowen://attachment/id) or src="mallowen://attachment/id".
func eachAttachmentID(body string, fn func(string)) {
	for {
		i := strings.Index(body, attachmentURL)
		if i < 0 {
			return
		}
		body = body[i+len(attachmentURL):]
		end := strings.IndexFunc(body, func(r rune) bool {
			return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '-')
		})
		id := body
		if end >= 0 {
			id, body = body[:end], body[end:]
		} else {
			body = ""
		}
		if id != "" {
			fn(id)
		}
	}
}
