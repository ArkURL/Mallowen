# Cloudflare Relay 设计文档

状态：实现完成（2026-12-16；6 个决策点已确认，`cloudflare-relay/` 代码已完成，`npm run typecheck` 与 `npm test` 全绿，本地 `wrangler dev` + Go 客户端联调通过（`scripts/local-integration.sh`）；2026-12-25 移植邮件与 WxPusher 提醒渠道；部署步骤见 [`cloudflare-relay/README.md`](../cloudflare-relay/README.md)）

目标：在 Cloudflare 上实现一个与现有 Go relay 兼容的同步服务端，使用 Workers + D1 + R2，让个人用户可以零服务器运维地使用 Mallowen 云同步。客户端协议保持 `docs/sync-server-v1.md` 不变。

相关文档：

- [同步设置与服务器部署指南](sync-guide.md)
- [v1 同步协议契约](sync-server-v1.md)
- [现有 Go relay 运维文档](sync-server.md)
- [ADR-002：本地优先的 op-log 同步](adr/0002-local-first-sync.md)
- [ADR-004：无账号的设备配对与同步](adr/0004-device-pairing-sync.md)

---

## 1. 目标与非目标

### 目标

- 兼容现有客户端（`cmd/mallowen` + `internal/syncer`）与 v1 协议，不需要改客户端同步逻辑。
- 使用 Cloudflare 免费/低成本额度：Workers（HTTP API）、D1（元数据与 op 日志）、R2（附件、快照、备份）。
- 保持单用户、单 workspace 模型；保持 E2EE：服务端不解析 op 内容、附件密文和快照。
- 保留配对、设备管理、工作区密钥轮换、快照压缩、附件 retain/GC 等能力。
- 提供清晰的部署与初始化流程，不依赖本地文件系统或常驻进程。

### 非目标（首版不做）

- 多 workspace / 多用户 / 共享空间。
- WebSocket 或实时推送；继续使用客户端拉取/推送模型。
- 与现有 Go relay 的 SQLite 数据库直接二进制迁移；只通过客户端重新上传或后续导入工具迁移。
- 等价于本地 zip 的完整服务端归档备份（改用 D1 导出 + R2 备份策略）。
- 进程内 Prometheus `/metrics` 的完整等价实现（可做简化版或依赖 Cloudflare 观测）。

---

## 2. 架构总览

```text
Desktop clients (Go)
        │  HTTPS + Bearer token + E2EE payloads
        ▼
Cloudflare Worker (TypeScript)
  ├── router / auth / request-id / error format
  ├── ops / snapshot / blobs / pairings / devices / key handlers
  ├── rate limiting
  └── D1 queries + R2 reads/writes
        │
        ├── D1 (SQLite)
        │     workspace / device / op / blob / blob_ref / snapshot / pairing
        └── R2
              blobs/{sha256}           附件（明文或 E2EE 密文）
              snapshots/{workspace}/{seq}.snap  客户端生成的快照（不解析）
              backups/{timestamp}/...  可选的定时导出备份

Cron Trigger (Worker scheduled handler)
  ├── 清理过期 pairing
  ├── 清理无引用超过宽限期的 blob（D1 + R2）
  └── 清理 rate-limit 窗口 / 可选备份
```

关键原则：

- Worker 无状态；所有持久状态在 D1 和 R2。
- 每次请求独立认证；不依赖内存中的会话、限流桶或 GC 时间。
- 写操作尽量用 D1 `batch()` 保持原子性；R2 对象按内容/快照路径幂等写入。
- Worker 只把 `value`、附件和快照当作不透明数据；E2EE 行为与 Go relay 完全一致。

---

## 3. 资源与绑定设计

### 3.1 Worker

- 推荐使用自定义域名（如 `https://sync.example.com`）直接映射到 Worker，避免路径前缀处理；如果必须使用路径前缀（如 `/mallowen`），Worker 入口先剥离前缀再路由，与协议允许 base URL 带路径前缀保持一致。
- 环境变量 / secrets：
  - `MAX_BLOB`：单附件上限，默认 `26214400`（25 MiB），与 Go relay 一致。
  - `BLOB_QUOTA`：workspace 附件总上限，默认 `5368709120`（5 GiB），`0` 表示不限。
  - `MAX_SNAPSHOT`：快照上限，默认 64 MiB（见 §8 的流式处理）。
  - `INITIAL_DEVICE_TOKEN`（可选）：仅用于部署后第一次引导创建首台设备，使用后应删除；更推荐离线脚本初始化（见 §6.4）。
- 绑定：
  - `DB`：D1 数据库。
  - `BLOBS`：R2 bucket。
- 入口结构建议：

