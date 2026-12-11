package syncer

import (
	"bytes"
	"context"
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
)

// SnapshotSeqHeader carries the server sequence a snapshot covers.
const SnapshotSeqHeader = "X-Mallowen-Seq"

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
func (c *Client) PushOps(ctx context.Context, ops []domain.Op) (PushResult, error) {
	request := PushRequest{Ops: make([]Op, 0, len(ops))}
	for _, op := range ops {
		if !op.Remote {
			request.Ops = append(request.Ops, FromDomain(op))
		}
	}
	if len(request.Ops) == 0 {
		return PushResult{}, nil
	}
	var result PushResult
	if err := c.doJSON(ctx, http.MethodPost, "/v1/ops", request, &result); err != nil {
		return PushResult{}, err
	}
	return result, nil
}

// PullOps asks for operations after cursor. The returned operations are
// marked remote and carry the server's sequence.
func (c *Client) PullOps(ctx context.Context, cursor int64, limit int) (PullResult, error) {
	if cursor < 0 {
		return PullResult{}, fmt.Errorf("sync: negative cursor")
	}
	if limit <= 0 {
		limit = 500
	}
	query := url.Values{}
	query.Set("since", strconv.FormatInt(cursor, 10))
	query.Set("limit", strconv.Itoa(limit))
	var result PullResult
	if err := c.doJSON(ctx, http.MethodGet, "/v1/ops?"+query.Encode(), nil, &result); err != nil {
		return PullResult{}, err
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
	seq, err := strconv.ParseInt(resp.Header.Get(SnapshotSeqHeader), 10, 64)
	if err != nil || seq < 0 {
		return Snapshot{}, fmt.Errorf("sync: snapshot has no valid sequence")
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return Snapshot{}, err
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
	seq, err := strconv.ParseInt(strings.TrimSpace(resp.Header.Get(SnapshotSeqHeader)), 10, 64)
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
	headers := http.Header{}
	headers.Set(SnapshotSeqHeader, strconv.FormatInt(seq, 10))
	resp, err := c.doHeaders(ctx, http.MethodPut, "/v1/snapshot", data, "application/octet-stream", "", headers)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// HasBlob reports whether the relay already holds an attachment, so a
// device does not upload bytes it sent before.
func (c *Client) HasBlob(ctx context.Context, sha string) (bool, error) {
	resp, err := c.do(ctx, http.MethodHead, "/v1/blobs/"+url.PathEscape(sha), nil, "")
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
	body := BlobRetain{Sha256: shas}
	return c.doJSON(ctx, http.MethodPost, "/v1/blobs/retain", body, nil)
}

// PutBlob uploads an attachment by its content hash.
func (c *Client) PutBlob(ctx context.Context, sha string, data []byte) error {
	if sha == "" {
		return fmt.Errorf("sync: empty blob hash")
	}
	resp, err := c.do(ctx, http.MethodPut, "/v1/blobs/"+url.PathEscape(sha), data, "application/octet-stream")
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// GetBlob downloads an attachment by its content hash.
func (c *Client) GetBlob(ctx context.Context, sha string) ([]byte, error) {
	if sha == "" {
		return nil, fmt.Errorf("sync: empty blob hash")
	}
	resp, err := c.do(ctx, http.MethodGet, "/v1/blobs/"+url.PathEscape(sha), nil, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}

// CreatePairing asks the relay for a code another device can claim.
func (c *Client) CreatePairing(ctx context.Context, req PairingRequest) (PairingCreated, error) {
	var out PairingCreated
	if err := c.doJSON(ctx, http.MethodPost, "/v1/pairings", req, &out); err != nil {
		return PairingCreated{}, err
	}
	return out, nil
}

// ClaimPairing joins a pairing with its code. It needs no bearer token.
func (c *Client) ClaimPairing(ctx context.Context, code string, req PairingClaim) (PairingJoined, error) {
	var out PairingJoined
	if err := c.doJSON(ctx, http.MethodPost, "/v1/pairings/"+url.PathEscape(code)+"/claim", req, &out); err != nil {
		return PairingJoined{}, err
	}
	return out, nil
}

// PairingStatus polls a pairing the authenticated device started.
func (c *Client) PairingStatus(ctx context.Context, id string) (PairingStatus, error) {
	var out PairingStatus
	if err := c.doJSON(ctx, http.MethodGet, "/v1/pairings/"+url.PathEscape(id), nil, &out); err != nil {
		return PairingStatus{}, err
	}
	return out, nil
}

// ConfirmPairing accepts or rejects the device that claimed a pairing.
func (c *Client) ConfirmPairing(ctx context.Context, id string, req PairingConfirm) error {
	return c.doJSON(ctx, http.MethodPost, "/v1/pairings/"+url.PathEscape(id)+"/confirm", req, nil)
}

// CompletePairing turns a claim token into a device token.
func (c *Client) CompletePairing(ctx context.Context, id, claimToken string) (PairingCompleted, error) {
	var out PairingCompleted
	if err := c.doJSONAuth(ctx, http.MethodPost, "/v1/pairings/"+url.PathEscape(id)+"/complete", nil, "Pairing "+claimToken, "", &out); err != nil {
		return PairingCompleted{}, err
	}
	return out, nil
}

// Devices lists the workspace's paired devices.
func (c *Client) Devices(ctx context.Context) (DeviceList, error) {
	var out DeviceList
	if err := c.doJSON(ctx, http.MethodGet, "/v1/devices", nil, &out); err != nil {
		return DeviceList{}, err
	}
	return out, nil
}

// RevokeDevice stops a device from syncing.
func (c *Client) RevokeDevice(ctx context.Context, id string) error {
	return c.doJSON(ctx, http.MethodDelete, "/v1/devices/"+url.PathEscape(id), nil, nil)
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
		var payload ErrorResponse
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
