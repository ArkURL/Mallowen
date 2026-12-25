# Mallowen Email Reminder v1 API 设计

状态：已实现（2026-12-24）。Go relay（`internal/relay`、`cmd/mallowen-sync`）、协议类型（`protocol/email.go`）和客户端设置页（`cmd/mallowen/email_settings.go`）均按本文实现。

本文定义 Mallowen 邮件提醒的服务端接口。设计目标是让客户端继续作为提醒时间和内容的唯一来源，服务端负责保存计划、去重、定时发送、重试和记录发送结果，并与现有 `docs/sync-server-v1.md` 的鉴权、错误格式和 workspace 模型保持一致。

## 1. 范围与约定

- 一个 workspace 对应一个收件邮箱配置。
- 所有接口使用设备 Bearer token 鉴权：`Authorization: Bearer <device token>`。
- 路径相对于服务端 base URL，均以 `/v1` 开头。
- 时间统一为 `int64` Unix 微秒（UTC）。
- `timezone` 为 IANA 时区名，仅用于邮件中的时间展示。
- JSON 字段使用 `snake_case`；客户端忽略未知字段。
- 错误响应沿用现有格式：

```json
{
  "error": "invalid_request",
  "message": "human readable explanation",
  "details": {}
}
```

- 邮件服务配置（SMTP 或 Resend HTTP API）属于服务端部署配置（启动参数或环境变量），不通过本 API 下发。
- 邮件内容分两种模式：
  - `generic`（默认）：服务端只收到 `reminder_id`、`todo_id`、`fire_at`、`timezone`，邮件不包含任务标题，保持端到端加密边界。
  - `full`：用户显式开启后，客户端额外上传 `title`、`body`、`project`、`due_at` 明文，仅用于邮件发送；客户端设置页必须明确提示这些字段会离开端到端加密范围。

v1 默认决策：

- 默认内容模式为 `generic`。
- 开启发送前必须完成收件邮箱验证。
- 每日摘要不在 v1 范围内，后续可复用发送记录表增加 `kind: "digest"` 或独立接口。

## 2. 接口总览

| 方法 | 路径 | 作用 |
|---|---|---|
| `GET` | `/v1/email/config` | 读取当前 workspace 邮件配置和服务器能力 |
| `PUT` | `/v1/email/config` | 修改启用状态、收件人、内容模式 |
| `POST` | `/v1/email/verify` | 向收件人发送验证码 |
| `POST` | `/v1/email/verify/confirm` | 提交验证码完成邮箱验证 |
| `PUT` | `/v1/email/reminders` | 全量替换当前待发送的邮件提醒计划 |
| `GET` | `/v1/email/reminders` | 查看当前已排期的提醒 |
| `GET` | `/v1/email/deliveries` | 查看最近发送记录和失败原因 |
| `POST` | `/v1/email/test` | 发送测试邮件（需已验证邮箱） |
| `GET` | `/v1/wxpusher/config` | 读取当前 workspace 的 WxPusher 配置（不返回 SPT 明文） |
| `PUT` | `/v1/wxpusher/config` | 修改启用状态、SPT、内容模式；SPT 留空表示保持已保存令牌 |
| `POST` | `/v1/wxpusher/test` | 发送测试推送（需已启用且已配置 SPT） |

## 3. 配置接口

### 3.1 `GET /v1/email/config`

Response 200：

```json
{
  "enabled": true,
  "recipient": "me@example.com",
  "content_mode": "generic",
  "verified": true,
  "server_ready": true,
  "from": "Mallowen <reminders@example.com>",
  "updated_at": 1765000000000000
}
```

字段说明：

- `enabled`：是否启用邮件提醒。
- `recipient`：收件邮箱。
- `content_mode`：`generic` 或 `full`。
- `verified`：收件邮箱是否已验证。
- `server_ready`：服务端是否已配置 SMTP/邮件服务；为 `false` 时客户端禁用启用开关。
- `from`：服务端配置的发件人显示值，只读。
- `updated_at`：配置最后修改时间。