```text
cloudflare-relay/
  src/index.ts          fetch + scheduled 入口
  src/router.ts         方法/路径分发
  src/auth.ts           Bearer token -> device
  src/ops.ts            POST/GET /v1/ops
  src/snapshot.ts       GET/HEAD/PUT /v1/snapshot
  src/blobs.ts          /v1/blobs/*
  src/pairings.ts       配对状态机
  src/devices.ts        设备列表/重命名/撤销
  src/key.ts            GET/PUT /v1/key
  src/ratelimit.ts      限流实现
  src/storage.ts        D1/R2 封装
  src/errors.ts         统一错误格式与状态码
  src/protocol.ts       与 protocol/protocol.go 对应的 wire 类型/常量
  migrations/           D1 SQL 迁移
```

### 3.2 D1 表结构

在现有 Go relay schema（v2）基础上做 Cloudflare 适配：哈希值用十六进制 `TEXT` 存储，便于 D1 绑定和调试；其他字段保持一致语义。

```sql
CREATE TABLE workspace (
  id TEXT PRIMARY KEY,
  created_at INTEGER NOT NULL,
  key_version INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE device (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  name TEXT NOT NULL,
  platform TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,       -- SHA-256(token) 的 hex
  public_key TEXT NOT NULL DEFAULT '',   -- base64url X25519 公钥
  key_envelope TEXT NOT NULL DEFAULT '', -- 当前 workspace key 的密封信封
  created_at INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL,
  revoked_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX device_workspace ON device(workspace_id);

CREATE TABLE op (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  workspace_id TEXT NOT NULL,
  op_id TEXT NOT NULL,
  device_id TEXT NOT NULL,
  entity TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  field TEXT NOT NULL,
  value TEXT NOT NULL,
  hlc TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  UNIQUE(workspace_id, op_id)
);
CREATE INDEX op_workspace_seq ON op(workspace_id, seq);

CREATE TABLE blob (
  sha256 TEXT PRIMARY KEY,
  bytes INTEGER NOT NULL,
  created_at INTEGER NOT NULL
);

CREATE TABLE blob_ref (
  device_id TEXT NOT NULL,
  sha256 TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY(device_id, sha256)
);
CREATE INDEX blob_ref_sha ON blob_ref(sha256);

CREATE TABLE snapshot (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  seq INTEGER NOT NULL,
  r2_key TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX snapshot_workspace_seq ON snapshot(workspace_id, seq DESC);

CREATE TABLE pairing (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  code_hash TEXT NOT NULL UNIQUE,        -- SHA-256(code) 的 hex
  initiator_device TEXT NOT NULL,
  initiator_public_key TEXT NOT NULL DEFAULT '',
  claimer_name TEXT NOT NULL DEFAULT '',
  claimer_platform TEXT NOT NULL DEFAULT '',
  claimer_public_key TEXT NOT NULL DEFAULT '',
  claim_token_hash TEXT,                 -- SHA-256(claim token) 的 hex
  status TEXT NOT NULL,                  -- pending / claimed / confirmed / completed / cancelled / failed
  key_envelope TEXT NOT NULL DEFAULT '',
  expires_at INTEGER NOT NULL,
  confirmed_at INTEGER NOT NULL DEFAULT 0,
  completed_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX pairing_claim ON pairing(claim_token_hash);
CREATE INDEX pairing_expires ON pairing(expires_at);

CREATE TABLE rate_limit (
  bucket TEXT PRIMARY KEY,
  window_start INTEGER NOT NULL,
  count INTEGER NOT NULL
);
```

设计说明：

- `op.seq` 使用 `INTEGER PRIMARY KEY AUTOINCREMENT`，保证单 workspace 内单调递增；`UNIQUE(workspace_id, op_id)` 保证推送幂等。
- `blob` 表记录大小和创建时间用于配额与 GC；R2 对象是实际字节。
- `snapshot` 只保留最新快照记录（新快照覆盖旧记录并删除旧 R2 对象）；`seq` 规则与 Go relay 一致：必须 >0、≤ 当前最大 op seq 或旧快照 seq、且不能比已存快照旧。
- `pairing` 沿用 Go relay 状态机，过期清理由 Cron + 请求时惰性清理完成，不依赖后台 timer。
- D1 不支持跨请求的交互式事务；同一请求内的多条写语句使用 `DB.batch()` 执行，失败时整批回滚。

### 3.3 R2 对象布局

```text
blobs/{sha256}
snapshots/{workspace_id}/{seq}.snap
backups/{YYYYMMDDTHHMMSSZ}/...   （可选，见 §9）
```

- `blobs/{sha256}`：与 Go relay 相同，`sha256` 是客户端请求路径里的 64 位小写十六进制：
  - 明文模式下是附件原始字节的 SHA-256；
  - E2EE 模式下是 keyed hash，字节是密文；Worker 不解析。
