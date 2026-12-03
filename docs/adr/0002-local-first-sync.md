# ADR-002: Local-first sync with an operation log

Status: accepted (2026-12-03)

## Context

Mallowen must work offline on multiple devices, sync nested todos, comments, attachments and reminders, and stay understandable enough to debug. OpenTodo demonstrates an operation-log design with hybrid logical clocks and field-level last-writer-wins; we use it as behavior reference only (AGPL, no code copying).

## Decision

Every local write updates SQLite and appends one field-level operation in the same transaction. Operations are pushed to a self-hosted Go service and pulled by cursor.

- Op fields: id (UUID, idempotency key), device id, entity, entity id, field, value, HLC.
- HLC: physical time + logical counter + device id; ties broken by device id.
- Conflict rule: field-level LWW. Comments are append-only; edits are LWW. Attachments are immutable and content-addressed.
- Ordering: lexicographic fractional rank, scoped by parent.
- Delete: soft delete via `deleted_at`; deleting a subtree writes a tombstone per descendant.
- Move into a deleted parent: reparent to the nearest live ancestor or project root.
- New devices pull a snapshot, then incremental ops by cursor.
- Attachments upload as content-addressed blobs after their metadata op.

Server v1: single-user Go binary + SQLite, device pairing code, bearer token. E2EE is a later additive layer (Argon2id-derived key, XChaCha20-Poly1305), not a v1 requirement.

## Consequences

- Offline edits merge deterministically; no server-side domain model.
- The server is a relay and snapshot store, not an authority on todos.
- Whole-body comment edits are LWW in v1; paragraph IDs allow a later paragraph-level merge.
- Sync correctness is tested with randomized multi-device convergence tests.