### 3.2 `PUT /v1/email/config`

Request：

```json
{
  "enabled": true,
  "recipient": "me@example.com",
  "content_mode": "full"
}
```

规则：

- `enabled=true` 时 `recipient` 必填，且必须为合法邮箱格式。
- `content_mode` 为 `generic | full`，默认 `generic`。
- 收件人变更时，服务端重置 `verified=false`，并取消该 workspace 尚未发送的邮件任务；客户端需要重新验证并重新提交提醒计划。
- `content_mode` 变更后，客户端应重新提交提醒计划（从 `generic` 切到 `full` 需要补传标题等字段）。
- 服务端未配置邮件服务时，`enabled=true` 返回 `503 email_unavailable`。
- 未验证邮箱时允许保存配置，但服务端不会发送；`POST /v1/email/test` 返回 `409 email_not_verified`。

Response 200：返回更新后的 config（同 3.1）。

## 4. 邮箱验证

### 4.1 `POST /v1/email/verify`

向当前配置的收件人发送 6 位验证码，有效期 10 分钟；服务端只保存验证码哈希。

Response 200：

```json
{
  "sent": true,
  "expires_at": 1765000600000000
}
```

限流：同一 workspace 每分钟 1 次、每小时 5 次；超限返回 `429 rate_limited`。

错误：

- `400 email_not_configured`：尚未配置收件邮箱。
- `503 email_unavailable`：服务端邮件服务不可用。
- `429 rate_limited`：发送过于频繁。

### 4.2 `POST /v1/email/verify/confirm`

Request：

```json
{
  "code": "123456"
}
```

Response 200：返回更新后的 config，其中 `verified=true`。

错误：

- `400 invalid_code`：验证码错误。
- `410 code_expired`：验证码过期。
- `409 already_verified`：邮箱已经验证。

## 5. 提醒计划同步

### 5.1 `PUT /v1/email/reminders`

采用全量替换语义：请求中的列表就是该 workspace 当前所有应发送的未来提醒。之前存在但本次未出现的任务会被取消（已发送或正在发送的除外）。客户端不需要维护复杂的增量取消逻辑。

Request：

```json
{
  "base_seq": 1234,
  "reminders": [
    {
      "reminder_id": "rem-01J...",
      "todo_id": "todo-01J...",
      "fire_at": 1765000000000000,
      "due_at": 1765003600000000,
      "timezone": "Asia/Shanghai",
      "title": "写周报",
      "body": "整理本周进展",
      "project": "工作"
    }
  ]
}
```

字段规则：

- `base_seq`：客户端提交前已应用到的最新服务端同步 `server_seq`。服务端若发现 `base_seq < 最新 seq`，返回 `409 stale_schedule`（`details.latest_seq` 为最新序号），客户端应先同步再重算计划，避免用旧数据覆盖新计划。
- `reminder_id`：必需，workspace 内唯一，建议直接使用 `domain.Reminder.ID`。
- `todo_id`：必需，不透明 ID。
- `fire_at`：必需，未来时间；`fire_at <= now` 的任务服务端跳过，不发送。
- `due_at`：可选，仅用于邮件展示。
- `timezone`：可选，IANA 时区名，缺省使用服务端 UTC。
- `title`、`body`、`project`：仅在 `content_mode=full` 时使用；`generic` 模式下服务端忽略且不保存这些字段。
- 单次最多 500 条；超过返回 `400 too_many_reminders`。
- 请求内 `reminder_id` 重复返回 `400 invalid_request`。
- 校验采用全量校验：任一条非法则整个请求失败，不部分替换。
- 未配置收件人或收件人未验证时返回 `409 email_not_verified`。

Response 200：

```json
{
  "scheduled": 5,
  "skipped_past": 1,
  "cancelled": 2,
  "next_fire_at": 1765000000000000,
  "server_time": 1764999000000000
}
```

