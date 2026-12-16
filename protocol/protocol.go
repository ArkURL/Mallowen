// Package protocol defines the wire types and constants shared by Mallowen's
// sync client and self-hosted relay.
package protocol

// SnapshotSeqHeader carries the server sequence a snapshot covers.
const SnapshotSeqHeader = "X-Mallowen-Seq"

// BlobEncryptedHeader marks a blob body as E2EE ciphertext, so the relay
// skips its plaintext content-hash check.
const BlobEncryptedHeader = "X-Mallowen-Encrypted"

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
	KeyEnvelope      string `json:"key_envelope,omitempty"`
	ExpiresAt        int64  `json:"expires_at"`
}

// PairingConfirm accepts or rejects the claimed device.
type PairingConfirm struct {
	SASOK       bool   `json:"sas_ok"`
	KeyEnvelope string `json:"key_envelope,omitempty"`
}

// PairingCompleted is the new device's credentials. KeyEnvelope carries the
// workspace keyring sealed to the joining device's public key when E2EE is
// enabled.
type PairingCompleted struct {
	DeviceID    string `json:"device_id"`
	Token       string `json:"token"`
	WorkspaceID string `json:"workspace_id"`
	KeyEnvelope string `json:"key_envelope,omitempty"`
}

// DeviceInfo is one device in the settings list.
type DeviceInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Platform   string `json:"platform"`
	PublicKey  string `json:"public_key,omitempty"`
	CreatedAt  int64  `json:"created_at"`
	LastSeenAt int64  `json:"last_seen_at"`
	RevokedAt  int64  `json:"revoked_at"`
	Current    bool   `json:"current,omitempty"`
}

// DeviceRename changes a device's display name.
type DeviceRename struct {
	Name string `json:"name"`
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

// WorkspaceKey is the key envelope addressed to the calling device.
type WorkspaceKey struct {
	Version     int    `json:"version"`
	KeyEnvelope string `json:"key_envelope,omitempty"`
}

// DeviceEnvelope wraps the keyring for one device.
type DeviceEnvelope struct {
	DeviceID    string `json:"device_id"`
	KeyEnvelope string `json:"key_envelope"`
}

// WorkspaceKeyUpdate publishes a rotated keyring envelope for each active
// device. Version must be the current version plus one.
type WorkspaceKeyUpdate struct {
	Version   int              `json:"version"`
	Envelopes []DeviceEnvelope `json:"envelopes"`
}
