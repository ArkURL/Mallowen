package syncer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/arkurl/Mallowen/internal/domain"
	"github.com/arkurl/Mallowen/internal/e2ee"
	protocol "github.com/arkurl/mallowen-protocol"
)

// APIError is a non-2xx response from the relay.
type APIError struct {
	StatusCode int
	Code       string
	Message    string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("sync: %s (%d)", e.Message, e.StatusCode)
	}
	if e.Code != "" {
		return fmt.Sprintf("sync: %s (%d)", e.Code, e.StatusCode)
	}
	return fmt.Sprintf("sync: HTTP %d", e.StatusCode)
}

// Client talks to one sync server. It carries no sync state; callers decide
// which pending operations to push and where to store the pull cursor.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
	// Keyring enables end-to-end encryption. When nil the client speaks the
	// plaintext v1 protocol.
	Keyring *e2ee.Keyring
}

// NewClient validates a server URL and returns a client with a bounded HTTP
// timeout. Token may be empty before a device is paired.
func NewClient(baseURL, token string) (*Client, error) {
	baseURL = strings.TrimSpace(baseURL)
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("sync: invalid server URL %q", baseURL)
	}
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Token:   token,
		HTTP:    &http.Client{Timeout: 60 * time.Second},
	}, nil
}

// PushOps sends local operations. Remote operations are ignored, so a caller
// can pass everything without risking a pull being pushed back.
func (c *Client) PushOps(ctx context.Context, ops []domain.Op) (protocol.PushResult, error) {
	request := protocol.PushRequest{Ops: make([]protocol.Op, 0, len(ops))}
	for _, op := range ops {
		if op.Remote {
			continue
		}
		wire := FromDomain(op)
		if c.Keyring != nil {
			value, err := encryptOpValue(c.Keyring, wire.Value)
			if err != nil {
				return protocol.PushResult{}, err
			}
			wire.Value = value
		}
		request.Ops = append(request.Ops, wire)
	}
	if len(request.Ops) == 0 {
		return protocol.PushResult{}, nil
	}
	var result protocol.PushResult
	if err := c.doJSON(ctx, http.MethodPost, "/v1/ops", request, &result); err != nil {
		return protocol.PushResult{}, err
	}
	return result, nil
}

// PullOps asks for operations after cursor. The returned operations are
// marked remote and carry the server's sequence.
func (c *Client) PullOps(ctx context.Context, cursor int64, limit int) (protocol.PullResult, error) {
	if cursor < 0 {
		return protocol.PullResult{}, fmt.Errorf("sync: negative cursor")
	}
	if limit <= 0 {
		limit = 500
	}
	query := url.Values{}
	query.Set("since", strconv.FormatInt(cursor, 10))
	query.Set("limit", strconv.Itoa(limit))
	var result protocol.PullResult
	if err := c.doJSON(ctx, http.MethodGet, "/v1/ops?"+query.Encode(), nil, &result); err != nil {
		return protocol.PullResult{}, err
	}
	if c.Keyring != nil {
		for i := range result.Ops {
			value, err := decryptOpValue(c.Keyring, result.Ops[i].Value)
			if err != nil {
				return protocol.PullResult{}, fmt.Errorf("sync: decrypt op %s: %w", result.Ops[i].ID, err)
			}
			result.Ops[i].Value = value
		}
	}
	return result, nil
}

// Snapshot downloads the relay's snapshot and the sequence it covers.
func (c *Client) Snapshot(ctx context.Context) (Snapshot, error) {
	resp, err := c.do(ctx, http.MethodGet, "/v1/snapshot", nil, "")
	if err != nil {
		return Snapshot{}, err
	}
	defer resp.Body.Close()
	seq, err := strconv.ParseInt(resp.Header.Get(protocol.SnapshotSeqHeader), 10, 64)
	if err != nil || seq < 0 {
		return Snapshot{}, fmt.Errorf("sync: snapshot has no valid sequence")
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return Snapshot{}, err
	}
	if c.Keyring != nil {
		if !e2ee.IsEncrypted(data) {
			return Snapshot{}, fmt.Errorf("sync: plaintext snapshot rejected")
		}
		plain, err := c.Keyring.Decrypt(data)
		if err != nil {
			return Snapshot{}, err
		}
		data = plain
	}
	return Snapshot{Seq: seq, Data: data}, nil
}

// SnapshotSeq reports the sequence the relay's snapshot covers, without
// downloading it. A relay with no snapshot answers 404.
func (c *Client) SnapshotSeq(ctx context.Context) (int64, error) {
	resp, err := c.doWithAuth(ctx, http.MethodHead, "/v1/snapshot", nil, "", "")
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	seq, err := strconv.ParseInt(strings.TrimSpace(resp.Header.Get(protocol.SnapshotSeqHeader)), 10, 64)
	if err != nil || seq <= 0 {
		return 0, fmt.Errorf("sync: snapshot has no valid sequence")
	}
	return seq, nil
}