- 可选 R2 `customMetadata`：`{"encrypted":"1"}`（仅便于运维观察，不参与校验）。
- 快照对象名包含 `seq`，上传新快照后删除旧对象，避免误读。
- R2 操作：
  - `HEAD /v1/blobs/{sha}`：`BLOBS.head(key)`，存在返回 200 与长度，不存在 404。
  - `GET /v1/blobs/{sha}`：返回 `BLOBS.get(key)` 的 body 流，`Content-Type: application/octet-stream`，支持 Range 可选。
  - `PUT /v1/blobs/{sha}`：校验大小/哈希/配额后 `BLOBS.put(key, bytes)`。
  - `PUT /v1/snapshot`：流式写入快照对象（见 §8）。
- R2 本身没有目录，`blob` 表是 GC 和配额的索引，避免每次请求列举整个 bucket。

---

## 4. API 兼容性映射

所有 `/v1` 接口保持 `docs/sync-server-v1.md` 的请求/响应结构、错误码、状态码、请求头与响应头：

- 认证：`Authorization: Bearer <device token>`；缺失/无效返回 401，撤销设备返回 403。
- 通用响应头：`X-Request-Id`（回显合法客户端值或生成）、`X-Mallowen-Server-Version: 1`。
- 错误体：`{"error":"<code>","message":"...","details":{}}`。
- 错误码沿用：`unauthorized`、`forbidden`、`not_found`、`invalid_request`、`invalid_op`、`blob_hash_mismatch`、`pairing_expired`、`pairing_conflict`、`sas_mismatch`、`snapshot_required`、`key_version_conflict`、`payload_too_large`、`rate_limited`、`internal`、`unavailable`。

| 端点 | 方法 | Worker 处理要点 |
| --- | --- | --- |
| `/healthz` | GET | 返回 `ok`，不需要认证；可加一次轻量 D1 `SELECT 1` 探活（失败返回 503 `unavailable`） |
| `/metrics` | GET | 首版可返回基础计数或 404/简化文本；不依赖进程内状态，详细指标接 Cloudflare 观测 |
| `/v1/ops` | POST | 最多 500 条 op；按 `op_id` 幂等插入，返回 `accepted`/`rejected` 及 server `seq`；请求体限制约 4 MiB |
| `/v1/ops` | GET | `since` 非负、`limit` 1..500（默认 500）；若 `since < latest_snapshot.seq` 返回 410 `snapshot_required`；返回 `ops`、`next`、`has_more` |
| `/v1/snapshot` | GET/HEAD | 无快照返回 404；返回快照字节并带 `X-Mallowen-Seq` |
| `/v1/snapshot` | PUT | 校验 `X-Mallowen-Seq` 正整数、非空、≤ 64 MiB、`seq ≤ max(op.seq, snapshot.seq)`、不旧于现有快照；写 R2；更新 D1 snapshot；删除 `seq <= 新 seq` 的 op；旧快照 R2 对象删除 |
| `/v1/blobs/{sha}` | HEAD/GET | 校验 64 位小写 hex；从 R2 读取 |
| `/v1/blobs/{sha}` | PUT | 校验大小 ≤ `MAX_BLOB`；非加密模式校验 SHA-256；加密模式（`X-Mallowen-Encrypted: 1`）跳过明文哈希校验；检查 `BLOB_QUOTA`；写 R2 和 D1 `blob` 记录；新对象返回 201，已存在返回 204 |
| `/v1/blobs/retain` | POST | 最多 50000 个合法 sha；替换该设备的 `blob_ref`；触发惰性 GC（受频率限制）或交给 Cron |
| `/v1/pairings` | POST | 认证；创建 8 位配对码（仅存 hash）、5 分钟过期；同一发起设备只保留一个活跃会话；返回 `pairing_id`/`code`/`expires_at` |
| `/v1/pairings/{code}/claim` | POST | 无需 Bearer；按 IP 和 code 限流；校验配对码格式、公钥、设备名长度；条件更新 `pending → claimed` 并返回一次性 claim token（仅存 hash） |
| `/v1/pairings/{id}` | GET | 认证；仅发起设备可查；过期状态实时返回 `expired`；返回 claimer 信息/公钥/信封 |
| `/v1/pairings/{id}/confirm` | POST | 认证；仅发起设备；`SASOK=false` 返回 409 `sas_mismatch`；claimer 有公钥时必须带合法 key envelope（≤16 KiB） |
| `/v1/pairings/{id}/complete` | POST | 使用 pairing claim token（不是 Bearer）；按 IP 限流；返回新设备 token、workspace id、key envelope |
| `/v1/devices` | GET | 认证；返回设备列表，`current: true` 标记调用设备 |
| `/v1/devices/{id}` | PATCH/DELETE | 认证；重命名（非空、长度限制）或撤销（`revoked_at = now`，不删除数据） |
| `/v1/key` | GET | 认证；返回当前 workspace `key_version` 与该设备的 `key_envelope` |
| `/v1/key` | PUT | 认证；`version` 必须是当前版本 + 1；为所有活跃且有公钥的设备提供 envelope；更新 workspace 版本与设备信封 |

