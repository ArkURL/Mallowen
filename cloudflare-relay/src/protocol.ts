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

// Reminder channel wire types shared with protocol/email.go and
// protocol/wxpusher.go.

export type EmailContentMode = "generic" | "full";

export interface EmailConfig {
  enabled: boolean;
  recipient: string;
  content_mode: string;
  verified: boolean;
  server_ready: boolean;
  from?: string;
  updated_at: number;
}

export interface EmailConfigUpdate {
  enabled?: boolean;
  recipient?: string;
  content_mode?: string;
}

export interface EmailVerifyResult {
  sent: boolean;
  expires_at?: number;
}

export interface EmailVerifyConfirm {
  code?: string;
}

export interface EmailReminder {
  reminder_id?: string;
  todo_id?: string;
  fire_at?: number;
  due_at?: number;
  timezone?: string;
  title?: string;
  body?: string;
  project?: string;
}

export interface EmailScheduleRequest {
  base_seq?: number;
  reminders?: EmailReminder[];
}

export interface EmailScheduleResult {
  scheduled: number;
  skipped_past: number;
  cancelled: number;
  next_fire_at?: number;
  server_time: number;
}

export interface EmailReminderInfo {
  reminder_id: string;
  todo_id: string;
  fire_at: number;
  title: string;
  status: string;
}

export interface EmailReminderList {
  reminders: EmailReminderInfo[];
  next_fire_at?: number;
  updated_at: number;
}

export interface EmailDelivery {
  id: string;
  channel?: string;
  reminder_id: string;
  fire_at: number;
  recipient: string;
  status: string;
  attempts: number;
  last_error?: string;
  sent_at?: number;
}

export interface EmailDeliveryList {
  deliveries: EmailDelivery[];
}

export interface EmailTestResult {
  sent: boolean;
}

export interface WxPusherConfig {
  enabled: boolean;
  spt_configured: boolean;
  spt_hint?: string;
  content_mode: string;
  server_ready: boolean;
  updated_at?: number;
}

export interface WxPusherConfigUpdate {
  enabled?: boolean;
  spt?: string;
  content_mode?: string;
}

export interface WxPusherTestResult {
  sent: boolean;
}