服务端行为：

- 在单个事务中原子替换该 workspace 的待发送计划。
- 同一 `(workspace_id, reminder_id, fire_at)` 只发送一次，重复提交或重试是幂等的。
- 发送前再次检查任务仍处于待发送状态；已被新计划取消或改期的任务不会发送。
- 发送失败按指数退避重试，默认最多 5 次，结果记录在 deliveries 中。
- 取消只影响尚未发送的任务；已经进入 `sending` 或 `sent` 的任务保持不变。

### 5.2 `GET /v1/email/reminders`

用于设置页展示「已安排 N 封邮件，下一封时间」。

Response 200：

```json
{
  "reminders": [
    {
      "reminder_id": "rem-01J...",
      "todo_id": "todo-01J...",
      "fire_at": 1765000000000000,
      "title": "写周报",
      "status": "pending"
    }
  ],
  "next_fire_at": 1765000000000000,
  "updated_at": 1765000000000000
}
```

`generic` 模式下 `title` 为空字符串。

## 6. 发送记录与测试

### 6.1 `GET /v1/email/deliveries?limit=20`

Response 200：

```json
{
  "deliveries": [
    {
      "id": "del-01J...",
      "reminder_id": "rem-01J...",
      "fire_at": 1765000000000000,
      "recipient": "me@example.com",
      "status": "sent",
      "attempts": 1,
      "last_error": "",
      "sent_at": 1765000005000000
    }
  ]
}
```

`status` 取值：`pending | sending | sent | failed | canceled`。`limit` 默认 20，最大 100。

### 6.2 `POST /v1/email/test`

要求 `enabled=true` 且 `verified=true`，向收件人发送一封测试邮件。

Request：`{}`

Response 200：

```json
{
  "sent": true
}
```

限流：同一 workspace 每分钟 1 次。未验证返回 `409 email_not_verified`。

## 7. 错误码补充

在 `docs/sync-server-v1.md` 现有错误码基础上新增：

```text
email_not_configured  400  收件人尚未配置
email_not_verified    409  收件人尚未验证
email_unavailable     503  服务端邮件服务未配置或不可用
stale_schedule        409  base_seq 落后于服务端最新同步序号
invalid_code          400  邮箱验证码错误
code_expired          410  邮箱验证码过期
already_verified      409  邮箱已经验证
too_many_reminders    400  单次提交的提醒数量超过上限
```

## 8. 服务端存储与实现要点

Go relay 追加迁移（邮件表在迁移版本 3 引入；`email_delivery` 的渠道列与唯一键在迁移版本 4 调整，见第 11 节）：

- `email_config`：`workspace_id`、`enabled`、`recipient`、`content_mode`、`verified_at`、验证码哈希、验证码过期时间、`updated_at`。
- `email_reminder`：`workspace_id`、`reminder_id`、`todo_id`、`fire_at`、`due_at`、`timezone`、`title`、`body`、`project`、`status`、`updated_at`，主键 `(workspace_id, reminder_id)`。
- `email_delivery`：`id`、`workspace_id`、`reminder_id`、`fire_at`、`recipient`、`status`、`attempts`、`last_error`、`next_attempt_at`、`sent_at`，唯一键 `(workspace_id, reminder_id, fire_at)`。

后台 worker 用 ticker 轮询到期任务并发送：

1. 在事务中将到期的 `pending` 任务抢占为 `sending`；
2. 调用 SMTP/邮件服务发送；
3. 成功标记 `sent` 并记录 `sent_at`；
4. 失败增加 `attempts`，按退避时间设置 `next_attempt_at`，超过最大次数标记 `failed`。

Cloudflare relay 后续可用 Cron Trigger + 邮件发送 API 实现同一套 HTTP 接口和语义。

## 9. 客户端流程