### 4.1 op 推送细节

- 客户端每批最多 500 条；Worker 先做基础 JSON/数量校验。
- 对每条 op：
  - 若 `(workspace_id, op_id)` 已存在：直接返回已有 `seq`（幂等）。
  - 否则插入并取得新 `seq`；非法 op 返回 `rejected` 及 `reason`，不影响其他 op。
- 因为 D1 的写入以 batch 为原子单位，建议将整个 push 请求作为一个 batch（或按 100～200 条分片，每片一个 batch），插入后用查询补全 `seq` 映射；具体实现需在 spike 中确认 D1 对 `RETURNING`/批大小限制，必要时分片并保证重试幂等。
- `PullOps`：`SELECT ... WHERE workspace_id = ? AND seq > ? ORDER BY seq ASC LIMIT ?`；`next` 为本批最大 seq（无数据时等于 `since`），`has_more` 通过多取 1 条判断。

### 4.2 快照上传与压缩细节

- 顺序必须与 Go relay 一致：
  1. 校验 header 和大小上限。
  2. 读取当前 `max(op.seq)` 与 `latest snapshot.seq`，取较大者为上限；`seq` 超过返回 409 `snapshot_ahead`。
  3. 如果 `seq <= latest snapshot.seq`（且不是重建同 seq？Go relay 允许同 seq 重建），遵循 Go relay 的 `snapshot_stale` 规则：比已存快照旧返回 409 `snapshot_stale`；同 seq 允许覆盖。
  4. 写 R2 新对象（先写新对象，再更新 D1；失败时清理新对象）。
  5. 更新 D1 `snapshot` 记录（条件更新防止并发回退）。
  6. 删除旧 R2 快照对象。
  7. 删除 `op` 表中 `seq <= 新 seq` 的行；大表分批删除（例如每批 5000 行，循环直到 0 行受影响），避免单条 SQL 过大。
- `GET /v1/snapshot` 从 R2 流式返回；响应带 `X-Mallowen-Seq` 与 `Content-Type: application/octet-stream`。
- Worker 内存/CPU 约束：快照最大 64 MiB，避免把整个快照读入内存做二次处理；`PUT` 使用 `request.body` 流式写入 R2（或临时对象）并校验 `Content-Length` / 写入后对象大小，超限删除并返回 413。`GET` 直接返回 R2 对象的 body 流。

### 4.3 附件上传与配额

- `PUT /v1/blobs/{sha}`：
  1. 校验路径 sha 格式；`Content-Length` / 实际字节 ≤ `MAX_BLOB`（25 MiB 可在 Worker 内存中缓冲，便于明文哈希校验）。
  2. 非 `X-Mallowen-Encrypted: 1` 时计算 SHA-256 与路径比较，不匹配返回 400 `blob_hash_mismatch`。
  3. 若 R2 已存在该 key：直接返回 204（不重复占用配额）。
  4. 若 `BLOB_QUOTA > 0`：`SELECT SUM(bytes) FROM blob` 计算已用；`used + size > quota` 返回 413 `quota_exceeded`。
  5. `BLOBS.put(key, bytes)`，然后 D1 写入 `blob` 记录（`INSERT OR IGNORE` 或 upsert）；注意 R2 写入成功但 D1 失败的重试幂等（下次 `HEAD` 已存在可补写 D1 记录）。
- `retain`：
  - D1 `batch()`：`DELETE FROM blob_ref WHERE device_id = ?` + 批量 `INSERT` 新列表；空列表允许。
  - 不要求每次 retain 都立即 GC；交给 Cron 更稳定，也可在 retain 后异步/低频触发一次（用 D1 记录 `meta` 上次 GC 时间或直接交给 Cron）。

---

## 5. 配对状态机

与 `internal/relay/pairing.go` 保持一致：

```text
pending ──claim──▶ claimed ──confirm(SASOK)──▶ confirmed ──complete──▶ completed
   │                  │                            │
   ├─expire/cancel────┴────────────────────────────┴──▶ expired / cancelled
   │
   └─SASOK=false──▶ failed (sas_mismatch 响应，不暴露新会话)
```

要点：

