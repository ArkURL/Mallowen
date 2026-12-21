import { RelayError } from "./errors";
import type { Env } from "./types";

export const MAX_PUSH_OPS = 500;
export const MAX_PUSH_BODY = 8 << 20;
export const MAX_SNAPSHOT_DEFAULT = 64 << 20;
export const MAX_DEVICE_NAME = 80;
export const MAX_DEVICE_PLATFORM = 40;
export const MAX_KEY_ENVELOPE = 16 << 10;
export const DEFAULT_MAX_BLOB = 25 << 20;
export const DEFAULT_BLOB_QUOTA = 5 << 30;
export const MAX_JSON_BODY = 64 << 10;
export const MAX_RETAIN_BODY = 4 << 20;
export const MAX_RETAIN_SHAS = 50000;

const encoder = new TextEncoder();

export function nowMicros(): number {
  return Date.now() * 1000;
}

export function nowSeconds(): number {
  return Math.floor(Date.now() / 1000);
}

export async function sha256Hex(data: string | ArrayBuffer | Uint8Array): Promise<string> {
  const bytes = typeof data === "string" ? encoder.encode(data) : data;
  const digest = await crypto.subtle.digest("SHA-256", bytes);
  return toHex(new Uint8Array(digest));
}

export function toHex(bytes: Uint8Array): string {
  let out = "";
  for (const b of bytes) {
    out += b.toString(16).padStart(2, "0");
  }
  return out;
}

export function randomBytes(n: number): Uint8Array {
  const out = new Uint8Array(n);
  crypto.getRandomValues(out);
  return out;
}

export function randomHex(n: number): string {
  return toHex(randomBytes(n));
}

export function randomBase64Url(n: number): string {
  return toBase64Url(randomBytes(n));
}

export function toBase64Url(bytes: Uint8Array): string {
  let bin = "";
  for (const b of bytes) {
    bin += String.fromCharCode(b);
  }
  return btoa(bin).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/g, "");
}

export function fromBase64Url(value: string): Uint8Array | null {
  if (!/^[A-Za-z0-9_-]+$/.test(value)) {
    return null;
  }
  const padded = value.replace(/-/g, "+").replace(/_/g, "/") + "=".repeat((4 - (value.length % 4)) % 4);
  try {
    const bin = atob(padded);
    const out = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) {
      out[i] = bin.charCodeAt(i);
    }
    return out;
  } catch {
    return null;
  }
}

export function validPublicKey(key: string): boolean {
  if (key === "") {
    return true;
  }
  const raw = fromBase64Url(key);
  return raw !== null && raw.length === 32;
}

export const PAIRING_ALPHABET = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ";

export function validPairingCode(code: string): boolean {
  const c = code.trim().toUpperCase();
  if (c.length !== 8) {
    return false;
  }
  for (const ch of c) {
    if (!PAIRING_ALPHABET.includes(ch)) {
      return false;
    }
  }
  return true;
}

export function validBlobSHA(sha: string): boolean {
  return /^[0-9a-f]{64}$/.test(sha);
}

export function runeLength(value: string): number {
  return Array.from(value).length;
}

export function envInt(value: string | undefined, fallback: number, allowZero = false): number {
  if (value === undefined || value.trim() === "") {
    return fallback;
  }
  const n = Number(value);
  if (!Number.isSafeInteger(n) || n < 0 || (!allowZero && n === 0)) {
    return fallback;
  }
  return n;
}

export function maxBlob(env: Env): number {
  return envInt(env.MAX_BLOB, DEFAULT_MAX_BLOB);
}

export function blobQuota(env: Env): number {
  return envInt(env.BLOB_QUOTA, DEFAULT_BLOB_QUOTA, true);
}

export function maxSnapshot(env: Env): number {
  return envInt(env.MAX_SNAPSHOT, MAX_SNAPSHOT_DEFAULT);
}

export function bearerToken(request: Request): string {
  const h = (request.headers.get("Authorization") ?? "").trim();
  if (h.length <= "Bearer ".length || !h.slice(0, "Bearer ".length).toLowerCase().startsWith("bearer ")) {
    return "";
  }
  return h.slice("Bearer ".length).trim();
}

