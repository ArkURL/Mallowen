# Mallowen 同步设置与服务器部署指南

[中文](#中文) · [English](#english)

这份文档说明 Mallowen 的同步使用方式、客户端设置步骤，以及自托管同步服务器（relay）的部署方法。同步是可选的：不开启时，所有数据只保存在本机。

相关文档：

- [同步服务器运维与参数](sync-server.md)
- [Cloudflare relay 设计文档](cloudflare-relay.md)
- [v1 同步协议契约](sync-server-v1.md)
- [ADR-002：本地优先的 op-log 同步](adr/0002-local-first-sync.md)
- [ADR-004：无账号的设备配对与同步](adr/0004-device-pairing-sync.md)

---

## 中文

### 1. 同步方式概览

| 方式 | 适用场景 | 安全性 | 设置入口 |
| --- | --- | --- | --- |
| 仅保存在本机（默认） | 不需要多设备同步 | 数据不离开本机 | 无需设置 |
| 手动连接服务器 | 第一台设备接入自托管 relay，或单设备同步 | 依赖 HTTPS；未配对时明文传输 | 设置 → 同步 → 手动连接 |
| 设备配对（推荐） | 多台设备接入同一工作区 | 自动下发工作区密钥，op、附件和快照端到端加密 | 设置 → 同步 → 配对设备 |

说明：

- 一个 relay 对应一个用户、一个工作区。
- 第一台设备必须先用「手动连接」填入服务器地址和设备 token。
- 其他设备推荐用「用配对码加入」，不要重复手动填写 token；配对会自动下发工作区密钥并启用端到端加密。
- 手动 token 连接没有工作区密钥时以明文同步（仍需 HTTPS 保护链路）；完成一次配对后，工作区开始使用端到端加密。

### 2. 准备工作

1. 按本文第 4 节部署同步服务器，得到一个可从客户端访问的 HTTPS 地址，例如 `https://sync.example.com`。
2. 取得第一台设备的 token：
   - 服务器首次启动时会在日志中打印一次；
   - 或者在服务器上执行 `mallowen-sync -add-device -device-name "MacBook Pro"` 再生成一个。
3. 确认服务器地址可从客户端访问：浏览器或 `curl https://sync.example.com/healthz` 返回 `ok`。

### 3. 客户端设置

#### 3.1 第一台设备：手动连接

1. 打开 **设置 → 同步**。
2. 点击 **手动连接**，填写：
   - **服务器地址**：完整的 relay 地址，可带路径前缀，例如 `https://sync.example.com`；
   - **设备 token**：服务器首次启动或 `-add-device` 打印的 token。
3. 点击 **保存并连接**。
4. 状态卡片应显示已连接或已同步。之后可以：
   - **立即同步**：马上与服务器交换变更；
   - **重建快照**：重新上传当前数据快照（一般不需要手动操作）；
   - **断开同步**：清除服务器地址和 token，本地数据保留。

#### 3.2 其他设备：用配对码加入

在已经连接同步的设备（发起方）上：

1. 打开 **设置 → 同步 → 配对设备**。
2. 点击 **显示配对码**，屏幕会显示 8 位配对码、二维码和 6 位安全校验码（配对码 5 分钟内有效）。

在新设备（加入方）上：

1. 打开 **设置 → 同步**。
2. 点击 **用配对码加入**。
3. 填写服务器地址和 8 位配对码，点击 **加入配对**。
4. 两台设备会显示相同的 6 位安全校验码，核对一致后，在发起方点击 **确认配对**。
5. 加入方自动保存新的设备 token 和工作区密钥，完成配对并开始同步。

二维码编码的是 `mallowen://pair?url=...&code=...&name=...`，可供支持扫码的客户端使用；桌面端可直接输入配对码。

#### 3.3 设备管理

在 **设置 → 同步 → 已配对设备** 中可以：

- **重命名**设备，方便区分多台机器；
- **撤销**设备：
  - 撤销其他设备会轮换工作区密钥，剩余设备下次同步时自动采用新密钥；
  - 撤销当前设备会让这台 Mac 退出同步，本地数据保留；
  - 被撤销的设备会提示同步已失效，需要用另一台设备重新生成配对码加入。

#### 3.4 自动同步与状态

- 应用会在启动、保存同步配置、本地修改安静约 1 秒后、窗口重新聚焦和网络恢复时自动同步。
- 同步失败会按 2 秒、5 秒、15 秒、60 秒退避重试。
- 设备 token 失效（401/403）时会停止重试、从钥匙串清除 token，并提示重新配对。
- 配置同步后，侧边栏底部会显示同步状态和待推送数量；点击可打开同步设置。未配置同步时不显示状态栏。

#### 3.5 安全与数据说明

- 设备 token、工作区密钥和本机 X25519 私钥保存在系统钥匙串（Keychain）中，不写入 SQLite。
- 配对完成后，op 字段值、附件内容和快照在客户端加密后才上传；服务器只保存密文和必要的同步元数据（设备名、时间、大小、序号等）。
- 手动 token 连接在未建立工作区密钥前是明文传输，务必使用 HTTPS；不要把 relay 直接暴露在公网明文端口上。
- **更换服务器**会先确认，然后清空本地同步历史并把当前数据重新上传到新服务器。
- **导入 JSON 或恢复备份**会断开同步，把导入的数据作为新的本地历史，下次连接时重新上传，避免混入旧同步历史。
- 多台设备都曾各自创建过收件箱时，首次同步会自动合并多余的收件箱，任务不会丢失。
- 两台设备修改同一字段时，保留较新的修改，并在任务详情中显示冲突提示。

#### 3.6 常见问题

- **保存后看不到错误/连接失败**：查看同步状态卡片中的错误文本；确认 `healthz` 可访问、地址使用 `https://`、token 正确。
- **配对码无效或过期**：配对码 5 分钟内有效且只能使用一次，请在发起方重新生成。
- **提示缺少密钥信封/密钥版本不匹配**：配对流程被中断或被篡改，重新生成配对码再配对一次。
- **同步已失效**：设备被撤销或 token 被清除，用另一台已连接设备生成配对码重新加入。
- **附件很大导致上传失败**：检查服务器 `-max-blob` 和 `-blob-quota`，以及反向代理的请求体大小限制。

### 4. 服务端设置（自托管 relay）

relay 是单个 Go 二进制程序，数据由 SQLite 数据库和附件目录组成；它使用 MyGo 的 SQLite 原生共享库，不依赖 cgo。环境要求：Go 1.27.3+（从源码构建时）或 Docker。

#### 4.1 方式 A：Docker Compose（推荐）

仓库提供 `Dockerfile` 和 `docker-compose.yml`：

```sh
docker compose up -d
docker compose logs sync
```

- 首次启动会创建默认工作区，并在日志中打印一次设备 token；也可以在启动前设置环境变量 `MALLOWEN_SYNC_TOKEN` 自定义第一台设备的 token。
- 容器内监听 `0.0.0.0:8787`，compose 默认只发布到宿主机 `127.0.0.1:8787`；远程设备访问时请在前面放 TLS 反向代理。
- 数据库、附件和自动备份都保存在 `mallowen-sync` 数据卷的 `/data` 下。
- 不用 compose 时：

```sh
docker build -t mallowen-sync .
docker run -d --name mallowen-sync \
  -p 127.0.0.1:8787:8787 \
  -v mallowen-sync:/data \
  -e MALLOWEN_SYNC_TOKEN= \
  mallowen-sync
```

#### 4.2 方式 B：直接运行二进制

```sh
go build -o /tmp/relay/mallowen-sync ./cmd/mallowen-sync
```

把对应平台的 SQLite 原生库（Linux `libSqlitecore.so`、macOS `.dylib`）放在二进制旁边，或用 `MYGO_NATIVE_SQLITECORE` 指向它，然后运行：

```sh
/tmp/relay/mallowen-sync \
  -addr 127.0.0.1:8787 \
  -db ./mallowen-sync.db \
  -blobs ./blobs \
  -backup-dir ./backups
```

首次运行会创建数据库、默认工作区和第一台设备，并打印设备 token（只打印一次，请妥善保存）。常用参数：

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8787` | 监听地址；非回环地址且未启用 TLS 时会警告 |
| `-db` | `mallowen-sync.db` | SQLite 数据库文件 |
| `-blobs` | `blobs` | 附件目录 |
| `-token` | `$MALLOWEN_SYNC_TOKEN` | 第一台设备的 token；为空时自动生成 |
| `-device-name` | 主机名 | 第一台设备的名称 |
| `-max-blob` | 25 MiB | 单个附件大小上限（字节） |
| `-blob-quota` | 5 GiB | 工作区附件总容量上限；`0` 表示不限 |
| `-cert` / `-key` | 空 | 直接由 relay 提供 TLS |
| `-add-device` | false | 新增一个设备 token 并退出 |
| `-backup` | 空 | 立即写一份备份压缩包并退出 |
| `-restore` | 空 | 恢复备份并退出；恢复前需停止服务 |
| `-force` | false | 恢复时覆盖已有数据 |
| `-backup-dir` | 空 | 自动备份目录；为空则不自动备份 |
| `-backup-every` | `24h` | 自动备份间隔 |
| `-backup-keep` | `7` | 保留的自动备份数量 |

新增设备 token（在服务停止或维护时执行，命令会打印 token 后退出）：

```sh
/tmp/relay/mallowen-sync -db ./mallowen-sync.db -blobs ./blobs \
  -add-device -device-name "MacBook Pro"
```

#### 4.3 方式 C：systemd 服务

适合 Linux 服务器。先安装二进制和 SQLite 原生库：

```sh
sudo useradd --system --home /var/lib/mallowen-sync --shell /usr/sbin/nologin mallowen
sudo install -d -o mallowen -g mallowen /var/lib/mallowen-sync
sudo install -m 0755 mallowen-sync /usr/local/bin/
sudo install -d /usr/local/lib/mallowen-sync
sudo install -m 0644 libSqlitecore.so /usr/local/lib/mallowen-sync/
sudo install -m 0644 deploy/mallowen-sync.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now mallowen-sync
journalctl -u mallowen-sync -f
```

unit 默认监听 `127.0.0.1:8787`，状态目录为 `/var/lib/mallowen-sync`，自动备份写入 `/var/lib/mallowen-sync/backups`。首次启动的 token 会打印到 journal。

#### 4.4 TLS 与反向代理

生产环境必须通过 TLS 访问：

- 推荐让 relay 监听回环地址，由 Caddy 或 nginx 终止 TLS 并反代到 `127.0.0.1:8787`；仓库提供 `deploy/Caddyfile` 和 `deploy/nginx.conf` 作为起点。
- nginx 示例已把 `client_max_body_size` 提到 64m，确保附件上传不被拦截。
- 也可以给 relay 传 `-cert` 和 `-key` 直接提供 TLS。
- 客户端里的「服务器地址」填写对外的 HTTPS 地址（可以带路径前缀，例如 `https://example.com/mallowen`）。

#### 4.5 备份与恢复

- 数据库和 `blobs` 目录是一个整体，备份和迁移时必须一起保存。
- 自动备份：

```sh
mallowen-sync -db /var/lib/mallowen-sync/relay.db \
  -blobs /var/lib/mallowen-sync/blobs \
  -backup-dir /var/lib/mallowen-sync/backups \
  -backup-every 24h -backup-keep 7
```

- 手动备份可在服务运行时执行：

```sh
mallowen-sync -db /var/lib/mallowen-sync/relay.db \
  -blobs /var/lib/mallowen-sync/blobs \
  -backup /var/lib/mallowen-sync/backups/$(date +%F).zip
```

- 恢复前先停止服务：

```sh
sudo systemctl stop mallowen-sync
mallowen-sync -db /var/lib/mallowen-sync/relay.db \
  -blobs /var/lib/mallowen-sync/blobs \
  -restore /var/lib/mallowen-sync/backups/mallowen-sync-20260101T000000Z.zip -force
sudo systemctl start mallowen-sync
```

#### 4.6 健康检查与运维

- `GET /healthz` 返回 `ok`，无需认证。
- `GET /metrics` 返回进程内 Prometheus 文本指标（请求数、5xx、并发、ops 推拉、blob 上传下载、运行时间等），无需认证。
- 日志为 JSON 行，包含 `request_id`、方法、路径、状态、耗时、字节数、设备 ID 等；配对码和会话 ID 会在日志中脱敏。
- 限流状态和 blob GC 的“上次运行时间”保存在进程内存中，按单实例部署设计；不要同时启动多个 relay 进程共用同一数据库和附件目录。
- 升级 relay 前先备份；数据库迁移使用 `PRAGMA user_version` 自动执行，旧版本数据库会在启动时升级。

---

## English

### 1. Sync Options Overview

| Option | When to use | Security | Where to configure |
| --- | --- | --- | --- |
| Local only (default) | No multi-device sync needed | Data never leaves this Mac | Nothing to configure |
| Manual server connection | First device connecting to your self-hosted relay, or a single synced device | Requires HTTPS; plaintext until a workspace key exists | Settings → Sync → Connect manually |
| Device pairing (recommended) | Multiple devices in one workspace | Workspace key delivered automatically; ops, attachments, and snapshots are end-to-end encrypted | Settings → Sync → Pair devices |

Notes:

- One relay hosts one user and one workspace.
- The first device must use "Connect manually" with the server URL and device token.
- Other devices should use "Join with code" instead of reusing a token manually; pairing delivers the workspace key and enables end-to-end encryption.
- A manual token connection without a workspace key syncs plaintext (still protected by HTTPS). Once pairing is completed, the workspace uses end-to-end encryption.

### 2. Before You Start

1. Deploy the relay as described in section 4 and get an HTTPS URL reachable from your devices, for example `https://sync.example.com`.
2. Get the first device token:
   - printed once in the server log on first start; or
   - create another token on the server with `mallowen-sync -add-device -device-name "MacBook Pro"`.
3. Verify the URL: `curl https://sync.example.com/healthz` should return `ok`.

### 3. Client Setup

#### 3.1 First Device: Connect Manually

1. Open **Settings → Sync**.
2. Click **Connect manually** and fill in:
   - **Server URL**: full relay URL, optionally with a path prefix, e.g. `https://sync.example.com`;
   - **Device token**: the token printed on the server's first start or by `-add-device`.
3. Click **Save and connect**.
4. The status card should show Connected or Synced. You can then:
   - **Sync now**: exchange changes immediately;
   - **Rebuild snapshot**: upload a fresh snapshot (rarely needed);
   - **Disconnect**: clear the server URL and token while keeping local data.

#### 3.2 More Devices: Join with a Pairing Code

On a device that is already connected (initiator):

1. Open **Settings → Sync → Pair devices**.
2. Click **Show pairing code**. It shows an 8-character code, a QR code, and a 6-digit security code (valid for 5 minutes).

On the new device (joiner):

1. Open **Settings → Sync**.
2. Click **Join with code**.
3. Enter the server URL and the 8-character code, then click **Join**.
4. Both devices show the same 6-digit security code. After comparing them, click **Confirm** on the initiator.
5. The joiner stores its new device token and workspace key, completes pairing, and starts syncing.

The QR code encodes `mallowen://pair?url=...&code=...&name=...` for clients that support scanning; desktop clients can enter the code directly.

#### 3.3 Device Management

In **Settings → Sync → Paired devices** you can:

- **Rename** devices to tell machines apart;
- **Revoke** devices:
  - revoking another device rotates the workspace key, and remaining devices adopt it on their next sync;
  - revoking the current device signs this Mac out of sync while keeping local data;
  - a revoked device reports that sync was revoked and must join again with a new code from another device.

#### 3.4 Automatic Sync and Status

- The app syncs at launch, after saving sync settings, about one second after local edits settle, when the window regains focus, and when the network returns.
- Failed syncs retry with backoff: 2s, 5s, 15s, then 60s.
- When a token is rejected (401/403), retries stop, the token is removed from the keychain, and the UI asks you to pair again.
- After sync is configured, the sidebar footer shows status and pending operations; click it to open Sync settings. It stays hidden while sync is off.

#### 3.5 Security and Data Notes

- Device tokens, workspace keys, and the device's X25519 private key are stored in the OS keychain, never in SQLite.
- After pairing, op values, attachment contents, and snapshots are encrypted on the client before upload. The relay only stores ciphertext and sync metadata (device names, timestamps, sizes, sequence numbers).
- Manual token connections are plaintext until a workspace key exists; always use HTTPS and never expose the relay directly on a public plaintext port.
- **Changing servers** asks for confirmation, clears local sync history, and uploads current data to the new server.
- **Importing JSON or restoring a backup** disconnects sync and records imported rows as fresh local history so old sync history is not mixed in.
- If several devices each created an Inbox before pairing, the first sync merges the extra Inboxes and moves their tasks without losing data.
- When two devices change the same field, the newer change wins and the task details show a conflict notice.

#### 3.6 Troubleshooting

- **Connection fails after saving**: read the error on the sync status card; verify `healthz`, use an `https://` URL, and check the token.
- **Pairing code invalid or expired**: codes last 5 minutes and work once; generate a new code on the initiator.
- **Missing key envelope / key version mismatch**: pairing was interrupted or tampered with; generate a new code and pair again.
- **Sync revoked**: the device was revoked or the token was cleared; join again with a code from another connected device.
- **Large attachment upload fails**: check the server's `-max-blob` and `-blob-quota`, and the reverse proxy's request body limit.

### 4. Server Setup (Self-Hosted Relay)

The relay is a single Go binary. Its state is a SQLite database plus a blob directory; it loads MyGo's native SQLite shared library and does not use cgo. Requirements: Go 1.27.3+ (when building from source) or Docker.

#### 4.1 Option A: Docker Compose (Recommended)

The repository includes `Dockerfile` and `docker-compose.yml`:

```sh
docker compose up -d
docker compose logs sync
```

- The first start creates the default workspace and prints a device token once. Set `MALLOWEN_SYNC_TOKEN` before starting to choose the first token yourself.
- The container listens on `0.0.0.0:8787`; compose publishes it on host `127.0.0.1:8787` only. Put a TLS reverse proxy in front for remote devices.
- Database, blobs, and automatic backups live under `/data` on the `mallowen-sync` volume.
- Without compose:

```sh
docker build -t mallowen-sync .
docker run -d --name mallowen-sync \
  -p 127.0.0.1:8787:8787 \
  -v mallowen-sync:/data \
  -e MALLOWEN_SYNC_TOKEN= \
  mallowen-sync
```

#### 4.2 Option B: Run the Binary Directly

```sh
go build -o /tmp/relay/mallowen-sync ./cmd/mallowen-sync
```

Place the platform's native SQLite library (Linux `libSqlitecore.so`, macOS `.dylib`) next to the binary, or point `MYGO_NATIVE_SQLITECORE` at it, then run:

```sh
/tmp/relay/mallowen-sync \
  -addr 127.0.0.1:8787 \
  -db ./mallowen-sync.db \
  -blobs ./blobs \
  -backup-dir ./backups
```

On first run it creates the database, default workspace, and first device, and prints the device token once. Common flags:

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8787` | Listen address; warns on non-loopback addresses without TLS |
| `-db` | `mallowen-sync.db` | SQLite database file |
| `-blobs` | `blobs` | Attachment directory |
| `-token` | `$MALLOWEN_SYNC_TOKEN` | First device token; generated when empty |
| `-device-name` | hostname | Name recorded for the first device |
| `-max-blob` | 25 MiB | Maximum attachment size in bytes |
| `-blob-quota` | 5 GiB | Workspace attachment storage cap; `0` means unlimited |
| `-cert` / `-key` | empty | Serve TLS directly from the relay |
| `-add-device` | false | Create one more device token and exit |
| `-backup` | empty | Write one backup archive and exit |
| `-restore` | empty | Restore a backup and exit; stop the relay first |
| `-force` | false | Replace existing data when restoring |
| `-backup-dir` | empty | Directory for automatic backups; empty disables them |
| `-backup-every` | `24h` | Interval between automatic backups |
| `-backup-keep` | `7` | Number of automatic backups to keep |

Add a device token (prints the token and exits):

```sh
/tmp/relay/mallowen-sync -db ./mallowen-sync.db -blobs ./blobs \
  -add-device -device-name "MacBook Pro"
```

#### 4.3 Option C: systemd Service

For Linux servers. Install the binary and native SQLite library first:

```sh
sudo useradd --system --home /var/lib/mallowen-sync --shell /usr/sbin/nologin mallowen
sudo install -d -o mallowen -g mallowen /var/lib/mallowen-sync
sudo install -m 0755 mallowen-sync /usr/local/bin/
sudo install -d /usr/local/lib/mallowen-sync
sudo install -m 0644 libSqlitecore.so /usr/local/lib/mallowen-sync/
sudo install -m 0644 deploy/mallowen-sync.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now mallowen-sync
journalctl -u mallowen-sync -f
```

The unit listens on `127.0.0.1:8787`, keeps state under `/var/lib/mallowen-sync`, and writes automatic backups to `/var/lib/mallowen-sync/backups`. The first-run token is printed to the journal.

#### 4.4 TLS and Reverse Proxy

Production deployments must use TLS:

- Prefer listening on loopback and terminating TLS with Caddy or nginx in front of `127.0.0.1:8787`; `deploy/Caddyfile` and `deploy/nginx.conf` are starting points.
- The nginx example raises `client_max_body_size` to 64m so attachment uploads succeed.
- Alternatively pass `-cert` and `-key` to the relay to serve TLS directly.
- Enter the public HTTPS URL in the client's Server URL field (a path prefix is allowed, e.g. `https://example.com/mallowen`).

#### 4.5 Backup and Restore

- The database and `blobs` directory are one unit; back them up and migrate them together.
- Automatic backups:

```sh
mallowen-sync -db /var/lib/mallowen-sync/relay.db \
  -blobs /var/lib/mallowen-sync/blobs \
  -backup-dir /var/lib/mallowen-sync/backups \
  -backup-every 24h -backup-keep 7
```

- One-off backup while the relay is running:

```sh
mallowen-sync -db /var/lib/mallowen-sync/relay.db \
  -blobs /var/lib/mallowen-sync/blobs \
  -backup /var/lib/mallowen-sync/backups/$(date +%F).zip
```

- Stop the service before restoring:

```sh
sudo systemctl stop mallowen-sync
mallowen-sync -db /var/lib/mallowen-sync/relay.db \
  -blobs /var/lib/mallowen-sync/blobs \
  -restore /var/lib/mallowen-sync/backups/mallowen-sync-20260101T000000Z.zip -force
sudo systemctl start mallowen-sync
```

#### 4.6 Health Checks and Operations

- `GET /healthz` returns `ok` without authentication.
- `GET /metrics` returns process-local Prometheus text metrics (requests, 5xx, in-flight requests, ops pushed/pulled, blobs uploaded/downloaded, uptime) without authentication.
- Logs are JSON lines with `request_id`, method, path, status, duration, bytes, and device ID; pairing codes and session IDs are redacted.
- Rate limiters and the blob GC last-run time are process-local; run a single relay instance per database and blob directory.
- Back up before upgrading. Database migrations use `PRAGMA user_version` and run automatically on startup.