- 配对码：8 位，字符集 `23456789ABCDEFGHJKLMNPQRSTUVWXYZ`，5 分钟过期，只存 `SHA-256(uppercased code)`。
- 同一发起设备创建新配对码时，旧的 `pending/claimed/confirmed` 会话置为 `cancelled`。
- claim 时：
  - 校验 code 格式（不合法直接 404 `not_found`，与 Go relay 一致）。
  - 校验公钥（空或 base64url 32 字节 X25519）。
  - 条件 UPDATE `WHERE status='pending' AND expires_at > now`；`changes == 0` 返回 409 `pairing_conflict` 或 410 `pairing_expired`。
  - 生成 32 字节随机 claim token，返回明文一次，D1 只存 hash。
- confirm 时：
  - 只有发起设备可以确认；
  - `SASOK=false` 返回 409 `sas_mismatch` 并把会话置为 failed/cancelled；
  - claimer 提供了公钥时必须带 `key_envelope`，长度 ≤ 16 KiB；
  - 成功后写 `confirmed_at`、`status='confirmed'`。
- complete 时：
  - 用 claim token 查找会话；过期返回 410 `pairing_expired`，状态不对返回 409 `pairing_conflict`；
  - 在 D1 batch 中创建新设备（token 只返回明文一次，存 hash）、继承 workspace 和 key envelope、会话置为 `completed`；
  - 如果响应需要 `key_envelope` 而会话没有（旧明文 workspace），按 Go relay 行为返回空或拒绝（与客户端约定保持兼容：配对加入方要求 envelope，见 ADR-004）。
- 过期清理：Cron 定期 `DELETE FROM pairing WHERE expires_at < now - 24h`；查询状态时实时判断 `expires_at <= now` 返回 `expired`，不依赖清理任务。

---

## 6. 认证、安全与密钥

### 6.1 设备 token

- 客户端使用 `Authorization: Bearer <token>`。
- D1 只保存 `SHA-256(token)` 的 hex；明文 token 只在创建时返回一次。
- `Authenticate`：按 token hash 查设备；不存在返回 401；`revoked_at != 0` 返回 403；成功后更新 `last_seen_at`。
- `PATCH /v1/devices/{id}` 只允许改名称；`DELETE` 只设置 `revoked_at`（撤销），不物理删除设备行，保留 `blob_ref` 等审计/GC 语义。
- 撤销其他设备时由客户端调用 `PUT /v1/key` 轮换密钥；Worker 只验证 `version == current + 1` 且信封覆盖所有活跃有公钥设备，与 Go relay 一致。
- Worker 自身不生成/解密任何密钥；E2EE 密钥只存在于客户端钥匙串。

### 6.2 初始设备引导

Cloudflare 没有“首次启动打印 token”的本地终端，建议提供离线初始化脚本，而不是公开管理员 HTTP 接口：

1. 部署前执行 D1 迁移并创建 workspace（迁移 SQL 或初始化脚本）。
2. 用脚本生成本地随机 token，计算 SHA-256 hex，写入 D1：

```sh
TOKEN=$(openssl rand -hex 32)
HASH=$(printf '%s' "$TOKEN" | shasum -a 256 | awk '{print $1}')
wrangler d1 execute mallowen-sync --remote --command \
  "INSERT INTO device(id, workspace_id, name, platform, token_hash, created_at, last_seen_at, revoked_at)
   SELECT 'dev-' || lower(hex(randomblob(8))), id, 'MacBook Pro', 'darwin', '$HASH', unixepoch()*1000000, unixepoch()*1000000, 0
   FROM workspace LIMIT 1"
echo "Device token: $TOKEN"
```

3. 在客户端「设置 → 同步 → 手动连接」填入服务器地址和该 token。
4. 其他设备通过配对加入；配对会自动创建新设备 token。

可选便捷方式：部署后设置一次性 secret `INITIAL_DEVICE_TOKEN`，当 workspace 没有设备时允许用它完成首次认证并创建首台设备，创建后立即删除 secret。该方式需要防止并发重复创建，并且不如离线脚本可控，默认不启用。

### 6.3 公钥与信封校验

- 公钥：空或 base64url 解码后 32 字节（X25519）。
- `key_envelope`：字符串，最大 16 KiB；非空即可，Worker 不解析内容。
- 设备名/平台长度限制沿用 Go relay 常量（名称与平台各上限，具体数值从 `internal/relay/server.go` 读取并写入 `protocol.ts` 常量）。
- 配对 claim token 用 SHA-256 存 D1；比较时查询 hash，避免时序侧信道。

### 6.4 CORS 与传输

- 桌面客户端不需要浏览器 CORS；如果未来提供 Web 客户端，再显式配置允许的 `Origin`，默认不返回 `Access-Control-Allow-Origin: *`。
- 强制 HTTPS（Cloudflare 默认提供），不提供明文 HTTP 端点。
- 所有日志不要打印 token、配对码、claim token、key envelope 或 op 内容；路径中的配对码/会话 ID 按 Go relay 规则脱敏为 `{code}`/`{id}`。

---

## 7. 限流、配额与 Cron