export function pairingToken(request: Request): string {
  const h = (request.headers.get("Authorization") ?? "").trim();
  if (h.length <= "Pairing ".length || !h.slice(0, "Pairing ".length).toLowerCase().startsWith("pairing ")) {
    return "";
  }
  return h.slice("Pairing ".length).trim();
}

export function cleanRequestID(id: string): string {
  const trimmed = id.trim();
  if (trimmed === "" || trimmed.length > 128) {
    return "";
  }
  for (let i = 0; i < trimmed.length; i++) {
    const c = trimmed.charCodeAt(i);
    if (c < 0x21 || c > 0x7e) {
      return "";
    }
  }
  return trimmed;
}

export function newRequestID(): string {
  return randomHex(8);
}

export function redactLogPath(path: string): string {
  const prefix = "/v1/pairings/";
  if (!path.startsWith(prefix)) {
    return path;
  }
  const rest = path.slice(prefix.length);
  if (rest === "") {
    return path;
  }
  const parts = rest.split("/");
  const label = parts.length === 2 && parts[1] === "claim" ? "{code}" : "{id}";
  parts[0] = label;
  return prefix + parts.join("/");
}

export async function readJson<T>(request: Request, maxBytes: number, tooLargeMessage = "request body is too large"): Promise<T> {
  const len = request.headers.get("Content-Length");
  if (len && /^\d+$/.test(len) && Number(len) > maxBytes) {
    throw new RelayError(413, "payload_too_large", tooLargeMessage);
  }
  let raw: ArrayBuffer;
  try {
    raw = await request.arrayBuffer();
  } catch {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
  if (raw.byteLength > maxBytes) {
    throw new RelayError(413, "payload_too_large", tooLargeMessage);
  }
  try {
    return JSON.parse(new TextDecoder().decode(raw)) as T;
  } catch {
    throw new RelayError(400, "invalid_request", "invalid JSON body");
  }
}

export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function changesOf(result: D1Result): number {
  const changes = (result.meta as { changes?: number } | undefined)?.changes;
  return typeof changes === "number" ? changes : 0;
}

export function validHLC(value: unknown): value is string {
  if (typeof value !== "string") {
    return false;
  }
  const match = /^(\d+)\.(\d+)\.(.+)$/.exec(value);
  if (!match) {
    return false;
  }
  const wall = Number(match[1]);
  const counter = Number(match[2]);
  if (!Number.isSafeInteger(wall) || wall <= 0) {
    return false;
  }
  if (!Number.isSafeInteger(counter) || counter < 0 || counter > 0xffffffff) {
    return false;
  }
  return match[3] !== "";
}

export function validateOp(op: unknown): op is import("./protocol").Op {
  if (!isRecord(op)) {
    return false;
  }
  const id = op.id;
  if (typeof id !== "string" || id === "" || id.length > 128) {
    return false;
  }
  const entity = op.entity;
  if (
    entity !== "project" &&
    entity !== "todo" &&
    entity !== "comment" &&
    entity !== "reminder" &&
    entity !== "attachment"
  ) {
    return false;
  }
  const entityID = op.entity_id;
  if (typeof entityID !== "string" || entityID === "" || entityID.length > 128) {
    return false;
  }
  const field = op.field;
  if (typeof field !== "string" || field === "" || field.length > 64) {
    return false;
  }
  const value = op.value;
  if (typeof value !== "string" || value.length === 0 || encoder.encode(value).length > 1 << 20) {
    return false;
  }
  try {
    JSON.parse(value);
  } catch {
    return false;
  }
  const createdAt = op.created_at;
  if (typeof createdAt !== "number" || !Number.isFinite(createdAt) || createdAt < 0) {
    return false;
  }
  return validHLC(op.hlc);
}

export function clientIP(request: Request): string {
  const cf = request.headers.get("CF-Connecting-IP");
  if (cf && cf.trim() !== "") {
    return cf.trim();
  }
  const forwarded = request.headers.get("X-Forwarded-For");
  if (forwarded) {
    const first = forwarded.split(",")[0]?.trim();
    if (first) {
      return first;
    }
  }
  return "unknown";
}
