package relay

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/arkurl/Mallowen/internal/syncer"
)

const (
	// DefaultMaxBlob is the default attachment size limit.
	DefaultMaxBlob = 25 << 20
	maxPushOps     = 500
	maxPushBody    = 8 << 20
)

// Server is the relay's HTTP surface.
type Server struct {
	store   *Store
	blobs   string
	maxBlob int64
	logger  *log.Logger
	handler http.Handler
}

// New builds a server over store, writing blobs under dir. A zero maxBlob
// uses DefaultMaxBlob. A nil logger discards request logs.
func New(store *Store, dir string, maxBlob int64, logger *log.Logger) (*Server, error) {
	if store == nil {
		return nil, errors.New("relay: nil store")
	}
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("relay: empty blob directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if maxBlob <= 0 {
		maxBlob = DefaultMaxBlob
	}
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	s := &Server{store: store, blobs: dir, maxBlob: maxBlob, logger: logger}
	s.handler = s.routes()
	return s, nil
}

// Handler serves the relay API.
func (s *Server) Handler() http.Handler { return s.handler }

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.health)
	mux.HandleFunc("/v1/ops", s.ops)
	mux.HandleFunc("/v1/snapshot", s.snapshot)
	mux.HandleFunc("/v1/blobs/", s.blob)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "unknown endpoint")
	})
	return s.withLogging(mux)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, "ok\n")
}

func (s *Server) ops(w http.ResponseWriter, r *http.Request) {
	device, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodPost:
		s.push(w, r, device)
	case http.MethodGet:
		s.pull(w, r)
	default:
		methodNotAllowed(w, "GET, POST")
	}
}

func (s *Server) push(w http.ResponseWriter, r *http.Request, device Device) {
	var req syncer.PushRequest
	body := http.MaxBytesReader(w, r.Body, maxPushBody)
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "push body is too large")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	if len(req.Ops) > maxPushOps {
		writeError(w, http.StatusBadRequest, "invalid_request", "at most 500 operations per push")
		return
	}
	result, err := s.store.PushOps(r.Context(), device, req.Ops)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) pull(w http.ResponseWriter, r *http.Request) {
	since := int64(0)
	if v := r.URL.Query().Get("since"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "invalid_request", "since must be a non-negative integer")
			return
		}
		since = n
	}
	limit := 500
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "invalid_request", "limit must be between 1 and 500")
			return
		}
		if n > 500 {
			n = 500
		}
		limit = n
	}
	result, err := s.store.PullOps(r.Context(), since, limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) snapshot(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authenticate(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	writeError(w, http.StatusNotFound, "not_found", "snapshot is not available")
}

func (s *Server) blob(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authenticate(w, r); !ok {
		return
	}
	sha := strings.TrimPrefix(r.URL.Path, "/v1/blobs/")
	if sha == "" || strings.Contains(sha, "/") {
		writeError(w, http.StatusNotFound, "not_found", "unknown blob")
		return
	}
	if !validBlobSHA(sha) {
		writeError(w, http.StatusBadRequest, "invalid_request", "blob hash must be 64 lowercase hex characters")
		return
	}
	switch r.Method {
	case http.MethodPut:
		s.putBlob(w, r, sha)
	case http.MethodGet:
		s.getBlob(w, r, sha)
	default:
		methodNotAllowed(w, "GET, PUT")
	}
}

func (s *Server) putBlob(w http.ResponseWriter, r *http.Request, sha string) {
	body := http.MaxBytesReader(w, r.Body, s.maxBlob+1)
	data, err := io.ReadAll(body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "blob exceeds the size limit")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_request", "could not read blob")
		return
	}
	if int64(len(data)) > s.maxBlob {
		writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "blob exceeds the size limit")
		return
	}
	if got := blobHash(data); got != sha {
		writeError(w, http.StatusBadRequest, "blob_hash_mismatch", "blob does not match its hash")
		return
	}
	created, err := s.storeBlob(sha, data)
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := s.store.RecordBlob(r.Context(), sha, int64(len(data))); err != nil {
		s.fail(w, err)
		return
	}
	if created {
		w.WriteHeader(http.StatusCreated)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) getBlob(w http.ResponseWriter, r *http.Request, sha string) {
	f, err := os.Open(s.blobPath(sha))
	if err != nil {
		if os.IsNotExist(err) {
			writeError(w, http.StatusNotFound, "not_found", "unknown blob")
			return
		}
		s.fail(w, err)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		s.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	http.ServeContent(w, r, sha, info.ModTime(), f)
}

func (s *Server) blobPath(sha string) string {
	return filepath.Join(s.blobs, sha[:2], sha)
}

// storeBlob writes a verified blob under its hash and reports whether the
// file was new.
func (s *Server) storeBlob(sha string, data []byte) (bool, error) {
	path := s.blobPath(sha)
	if _, err := os.Stat(path); err == nil {
		return false, nil
	} else if !os.IsNotExist(err) {
		return false, err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return false, err
	}
	name := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(name)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return false, err
	}
	if err := tmp.Chmod(0o644); err != nil {
		cleanup()
		return false, err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return false, err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return false, err
	}
	return true, nil
}

func (s *Server) authenticate(w http.ResponseWriter, r *http.Request) (Device, bool) {
	token := bearerToken(r)
	if token == "" {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing device token")
		return Device{}, false
	}
	device, err := s.store.Authenticate(r.Context(), token)
	if err != nil {
		switch {
		case errors.Is(err, ErrUnauthorized):
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid device token")
		case errors.Is(err, ErrForbidden):
			writeError(w, http.StatusForbidden, "forbidden", "device is revoked")
		default:
			s.fail(w, err)
		}
		return Device{}, false
	}
	return device, true
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	s.logger.Printf("relay: %v", err)
	writeError(w, http.StatusInternalServerError, "internal", "internal server error")
}

func (s *Server) withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Mallowen-Server-Version", "1")
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		status := sw.status
		if status == 0 {
			status = http.StatusOK
		}
		s.logger.Printf("%s %s %d %s", r.Method, r.URL.Path, status, time.Since(start).Round(time.Millisecond))
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

type errorBody struct {
	Error   string `json:"error"`
	Message string `json:"message,omitempty"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(errorBody{Error: code, Message: message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeError(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
}

func bearerToken(r *http.Request) string {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(h) <= len("Bearer ") || !strings.EqualFold(h[:len("Bearer ")], "Bearer ") {
		return ""
	}
	return strings.TrimSpace(h[len("Bearer "):])
}

func validBlobSHA(sha string) bool {
	if len(sha) != 64 {
		return false
	}
	for _, c := range sha {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
