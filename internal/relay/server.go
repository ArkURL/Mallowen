package relay

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/arkurl/Mallowen/internal/syncer"
)

const (
	// DefaultMaxBlob is the default attachment size limit.
	DefaultMaxBlob = 25 << 20
	// DefaultBlobQuota is the default attachment storage per workspace.
	DefaultBlobQuota = 5 << 30
	maxPushOps       = 500
	maxPushBody      = 8 << 20
	maxSnapshot      = 64 << 20
)

// Server is the relay's HTTP surface.
type Server struct {
	store   *Store
	blobs   string
	maxBlob int64
	logger  *log.Logger
	handler http.Handler
	// pairLimit bounds pairing claims per address; apiLimit bounds requests
	// per device.
	pairLimit *rateLimiter
	apiLimit  *rateLimiter
	// blobQuota caps attachment bytes; zero means unlimited. gcGrace is how
	// long an unreferenced blob survives before it is pruned.
	blobQuota int64
	gcGrace   time.Duration
	gcMu      sync.Mutex
	lastGC    time.Time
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
	s := &Server{
		store: store, blobs: dir, maxBlob: maxBlob, logger: logger,
		pairLimit: newRateLimiter(0.5, 10),
		apiLimit:  newRateLimiter(100, 200),
		blobQuota: DefaultBlobQuota,
		gcGrace:   7 * 24 * time.Hour,
	}
	s.handler = s.routes()
	return s, nil
}

// Handler serves the relay API.
func (s *Server) Handler() http.Handler { return s.handler }

// SetBlobQuota caps the attachment storage of the workspace. Zero means no
// cap.
func (s *Server) SetBlobQuota(bytes int64) {
	if bytes >= 0 {
		s.blobQuota = bytes
	}
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.health)
	mux.HandleFunc("/v1/ops", s.ops)
	mux.HandleFunc("/v1/snapshot", s.snapshot)
	mux.HandleFunc("/v1/blobs/", s.blob)
	mux.HandleFunc("/v1/pairings", s.pairings)
	mux.HandleFunc("/v1/pairings/", s.pairings)
	mux.HandleFunc("/v1/devices", s.devices)
	mux.HandleFunc("/v1/devices/", s.devices)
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
	// Operations behind the snapshot were compacted, so a cursor older than
	// it cannot be served. The device downloads the snapshot instead.
	if info, err := s.store.LatestSnapshot(r.Context()); err == nil && since < info.Seq {
		writeError(w, http.StatusGone, "snapshot_required", "operations before the snapshot were compacted")
		return
	} else if err != nil && !errors.Is(err, ErrNotFound) {
		s.fail(w, err)
		return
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
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		s.getSnapshot(w, r)
	case http.MethodPut:
		s.putSnapshot(w, r)
	default:
		methodNotAllowed(w, "GET, HEAD, PUT")
	}
}

// getSnapshot serves the workspace's snapshot with the sequence it covers.
// The body is whatever the uploading client wrote; the relay does not
// interpret it.
func (s *Server) getSnapshot(w http.ResponseWriter, r *http.Request) {
	info, err := s.store.LatestSnapshot(r.Context())
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "no snapshot has been uploaded")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	f, err := os.Open(s.snapshotPath(info.Path))
	if err != nil {
		if os.IsNotExist(err) {
			writeError(w, http.StatusNotFound, "not_found", "snapshot file is missing")
			return
		}
		s.fail(w, err)
		return
	}
	defer f.Close()
	w.Header().Set(syncer.SnapshotSeqHeader, strconv.FormatInt(info.Seq, 10))
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, info.Path, time.UnixMicro(info.CreatedAt), f)
}

