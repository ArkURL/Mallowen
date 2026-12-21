// Wire types and constants shared with protocol/protocol.go and the Go client.

export const SnapshotSeqHeader = "X-Mallowen-Seq";
export const BlobEncryptedHeader = "X-Mallowen-Encrypted";
export const ServerVersionHeader = "X-Mallowen-Server-Version";

export interface Op {
  id: string;
  device_id: string;
  entity: string;
  entity_id: string;
  field: string;
  value: string;
  hlc: string;
  created_at: number;
  server_seq?: number;
}

export interface PushRequest {
  ops?: Op[];
}

export interface OpSeq {
  id: string;
  seq: number;
}

export interface Rejection {
  id: string;
  reason?: string;
}

export interface PushResult {
  accepted: OpSeq[];
  rejected: Rejection[];
}

export interface PullResult {
  ops: Op[];
  next: number;
  has_more: boolean;
}

export interface PairingRequest {
  device_name?: string;
  platform?: string;
  public_key?: string;
}

export interface PairingCreated {
  pairing_id: string;
  code: string;
  expires_at: number;
}

export interface PairingClaim {
  device_name?: string;
  platform?: string;
  public_key?: string;
}

export interface PairingJoined {
  pairing_id: string;
  initiator_public_key?: string;
  expires_at: number;
  claim_token: string;
}

export interface PairingStatus {
  pairing_id: string;
  status: string;
  claimer_name?: string;
  claimer_platform?: string;
  claimer_public_key?: string;
  key_envelope?: string;
  expires_at: number;
}

export interface PairingConfirm {
  sas_ok?: boolean;
  key_envelope?: string;
}

export interface PairingCompleted {
  device_id: string;
  token: string;
  workspace_id: string;
  key_envelope?: string;
}

export interface DeviceInfo {
  id: string;
  name: string;
  platform: string;
  public_key?: string;
  created_at: number;
  last_seen_at: number;
  revoked_at: number;
  current?: boolean;
}

export interface DeviceRename {
  name?: string;
}

export interface BlobRetain {
  sha256?: string[];
}

export interface WorkspaceKey {
  version: number;
  key_envelope?: string;
}

export interface DeviceEnvelope {
  device_id: string;
  key_envelope: string;
}

export interface WorkspaceKeyUpdate {
  version?: number;
  envelopes?: DeviceEnvelope[];
}