### 7.1 限流策略

Go relay 使用进程内 token bucket；Workers 无状态，需要替代方案。建议分两层：

1. **边缘层**：对 `/v1/pairings/*/claim`、`/v1/pairings/*/complete` 配置 Cloudflare Rate Limiting / WAF 规则（按 IP 限制突发请求），同时给 429 响应加 `Retry-After: 1`。
2. **Worker 内层**：对配对 claim/complete 使用 D1 固定窗口计数器（`rate_limit` 表）做兜底，例如：
   - 每 IP 每分钟 30 次 claim；
   - 每配对码每分钟 5 次 claim；
   - 每 IP 每分钟 60 次 complete；
   - 每设备每分钟 600 次 API（可选；如担心 D1 写放大，可只在超过阈值后记录或依赖 Cloudflare 边缘规则）。

D1 计数 SQL（示意）：

```sql
INSERT INTO rate_limit(bucket, window_start, count)
VALUES (?1, ?2, 1)
ON CONFLICT(bucket) DO UPDATE SET
  count = CASE WHEN rate_limit.window_start = excluded.window_start
               THEN rate_limit.count + 1 ELSE 1 END,
  window_start = excluded.window_start;
```

然后查询 `count` 是否超过限制。注意 D1 写入会增加免费额度消耗，优先使用 Cloudflare 边缘限流；D1 计数只保护配对端点。Cron 清理旧 `window_start` 记录。

### 7.2 附件配额

- `MAX_BLOB`：单附件上限，默认 25 MiB；超限 413 `payload_too_large`。
- `BLOB_QUOTA`：通过 `SELECT COALESCE(SUM(bytes),0) FROM blob` 检查；超限 413 `quota_exceeded`；已存在对象不重复计费/拦截。
- `blob` 表与 R2 可能短暂不一致（例如 R2 put 后 D1 失败）：上传前先 `HEAD` R2；若存在则补写 `blob` 记录并返回 204，保证重试自愈。

### 7.3 Cron Trigger

`wrangler.toml` 配置定时任务（例如每小时或每天）：

```toml
[triggers]
crons = ["17 * * * *"]
```

`scheduled` handler 依次执行：

1. 删除过期超过 24 小时的 pairing 行。
2. 删除旧 `rate_limit` 窗口记录。
3. Blob GC：
   - 找出 `blob.created_at < now - 7天` 且不存在任何 `blob_ref` 的 sha；
   - 分批删除 R2 对象和 D1 `blob` 行；
   - 与 Go relay 的 7 天宽限期一致，避免误删刚上传但尚未 retain 的附件。
4. 可选：调用备份导出（见 §9）。

所有清理任务要幂等、可重入；单次处理数量设上限，避免超过 Worker 子请求/CPU 限制。

---

## 8. 存储与 Worker 限制适配

| 约束 | 影响 | 设计应对 |
| --- | --- | --- |
| Workers 无本地文件系统 | 不能写 SQLite 文件/zip 备份/本地 blob 目录 | D1 + R2；备份改为导出到 R2 或依赖 Cloudflare 备份能力 |
| Worker 请求体/内存限制 | 64 MiB 快照、25 MiB 附件不能随意复制多份 | 快照流式写入 R2；附件 25 MiB 可缓冲一次校验哈希；限制并发和最大尺寸 |
| Worker CPU 时间 | 大 JSON 解析/哈希可能消耗 CPU | push 限制 500 op；快照不解析；明文 blob 校验只做一次 SHA-256 |
| D1 无跨请求事务 | 多表写入需保证幂等/原子 | 同一请求用 `DB.batch()`；失败时依赖重试幂等（op_id、blob sha、snapshot seq） |
| D1 批量/语句限制 | 大量 op 或删除可能超限 | push 分片 batch；op 删除循环分批；retain 分批插入 |
| R2 最终一致性/并发写 | 同 key 并发上传/快照覆盖 | 对象按内容寻址/seq 命名，写入幂等；快照更新用 D1 条件更新决定胜者 |
| 无进程内限流/GC 状态 | 多 isolate 不一致 | 边缘限流 + D1 计数；GC 交给 Cron，不依赖内存时间戳 |

### 8.1 与 Go relay 的行为差异

- `/metrics` 不再暴露完整进程内计数器；首版返回简化文本或基础请求计数（可用 D1/Cloudflare 观测替代）。
- 不提供 `-backup`/`-restore`/`-add-device` CLI；用 `wrangler` 脚本或管理脚本替代。
- 首次运行不会自动打印 token，使用初始化脚本或一次性 secret。
- 限流阈值可能略有差异（边缘规则 + D1 窗口），但响应格式保持 429 + `Retry-After`。
- 快照大小上限保持 64 MiB 协议值；实现上建议流式处理，若发现 Worker 内存压力可在 Cloudflare 版本中下调 `MAX_SNAPSHOT` 并在客户端确认可接受（客户端会按上限处理 413）。