// putSnapshot stores a snapshot covering X-Mallowen-Seq. The sequence must
// exist in the operation log and must not go back behind the stored one.
func (s *Server) putSnapshot(w http.ResponseWriter, r *http.Request) {
	seq, err := strconv.ParseInt(strings.TrimSpace(r.Header.Get(syncer.SnapshotSeqHeader)), 10, 64)
	if err != nil || seq <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_request", "X-Mallowen-Seq must be a positive integer")
		return
	}
	body := http.MaxBytesReader(w, r.Body, maxSnapshot+1)
	data, err := io.ReadAll(body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "snapshot exceeds the size limit")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_request", "could not read snapshot")
		return
	}
	if int64(len(data)) > maxSnapshot {
		writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "snapshot exceeds the size limit")
		return
	}
	if len(data) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_request", "snapshot is empty")
		return
	}
	maxSeq, err := s.store.MaxOpSeq(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	if seq > maxSeq {
		writeError(w, http.StatusConflict, "snapshot_ahead", "snapshot covers operations the relay does not have")
		return
	}
	name := s.store.WorkspaceID() + "-" + strconv.FormatInt(seq, 10) + ".snap"
	if err := s.writeSnapshot(name, data); err != nil {
		s.fail(w, err)
		return
	}
	previous, err := s.store.SaveSnapshot(r.Context(), seq, name)
	if err != nil {
		_ = os.Remove(s.snapshotPath(name))
		if errors.Is(err, ErrSnapshotStale) {
			writeError(w, http.StatusConflict, "snapshot_stale", "the relay already has a newer snapshot")
			return
		}
		s.fail(w, err)
		return
	}
	if previous != "" && previous != name {
		_ = os.Remove(s.snapshotPath(previous))
	}
	// The snapshot covers everything up to seq, so the operations below it
	// are no longer needed. Devices behind it adopt the snapshot.
	if _, err := s.store.DeleteOpsThrough(r.Context(), seq); err != nil {
		s.logger.Printf("relay: compact operations through %d: %v", seq, err)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) snapshotPath(name string) string {
	return filepath.Join(s.blobs, "snapshots", filepath.Base(name))
}

// writeSnapshot writes a snapshot file atomically under the snapshot
// directory.
func (s *Server) writeSnapshot(name string, data []byte) error {
	dir := filepath.Dir(s.snapshotPath(name))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".snapshot-*")
	if err != nil {
		return err
	}
	path := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(path)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	return os.Rename(path, s.snapshotPath(name))
}

func (s *Server) blob(w http.ResponseWriter, r *http.Request) {
	device, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	sha := strings.TrimPrefix(r.URL.Path, "/v1/blobs/")
	if sha == "retain" {
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		s.retainBlobs(w, r, device)
		return
	}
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
	case http.MethodGet, http.MethodHead:
		s.getBlob(w, r, sha)
	default:
		methodNotAllowed(w, "GET, HEAD, PUT")
	}
}

