export interface Env {
  DB: D1Database;
  BLOBS: R2Bucket;
  MAX_BLOB?: string;
  BLOB_QUOTA?: string;
  MAX_SNAPSHOT?: string;
  BACKUP_PREFIX?: string;
  BASE_PATH?: string;
}

export interface WorkspaceRow {
  id: string;
  created_at: number;
  key_version: number;
}

export interface DeviceRow {
  id: string;
  workspace_id: string;
  name: string;
  platform: string;
  token_hash: string;
  public_key: string;
  key_envelope: string;
  created_at: number;
  last_seen_at: number;
  revoked_at: number;
}

export interface OpRow {
  seq: number;
  op_id: string;
  device_id: string;
  entity: string;
  entity_id: string;
  field: string;
  value: string;
  hlc: string;
  created_at: number;
}

export interface SnapshotRow {
  id: string;
  workspace_id: string;
  seq: number;
  r2_key: string;
  created_at: number;
}

export interface PairingRow {
  id: string;
  workspace_id: string;
  code_hash: string;
  initiator_device: string;
  initiator_public_key: string;
  claimer_name: string;
  claimer_platform: string;
  claimer_public_key: string;
  claim_token_hash: string | null;
  status: string;
  key_envelope: string;
  expires_at: number;
  confirmed_at: number;
  completed_at: number;
}

export interface BlobRow {
  sha256: string;
  bytes: number;
  created_at: number;
}