// PutSnapshot uploads a snapshot covering seq. The relay keeps the newest
// one and refuses an older upload.
func (c *Client) PutSnapshot(ctx context.Context, seq int64, data []byte) error {
	if seq <= 0 {
		return fmt.Errorf("sync: snapshot sequence must be positive")
	}
	if len(data) == 0 {
		return fmt.Errorf("sync: empty snapshot")
	}
	payload := data
	if c.Keyring != nil {
		sealed, err := c.Keyring.Encrypt(data)
		if err != nil {
			return err
		}
		payload = sealed
	}
	headers := http.Header{}
	headers.Set(protocol.SnapshotSeqHeader, strconv.FormatInt(seq, 10))
	resp, err := c.doHeaders(ctx, http.MethodPut, "/v1/snapshot", payload, "application/octet-stream", "", headers)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// HasBlob reports whether the relay already holds an attachment, so a
// device does not upload bytes it sent before.
func (c *Client) HasBlob(ctx context.Context, sha string) (bool, error) {
	path := sha
	if c.Keyring != nil {
		key, err := c.Keyring.BlobKey(sha)
		if err != nil {
			return false, err
		}
		path = key
	}
	resp, err := c.do(ctx, http.MethodHead, "/v1/blobs/"+url.PathEscape(path), nil, "")
	if err != nil {
		var api *APIError
		if errors.As(err, &api) && api.StatusCode == http.StatusNotFound {
			return false, nil
		}
		return false, err
	}
	return true, resp.Body.Close()
}

// RetainBlobs tells the relay which attachments this device still holds.
// Blobs no device lists are pruned after the relay's grace period.
func (c *Client) RetainBlobs(ctx context.Context, shas []string) error {
	mapped := shas
	if c.Keyring != nil {
		mapped = make([]string, 0, len(shas))
		for _, sha := range shas {
			if sha == "" {
				continue
			}
			key, err := c.Keyring.BlobKey(sha)
			if err != nil {
				return err
			}
			mapped = append(mapped, key)
		}
	}
	body := protocol.BlobRetain{Sha256: mapped}
	return c.doJSON(ctx, http.MethodPost, "/v1/blobs/retain", body, nil)
}

// PutBlob uploads an attachment by its content hash.
func (c *Client) PutBlob(ctx context.Context, sha string, data []byte) error {
	if sha == "" {
		return fmt.Errorf("sync: empty blob hash")
	}
	path := sha
	payload := data
	headers := http.Header{}
	if c.Keyring != nil {
		key, err := c.Keyring.BlobKey(sha)
		if err != nil {
			return err
		}
		sealed, err := c.Keyring.Encrypt(data)
		if err != nil {
			return err
		}
		path = key
		payload = sealed
		headers.Set(protocol.BlobEncryptedHeader, "1")
	}
	resp, err := c.doHeaders(ctx, http.MethodPut, "/v1/blobs/"+url.PathEscape(path), payload, "application/octet-stream", "", headers)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// verifyBlobHash checks that downloaded attachment bytes match the content
// hash the caller asked for.
func verifyBlobHash(sha string, data []byte) error {
	sum := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), strings.TrimSpace(sha)) {
		return fmt.Errorf("sync: blob %s failed content hash check", sha)
	}
	return nil
}

// GetBlob downloads an attachment by its content hash.
func (c *Client) GetBlob(ctx context.Context, sha string) ([]byte, error) {
	if sha == "" {
		return nil, fmt.Errorf("sync: empty blob hash")
	}
	if c.Keyring == nil {
		resp, err := c.do(ctx, http.MethodGet, "/v1/blobs/"+url.PathEscape(sha), nil, "")
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, err
		}
		if err := verifyBlobHash(sha, data); err != nil {
			return nil, err
		}
		return data, nil
	}
	paths, err := c.Keyring.BlobKeys(sha)
	if err != nil {
		return nil, err
	}
	var lastErr error
	for _, path := range paths {
		resp, err := c.do(ctx, http.MethodGet, "/v1/blobs/"+url.PathEscape(path), nil, "")
		if err != nil {
			var api *APIError
			if errors.As(err, &api) && api.StatusCode == http.StatusNotFound {
				lastErr = err
				continue
			}
			return nil, err
		}
		data, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		if !e2ee.IsEncrypted(data) {
			return nil, fmt.Errorf("sync: plaintext blob %s rejected", sha)
		}
		plain, decErr := c.Keyring.Decrypt(data)
		if decErr != nil {
			return nil, decErr
		}
		if err := verifyBlobHash(sha, plain); err != nil {
			return nil, err
		}
		return plain, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, &APIError{StatusCode: http.StatusNotFound, Code: "not_found"}
}

// CreatePairing asks the relay for a code another device can claim.
func (c *Client) CreatePairing(ctx context.Context, req protocol.PairingRequest) (protocol.PairingCreated, error) {
	var out protocol.PairingCreated
	if err := c.doJSON(ctx, http.MethodPost, "/v1/pairings", req, &out); err != nil {
		return protocol.PairingCreated{}, err
	}
	return out, nil
}