// retainBlobs records the attachments a device still holds and prunes blobs
// no device references any more.
func (s *Server) retainBlobs(w http.ResponseWriter, r *http.Request, device Device) {
	body := http.MaxBytesReader(w, r.Body, 4<<20)
	var req syncer.BlobRetain
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return
	}
	if len(req.Sha256) > 50000 {
		writeError(w, http.StatusBadRequest, "invalid_request", "too many attachments in one request")
		return
	}
	for _, sha := range req.Sha256 {
		if !validBlobSHA(sha) {
			writeError(w, http.StatusBadRequest, "invalid_request", "blob hash must be 64 lowercase hex characters")
			return
		}
	}
	if err := s.store.ReplaceBlobRefs(r.Context(), device.ID, req.Sha256); err != nil {
		s.fail(w, err)
		return
	}
	s.maybePruneBlobs(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

// maybePruneBlobs removes attachments no device references after the grace
// period, at most once an hour.
func (s *Server) maybePruneBlobs(ctx context.Context) {
	s.gcMu.Lock()
	if !s.lastGC.IsZero() && time.Since(s.lastGC) < time.Hour {
		s.gcMu.Unlock()
		return
	}
	s.lastGC = time.Now()
	s.gcMu.Unlock()

	grace := s.gcGrace
	if grace <= 0 {
		grace = 7 * 24 * time.Hour
	}
	shas, err := s.store.PruneBlobs(ctx, time.Now().Add(-grace).UnixMicro())
	if err != nil {
		s.logger.Printf("relay: prune blobs: %v", err)
		return
	}
	for _, sha := range shas {
		_ = os.Remove(s.blobPath(sha))
	}
	if len(shas) > 0 {
		s.logger.Printf("relay: pruned %d unused blobs", len(shas))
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
	if s.blobQuota > 0 {
		_, statErr := os.Stat(s.blobPath(sha))
		switch {
		case os.IsNotExist(statErr):
			used, err := s.store.BlobBytes(r.Context())
			if err != nil {
				s.fail(w, err)
				return
			}
			if used+int64(len(data)) > s.blobQuota {
				writeError(w, http.StatusRequestEntityTooLarge, "quota_exceeded", "attachment storage is full")
				return
			}
		case statErr != nil:
			s.fail(w, statErr)
			return
		}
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

func (s *Server) pairings(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/v1/pairings"), "/")
	if path == "" {
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		s.createPairing(w, r)
		return
	}
	parts := strings.Split(path, "/")
	if len(parts) == 2 && parts[1] == "claim" {
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		s.claimPairing(w, r, parts[0])
		return
	}
	if len(parts) == 2 && parts[1] == "confirm" {
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		s.confirmPairing(w, r, parts[0])
		return
	}
	if len(parts) == 2 && parts[1] == "complete" {
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		s.completePairing(w, r)
		return
	}
	if len(parts) == 1 {
		if r.Method != http.MethodGet {
			methodNotAllowed(w, "GET")
			return
		}
		s.pairingStatus(w, r, parts[0])
		return
	}
	writeError(w, http.StatusNotFound, "not_found", "unknown endpoint")
}

func (s *Server) createPairing(w http.ResponseWriter, r *http.Request) {
	device, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	var req syncer.PairingRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	pairing, code, err := s.store.CreatePairing(r.Context(), device, req.PublicKey)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, syncer.PairingCreated{
		PairingID: pairing.ID, Code: code, ExpiresAt: pairing.ExpiresAt,
	})
}

func (s *Server) claimPairing(w http.ResponseWriter, r *http.Request, code string) {
	if !s.pairLimit.allow(clientKey(r)) {
		rateLimited(w)
		return
	}
	var req syncer.PairingClaim
	if !decodeJSON(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.DeviceName)
	if name == "" {
		name = "device"
	}
	platform := strings.TrimSpace(req.Platform)
	if platform == "" {
		platform = "unknown"
	}
	pairing, token, err := s.store.ClaimPairing(r.Context(), code, name, platform, req.PublicKey)
	if err != nil {
		s.pairingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, syncer.PairingJoined{
		PairingID: pairing.ID, InitiatorPublicKey: pairing.InitiatorPublic,
		ExpiresAt: pairing.ExpiresAt, ClaimToken: token,
	})
}

func (s *Server) pairingStatus(w http.ResponseWriter, r *http.Request, id string) {
	device, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	pairing, err := s.store.Pairing(r.Context(), device.ID, id)
	if err != nil {
		s.pairingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, syncer.PairingStatus{
		PairingID: pairing.ID, Status: pairing.Status,
		ClaimerName: pairing.ClaimerName, ClaimerPlatform: pairing.ClaimerPlatform,
		ClaimerPublicKey: pairing.ClaimerPublic, ExpiresAt: pairing.ExpiresAt,
	})
}

func (s *Server) confirmPairing(w http.ResponseWriter, r *http.Request, id string) {
	device, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	var req syncer.PairingConfirm
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.store.ConfirmPairing(r.Context(), device.ID, id, req.SASOK, req.KeyEnvelope); err != nil {
		s.pairingError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) completePairing(w http.ResponseWriter, r *http.Request) {
	if !s.pairLimit.allow(clientKey(r)) {
		rateLimited(w)
		return
	}
	token := pairingToken(r)
	if token == "" {
		w.Header().Set("WWW-Authenticate", "Pairing")
		writeError(w, http.StatusUnauthorized, "unauthorized", "missing pairing token")
		return
	}
	device, token, err := s.store.CompletePairing(r.Context(), token)
	if err != nil {
		s.pairingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, syncer.PairingCompleted{
		DeviceID: device.ID, Token: token, WorkspaceID: device.WorkspaceID,
	})
}

func (s *Server) devices(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/v1/devices"), "/")
	if path != "" {
		if r.Method != http.MethodDelete {
			methodNotAllowed(w, "DELETE")
			return
		}
		device, ok := s.authenticate(w, r)
		if !ok {
			return
		}
		_ = device
		if err := s.store.RevokeDevice(r.Context(), path); err != nil {
			s.fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	if _, ok := s.authenticate(w, r); !ok {
		return
	}
	list, err := s.store.Devices(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	out := syncer.DeviceList{Devices: make([]syncer.DeviceInfo, 0, len(list))}
	for _, d := range list {
		out.Devices = append(out.Devices, syncer.DeviceInfo{
			ID: d.ID, Name: d.Name, Platform: d.Platform,
			CreatedAt: d.CreatedAt, LastSeenAt: d.LastSeenAt, RevokedAt: d.RevokedAt,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) pairingError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrPairingExpired):
		writeError(w, http.StatusGone, "pairing_expired", "pairing has expired")
	case errors.Is(err, ErrPairingConflict):
		writeError(w, http.StatusConflict, "pairing_conflict", "pairing is no longer available")
	case errors.Is(err, ErrSASMismatch):
		writeError(w, http.StatusConflict, "sas_mismatch", "the pairing was rejected")
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "pairing not found")
	case errors.Is(err, ErrUnauthorized):
		w.Header().Set("WWW-Authenticate", "Pairing")
		writeError(w, http.StatusUnauthorized, "unauthorized", "invalid pairing token")
	default:
		s.fail(w, err)
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, value any) bool {
	body := http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(body).Decode(value); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body")
		return false
	}
	return true
}

func pairingToken(r *http.Request) string {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "Pairing "
	if len(h) <= len(prefix) || !strings.EqualFold(h[:len(prefix)], prefix) {
		return ""
	}
	return strings.TrimSpace(h[len(prefix):])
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
	if !s.apiLimit.allow(device.ID) {
		rateLimited(w)
		return Device{}, false
	}
	return device, true
}

// rateLimited answers 429 with a short retry hint.
func rateLimited(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "1")
	writeError(w, http.StatusTooManyRequests, "rate_limited", "too many requests")
}

// clientKey is the address a pairing attempt came from.
func clientKey(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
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
