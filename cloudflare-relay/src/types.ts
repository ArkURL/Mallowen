export interface Env {
  DB: D1Database;
  BLOBS: R2Bucket;
  MAX_BLOB?: string;
  BLOB_QUOTA?: string;
  MAX_SNAPSHOT?: string;
  BACKUP_PREFIX?: string;
  BASE_PATH?: string;
  // Reminder channels. EMAIL_PROVIDER accepts "auto" (default) or "resend";
  // SMTP is not available on Workers. Both MALLOWEN_* aliases are accepted so
  // the same secrets can be reused from the Go relay deployment.
  EMAIL_PROVIDER?: string;
  MALLOWEN_EMAIL_PROVIDER?: string;
  RESEND_API_KEY?: string;
  MALLOWEN_RESEND_API_KEY?: string;
  EMAIL_FROM?: string;
  MALLOWEN_EMAIL_FROM?: string;
  RESEND_BASE_URL?: string;
  MALLOWEN_EMAIL_RESEND_BASE_URL?: string;
  WXPUSHER?: string;
  MALLOWEN_WXPUSHER?: string;
  WXPUSHER_BASE_URL?: string;
  MALLOWEN_WXPUSHER_BASE_URL?: string;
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

export interface EmailConfigRow {
  workspace_id: string;
  enabled: number;
  recipient: string;
  content_mode: string;
  verified_at: number;
  verify_hash: string | null;
  verify_expires_at: number;
  updated_at: number;
}

export interface WxPusherConfigRow {
  workspace_id: string;
  enabled: number;
  spt: string;
  content_mode: string;
  updated_at: number;
}

export interface EmailReminderRow {
  workspace_id: string;
  reminder_id: string;
  todo_id: string;
  fire_at: number;
  due_at: number;
  timezone: string;
  title: string;
  body: string;
  project: string;
  status: string;
  updated_at: number;
}

export interface EmailDeliveryRow {
  id: string;
  workspace_id: string;
  channel: string;
  reminder_id: string;
  fire_at: number;
  recipient: string;
  content_mode: string;
  title: string;
  body: string;
  project: string;
  due_at: number;
  timezone: string;
  status: string;
  attempts: number;
  last_error: string;
  next_attempt_at: number;
  created_at: number;
  sent_at: number;
}