1. 启动应用或修改提醒/截止时间后，客户端计算未来 `fire_at`，并决定哪些 reminder 通过邮件通道发送。
2. 先完成一次同步（推送本地 ops 并拉取远端 ops），拿到最新 `server_seq`。
3. 调用 `PUT /v1/email/reminders`，带 `base_seq` 和当前全部待发送提醒。
4. 若返回 `409 stale_schedule`，先同步再重试一次。
5. 任务完成、删除或改期后重新提交计划，服务端自动取消旧任务。
6. 设置页修改收件人后走验证码流程，验证成功后重新提交计划。
7. 客户端本地通知仍由现有 `internal/reminders` 负责；邮件通道作为独立渠道由服务端发送，避免重复与依赖 App 运行。

## 10. 测试要点

- 配置读写、邮箱格式校验、收件人变更重置验证状态并取消旧计划。
- 验证码发送、过期、错误码、重发限流。
- 提醒计划全量替换、取消、改期、过去时间跳过、重复 `reminder_id` 拒绝。
- `base_seq` 落后返回 `stale_schedule`。
- 同一 `(workspace_id, reminder_id, fire_at)` 只发送一次。
- 发送失败重试、超过次数标记失败。
- `generic` 模式不保存/不发送标题正文；`full` 模式按配置发送。
- 未验证邮箱、未配置 SMTP 时的错误响应。
- 多设备并发提交同一计划不重复发送。

## 11. WxPusher 渠道（v1）

WxPusher 与邮件共用同一份提醒计划（`PUT /v1/email/reminders`）：服务端按当前启用的渠道为每条提醒分别创建投递记录（`email_delivery.channel` 为 `email` 或 `wxpusher`），每个渠道独立重试、独立记录状态，互不影响。

- 配置接口：`GET/PUT /v1/wxpusher/config`、`POST /v1/wxpusher/test`。
- `GET /v1/wxpusher/config` 返回 `enabled`、`spt_configured`、`spt_hint`（仅末 4 位）、`content_mode`、`server_ready`、`updated_at`，**不返回 SPT 明文**。
- `PUT /v1/wxpusher/config` 的 `spt` 非空时更新令牌，留空保持已有令牌；启用但没有任何 SPT 时返回 `400 wxpusher_not_configured`；`enabled` 时服务端通道未启用返回 `503 wxpusher_unavailable`。
- 修改 SPT 或关闭开关会取消该渠道的待发送投递；若提醒还有邮件渠道的待发送投递，则提醒仍保留在待发送列表。
- 内容模式同样为 `generic`（默认，不保存/不发送任务内容）和 `full`（标题/备注/项目明文）；每个渠道按自己的内容模式存储和发送，互不泄漏。
- 第一版使用 SPT 简单推送 `POST /api/send/message/simple-push`（`summary` + `content`，`contentType=1`）；发送器层预留标准 appToken 模式（`POST /api/send/message`，`appToken` + `uids`），当前不通过 workspace API 暴露。
- 错误码：`wxpusher_not_configured`（400）、`wxpusher_disabled`（409）、`wxpusher_unavailable`（503）；测试推送与邮件共用每分钟 1 次限流。
- 迁移版本 4：新增 `wxpusher_config` 表；`email_delivery` 增加 `channel` 列并把唯一键改为 `(workspace_id, reminder_id, fire_at, channel)`。
- 运维面板 `/admin` 展示 WxPusher 状态卡片，投递记录带渠道列；指标新增 `mallowen_relay_wxpusher_sent_total` / `mallowen_relay_wxpusher_failed_total`。
- Cloudflare relay 也已实现同一套 `/v1/email/*` 与 `/v1/wxpusher/*` 接口：邮件仅支持 Resend HTTP API（Workers 无 SMTP），由 `* * * * *` cron 每分钟处理到期投递（每次最多 10 条），其余语义与 Go relay 一致；详见 `docs/cloudflare-relay.md` 第 13 节。