// ClaimPairing joins a pairing with its code. It needs no bearer token.
func (c *Client) ClaimPairing(ctx context.Context, code string, req protocol.PairingClaim) (protocol.PairingJoined, error) {
	var out protocol.PairingJoined
	if err := c.doJSON(ctx, http.MethodPost, "/v1/pairings/"+url.PathEscape(code)+"/claim", req, &out); err != nil {
		return protocol.PairingJoined{}, err
	}
	return out, nil
}

// PairingStatus polls a pairing the authenticated device started.
func (c *Client) PairingStatus(ctx context.Context, id string) (protocol.PairingStatus, error) {
	var out protocol.PairingStatus
	if err := c.doJSON(ctx, http.MethodGet, "/v1/pairings/"+url.PathEscape(id), nil, &out); err != nil {
		return protocol.PairingStatus{}, err
	}
	return out, nil
}

// ConfirmPairing accepts or rejects the device that claimed a pairing.
func (c *Client) ConfirmPairing(ctx context.Context, id string, req protocol.PairingConfirm) error {
	return c.doJSON(ctx, http.MethodPost, "/v1/pairings/"+url.PathEscape(id)+"/confirm", req, nil)
}

// CompletePairing turns a claim token into a device token.
func (c *Client) CompletePairing(ctx context.Context, id, claimToken string) (protocol.PairingCompleted, error) {
	var out protocol.PairingCompleted
	if err := c.doJSONAuth(ctx, http.MethodPost, "/v1/pairings/"+url.PathEscape(id)+"/complete", nil, "Pairing "+claimToken, "", &out); err != nil {
		return protocol.PairingCompleted{}, err
	}
	return out, nil
}

// Devices lists the workspace's paired devices.
func (c *Client) Devices(ctx context.Context) (protocol.DeviceList, error) {
	var out protocol.DeviceList
	if err := c.doJSON(ctx, http.MethodGet, "/v1/devices", nil, &out); err != nil {
		return protocol.DeviceList{}, err
	}
	return out, nil
}

// RevokeDevice stops a device from syncing.
func (c *Client) RevokeDevice(ctx context.Context, id string) error {
	return c.doJSON(ctx, http.MethodDelete, "/v1/devices/"+url.PathEscape(id), nil, nil)
}

// RenameDevice changes a device's display name.
func (c *Client) RenameDevice(ctx context.Context, id, name string) error {
	return c.doJSON(ctx, http.MethodPatch, "/v1/devices/"+url.PathEscape(id), protocol.DeviceRename{Name: name}, nil)
}

// WorkspaceKey fetches the keyring envelope addressed to this device.
func (c *Client) WorkspaceKey(ctx context.Context) (protocol.WorkspaceKey, error) {
	var out protocol.WorkspaceKey
	if err := c.doJSON(ctx, http.MethodGet, "/v1/key", nil, &out); err != nil {
		return protocol.WorkspaceKey{}, err
	}
	return out, nil
}

// UpdateWorkspaceKey publishes a rotated keyring envelope for every active
// device.
func (c *Client) UpdateWorkspaceKey(ctx context.Context, update protocol.WorkspaceKeyUpdate) error {
	return c.doJSON(ctx, http.MethodPut, "/v1/key", update, nil)
}

func (c *Client) doJSON(ctx context.Context, method, path string, in, out any) error {
	return c.doJSONAuth(ctx, method, path, in, "", "", out)
}

func (c *Client) doJSONAuth(ctx context.Context, method, path string, in any, auth, contentType string, out any) error {
	var body []byte
	var err error
	if in != nil {
		body, err = json.Marshal(in)
		if err != nil {
			return err
		}
	}
	if contentType == "" {
		contentType = "application/json"
	}
	resp, err := c.doWithAuth(ctx, method, path, body, contentType, auth)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) do(ctx context.Context, method, path string, body []byte, contentType string) (*http.Response, error) {
	return c.doWithAuth(ctx, method, path, body, contentType, "")
}

func (c *Client) doWithAuth(ctx context.Context, method, path string, body []byte, contentType, auth string) (*http.Response, error) {
	return c.doHeaders(ctx, method, path, body, contentType, auth, nil)
}

func (c *Client) doHeaders(ctx context.Context, method, path string, body []byte, contentType, auth string, headers http.Header) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, reader)
	if err != nil {
		return nil, err
	}
	for name, values := range headers {
		req.Header[name] = values
	}
	if auth == "" && c.Token != "" {
		auth = "Bearer " + c.Token
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 60 * time.Second}
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		limited := io.LimitReader(resp.Body, 64<<10)
		raw, _ := io.ReadAll(limited)
		api := &APIError{StatusCode: resp.StatusCode}
		var payload protocol.ErrorResponse
		if json.Unmarshal(raw, &payload) == nil {
			api.Code, api.Message = payload.Error, payload.Message
		}
		if api.Code == "" && api.Message == "" {
			api.Message = strings.TrimSpace(string(raw))
		}
		return nil, api
	}
	return resp, nil
}
