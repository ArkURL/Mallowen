// Package syncer defines the wire protocol and HTTP client for Mallowen's
// self-hosted sync relay.
package syncer

import "github.com/arkurl/Mallowen/internal/domain"

// Op is one field-level operation on the wire. Value is the JSON encoding of
// the field's value, as the local op log stores it.
type Op struct {
	ID        string `json:"id"`
	DeviceID  string `json:"device_id"`
	Entity    string `json:"entity"`
	EntityID  string `json:"entity_id"`
	Field     string `json:"field"`
	Value     string `json:"value"`
	HLC       string `json:"hlc"`
	CreatedAt int64  `json:"created_at"`
	ServerSeq int64  `json:"server_seq,omitempty"`
}

// FromDomain maps a local operation to the wire format.
func FromDomain(op domain.Op) Op {
	return Op{
		ID: op.ID, DeviceID: op.DeviceID, Entity: op.Entity, EntityID: op.EntityID,
		Field: op.Field, Value: op.Value, HLC: op.HLC, CreatedAt: op.CreatedAt,
		ServerSeq: op.ServerSeq,
	}
}

// Domain maps a pulled operation back to the local shape. Pulled operations
// are remote, so they are never pushed again.
func (o Op) Domain() domain.Op {
	return domain.Op{
		ID: o.ID, DeviceID: o.DeviceID, Entity: o.Entity, EntityID: o.EntityID,
		Field: o.Field, Value: o.Value, HLC: o.HLC, CreatedAt: o.CreatedAt,
		ServerSeq: o.ServerSeq, Remote: true,
	}
}

// PushRequest is the body of POST /v1/ops.
type PushRequest struct {
	Ops []Op `json:"ops"`
}

// OpSeq is an operation the server accepted and the sequence it assigned.
type OpSeq struct {
	ID  string `json:"id"`
	Seq int64  `json:"seq"`
}

// Rejection explains an operation the server did not accept.
type Rejection struct {
	ID     string `json:"id"`
	Reason string `json:"reason,omitempty"`
}

// PushResult is the response to POST /v1/ops.
type PushResult struct {
	Accepted []OpSeq     `json:"accepted"`
	Rejected []Rejection `json:"rejected"`
}

// PullResult is the response to GET /v1/ops.
type PullResult struct {
	Ops     []Op  `json:"ops"`
	Next    int64 `json:"next"`
	HasMore bool  `json:"has_more"`
}

// DomainOps maps the pulled operations to local operations, marked remote.
func (r PullResult) DomainOps() []domain.Op {
	out := make([]domain.Op, 0, len(r.Ops))
	for _, op := range r.Ops {
		out = append(out, op.Domain())
	}
	return out
}

// Snapshot is a point-in-time SQLite database and the sequence it covers.
type Snapshot struct {
	Seq  int64
	Data []byte
}

// ErrorResponse is the relay's JSON error body.
type ErrorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message,omitempty"`
}

// PairingRequest starts a pairing from an authenticated device.
type PairingRequest struct {
	DeviceName string `json:"device_name"`
	Platform   string `json:"platform"`
	PublicKey  string `json:"public_key,omitempty"`
}

// PairingCreated is the code the other device types in.
type PairingCreated struct {
	PairingID string `json:"pairing_id"`
	Code      string `json:"code"`
	ExpiresAt int64  `json:"expires_at"`
}

// PairingClaim joins a pairing with its code.
type PairingClaim struct {
	DeviceName string `json:"device_name"`
	Platform   string `json:"platform"`
	PublicKey  string `json:"public_key,omitempty"`
}

// PairingJoined is the claim response, with the initiator's public key for
// the short authentication string and the one-time claim token.
type PairingJoined struct {
	PairingID          string `json:"pairing_id"`
	InitiatorPublicKey string `json:"initiator_public_key,omitempty"`
	ExpiresAt          int64  `json:"expires_at"`
	ClaimToken         string `json:"claim_token"`
}

// PairingStatus is what the initiator polls while a device claims.
type PairingStatus struct {
	PairingID        string `json:"pairing_id"`
	Status           string `json:"status"`
	ClaimerName      string `json:"claimer_name,omitempty"`
	ClaimerPlatform  string `json:"claimer_platform,omitempty"`
	ClaimerPublicKey string `json:"claimer_public_key,omitempty"`
	ExpiresAt        int64  `json:"expires_at"`
}

// PairingConfirm accepts or rejects the claimed device.
type PairingConfirm struct {
	SASOK       bool   `json:"sas_ok"`
	KeyEnvelope string `json:"key_envelope,omitempty"`
}

// PairingCompleted is the new device's credentials.
type PairingCompleted struct {
	DeviceID    string `json:"device_id"`
	Token       string `json:"token"`
	WorkspaceID string `json:"workspace_id"`
}

// DeviceInfo is one device in the settings list.
type DeviceInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Platform   string `json:"platform"`
	CreatedAt  int64  `json:"created_at"`
	LastSeenAt int64  `json:"last_seen_at"`
	RevokedAt  int64  `json:"revoked_at"`
}

// BlobRetain lists the attachment hashes a device still holds, so the relay
// can prune the ones no device uses.
type BlobRetain struct {
	Sha256 []string `json:"sha256"`
}

// DeviceList is the response to GET /v1/devices.
type DeviceList struct {
	Devices []DeviceInfo `json:"devices"`
}