---

## 9. 备份与恢复

Cloudflare 版本没有本地 zip 备份，推荐组合：

1. **D1 备份**：
   - 使用 Cloudflare D1 Time Travel / `wrangler d1 export` 做定期导出；
   - 或 Cron 定时把 `workspace`、`device`、`op`、`blob`、`blob_ref`、`snapshot`、`pairing` 表导出为 NDJSON 写入 R2 `backups/{timestamp}/d1/*.ndjson`。
2. **R2 备份**：
   - 开启 R2 bucket 版本控制/对象锁（如可用），或定时将 `blobs/` 与当前快照复制到独立备份 bucket/前缀；
   - 至少保留最近一次可恢复的完整快照（D1 snapshot 行 + R2 snapshot 对象 + 被引用的 blob）。
3. **恢复流程**：
   - 停止写入（可暂时将 Worker 路由切到维护页或返回 503）；
   - 恢复 D1 数据与 R2 对象，校验 `snapshot` 记录对应的对象存在；
   - 恢复后客户端按 cursor/快照继续同步；
   - 恢复工具作为运维脚本提供，不在 Worker HTTP 接口暴露。

---

## 10. 部署步骤

实际部署命令与初始化流程见 [`cloudflare-relay/README.md`](../cloudflare-relay/README.md)。下面保留设计阶段的步骤概览。

1. 安装依赖：Node.js + Wrangler，创建 D1 数据库和 R2 bucket：

```sh
wrangler d1 create mallowen-sync
wrangler r2 bucket create mallowen-sync-blobs
```

2. `wrangler.toml` 绑定示例：

```toml
name = "mallowen-sync"
main = "src/index.ts"
compatibility_date = "2026-12-01"

[[d1_databases]]
binding = "DB"
database_name = "mallowen-sync"
database_id = "<d1-id>"

[[r2_buckets]]
binding = "BLOBS"
bucket_name = "mallowen-sync-blobs"

[vars]
MAX_BLOB = "26214400"
BLOB_QUOTA = "5368709120"
MAX_SNAPSHOT = "67108864"

[triggers]
crons = ["17 * * * *"]
```

> `compatibility_date` 不能超过本地 workerd 二进制支持的上限（wrangler 会自带 workerd）；若启动报错 "newest date supported by this server binary"，升级 wrangler 或把日期降到该上限。当前 `wrangler@4.175.0` / `workerd@1.20261210.1` 支持 `2026-12-01`。

3. 应用 D1 迁移：

```sh
wrangler d1 migrations apply mallowen-sync --remote
```

4. 部署 Worker 并绑定自定义域名（如 `sync.example.com`）：

```sh
wrangler deploy
```

5. 初始化 workspace 与第一台设备 token（见 §6.2），在客户端手动连接。
6. 在客户端生成配对码，让其他设备配对加入。
7. 用 `curl https://sync.example.com/healthz` 与客户端「立即同步」做冒烟测试。

---

## 11. 测试与验收

### 11.1 单元/集成测试

- 使用 `vitest` + `@cloudflare/vitest-plugin`（D1/R2 本地模拟）：
  - 认证：缺失/错误/撤销 token 的 401/403；last_seen 更新。
  - ops：批量 push 幂等（重复 op_id 返回同 seq）、rejected 不阻塞其他 op、pull 分页/`has_more`/limit 上限、`snapshot_required`。
  - snapshot：seq 校验、`snapshot_ahead`/`snapshot_stale`、旧快照替换、op 压缩删除、GET/HEAD 头。
  - blobs：明文哈希校验、E2EE 跳过校验、重复上传 204、大小/配额 413、retain 替换引用、GC 宽限期。
  - pairing：完整流程、过期、重复 claim 409、SAS 拒绝、key envelope 缺失/过大、单发起设备只保留一个会话。
  - key：版本递增校验、缺少设备信封、非活跃设备过滤。
  - rate limit：窗口计数与 429 响应。

### 11.2 与 Go 客户端兼容性测试

- 已实现可选的 Go 集成测试 `internal/app/cloudflare_integration_test.go`（`TestCloudflareRelayIntegration`），默认跳过；设置 `MALLOWEN_CF_RELAY_URL` 与 `MALLOWEN_CF_RELAY_TOKEN` 后运行。
- 一键本地联调：`cloudflare-relay/scripts/local-integration.sh` 使用临时 D1/R2 状态（`--persist-to`）应用迁移、写入设备 token、启动 `wrangler dev`，再运行上述 Go 集成测试。测试要求空 workspace（脚本每次都会新建隔离状态）。
- 已覆盖：配对 SAS/key envelope、E2EE op/附件/快照往返、410 快照恢复、工作区密钥轮换、设备撤销（403）与剩余设备重新封装、并发推送幂等。
- 手工冒烟（待做）：Mac 客户端手动连接 → 第二台设备配对 → 上传图片附件 → 修改任务观察同步与冲突 → 撤销设备 → 重建快照。

### 11.3 验收标准

- 现有客户端不修改同步代码即可完成手动连接、配对、增量同步、附件同步、快照恢复、密钥轮换。
- 所有 `/v1` 错误码/状态码/响应头与 v1 契约一致。
- E2EE 工作区中 Worker/D1/R2 均不出现明文 op 值、明文附件或可读快照内容。
- Cron 清理后过期 pairing/无引用 blob 被正确删除，活跃数据不受影响。
- 单用户日常使用在 Cloudflare 免费额度内；超出额度时返回明确 429/413/503，客户端按既有逻辑重试或提示。

---

## 12. 迁移与运维注意

- **从 Go relay 迁移**：首版不提供 D1 导入工具。推荐流程：
  1. 部署 Cloudflare relay 并初始化第一台设备 token；
  2. 选一台数据完整的设备，在客户端切换服务器（会提示清空本地同步历史并重新上传当前数据）；
  3. 其他设备通过配对加入新 relay 并拉取快照。
  - 注意：客户端切换服务器会 rebase 本地同步历史；不要让多台设备各自独立上传未协调的历史，先完成第一台设备上传，再让其他设备配对/引导。后续可做 Go relay SQLite → D1 的离线迁移工具。
- **备份责任**：Cloudflare 版本没有本地 zip 文件；上线前必须配置 §9 的 D1/R2 备份方案，并在恢复演练中验证。
- **额度监控**：关注 Workers 请求数、D1 读写行数、R2 存储/操作数；在 Cloudflare Dashboard 设置预算/告警。具体免费额度以 Cloudflare 当前官方定价为准。
- **单实例假设**：D1 本身支持并发，但配对/快照逻辑依赖条件更新；不要在 Worker 之外再启动第二个写入同一 workspace 的服务端。

---

## 13. 提醒渠道（邮件 / WxPusher）

已实现与 Go relay 一致的提醒接口（`docs/email-reminders-v1.md`），客户端无需改动：

- 路由：`/v1/email/config`、`/v1/email/verify`、`/v1/email/verify/confirm`、`/v1/email/reminders`、`/v1/email/deliveries`、`/v1/email/test`；`/v1/wxpusher/config`、`/v1/wxpusher/test`。
- 迁移 `migrations/0002_reminders.sql`：`email_config`、`wxpusher_config`、`email_reminder`、`email_delivery`（含 `channel`，唯一键 `(workspace_id, reminder_id, fire_at, channel)`）。
- 发送：邮件仅支持 Resend HTTP API（Workers 不支持 SMTP）；WxPusher 使用 SPT simple-push，SPT 只写不回显。支持 `generic` / `full` 内容模式，每个渠道独立存储/发送。
- 定时：`wrangler.toml` 配置 `* * * * *`（每分钟处理到期投递，每次最多 10 条）和 `17 * * * *`（维护/备份 + 投递）；失败按 1m/5m/15m/1h 退避最多 5 次，永久错误立即失败；邮件带 `Idempotency-Key`。
- 存储/配置：`EMAIL_PROVIDER=resend|auto`、`RESEND_API_KEY`、`EMAIL_FROM`、可选 `RESEND_BASE_URL`；`WXPUSHER`（默认 true）、可选 `WXPUSHER_BASE_URL`；同时接受 `MALLOWEN_*` 别名。
- 测试：`tests/reminders.test.ts` 覆盖配置、验证码、测试发送、计划/取消、双渠道投递、重试/永久失败、SPT 不回显、stale_schedule 与限流。`/admin` 面板仍未移植。

---

## 13. 待确认决策（实现前）

1. Worker 框架：原生 `fetch` 路由 vs Hono（建议保持依赖极小；若用 Hono，固定版本并只使用路由/中间件）。
2. 限流：Cloudflare Rate Limiting 规则是否满足免费计划需求；D1 固定窗口是否只用于配对端点。
3. 备份：D1 Time Travel/导出 + R2 版本控制是否足够，还是需要 Worker Cron 自定义 NDJSON 导出。
4. 初始设备引导：离线 `wrangler` 脚本 vs 一次性 `INITIAL_DEVICE_TOKEN` secret（建议离线脚本）。
5. 快照上限与流式实现：保持 64 MiB 协议上限还是 Cloudflare 版本下调 `MAX_SNAPSHOT`（需同步更新客户端/文档说明）。
6. 是否需要在 Worker 中提供简化 `/metrics`，或完全依赖 Cloudflare Analytics/Logpush。
