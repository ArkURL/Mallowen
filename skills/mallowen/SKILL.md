---
name: mallowen
description: 管理本地 Mallowen 待办事项、项目、标签、优先级和评论时使用。当用户要求记录任务、查看今天/收件箱/项目待办、整理优先级、标记完成、搜索任务或给任务写评论时，使用 mallowen-cli（或可用的 Mallowen MCP 工具）操作本机 Mallowen 数据。
---

# Mallowen 本地任务管理

Mallowen 是本地优先的 macOS Todo 应用。通过 `mallowen-cli` 或 MCP 工具读写同一份本地 SQLite 数据；所有写入都会记录 op，并可由桌面 App 同步。

## 工具选择

- 如果当前 Agent 已配置 Mallowen MCP 工具（`list_todos`、`get_todo`、`add_todo`、`update_todo`、`complete_todo`、`reopen_todo`、`list_projects`、`add_comment`、`search_todos`），优先使用 MCP。
- 否则使用 `mallowen-cli`，并在需要解析结果时加 `--json`（建议放在子命令前或后都可以，例如 `mallowen-cli --json todos list`）。
- 默认操作正式版数据目录；需要操作开发版时加 `--dev`，或显式 `--data-dir <dir>`。

## 常用命令

```sh
mallowen-cli --json doctor
mallowen-cli --json projects list
mallowen-cli --json todos list                         # 默认列出未完成任务
mallowen-cli --json todos list --view today
mallowen-cli --json todos list --view inbox
mallowen-cli --json todos list --project 产品发布
mallowen-cli --json todos list --priority high
mallowen-cli --json todos get <todo-id>
mallowen-cli --json todos add "写周报" --project 工作 --due tomorrow --priority high --tags "工作,周报"
mallowen-cli --json todos update <todo-id> --priority medium --due 2026-12-31
mallowen-cli --json todos done <todo-id>
mallowen-cli --json todos undone <todo-id>
mallowen-cli --json todos delete <todo-id> --yes
mallowen-cli --json search "关键词"
mallowen-cli --json comments list <todo-id>
mallowen-cli --json comments add <todo-id> --body "Markdown 评论内容"
```

## 约定

- 视图 `--view`：`open`（默认）、`today`、`upcoming`、`inbox`、`project`、`completed`、`all`。
- 优先级 `--priority`：`none`、`low`、`medium`、`high`。
- 日期 `--due`：`YYYY-MM-DD`（按当天 08:00 本地时间）、`YYYY-MM-DD HH:MM`、RFC3339、`today`、`tomorrow`、`yesterday`；清除日期用 `--clear-due`。
- ID 支持唯一前缀；不确定时先 `todos get` 或 `todos list` 获取完整 ID。
- 完成任务会级联完成未完成子任务；取消完成会恢复同批完成的子任务。
- 评论正文支持 Markdown；多行正文可用 `--body-file -` 从标准输入传入。

## 工作流示例

- **快速记录**：用户说“记一下明天下午三点给张三回电话” → `todos add ... --due "YYYY-MM-DD 15:00"`。
- **每日回顾**：先 `todos list --view today --json`，再按优先级/截止时间整理，必要时 `todos update` 调整。
- **收件箱整理**：`todos list --view inbox --json`，把任务移动到对应项目：`todos update <id> --project <项目>`。
- **任务上下文**：`todos get <id> --json` 查看评论和子任务后再修改或补充评论。

## 安全规则

- **不要直接读写 SQLite 数据库文件**，只通过 `mallowen-cli` / MCP。
- **删除任务或评论前必须征得用户明确同意**；`todos delete` 只在用户确认后执行，并带 `--yes`。
- 不要打印、修改或传输同步 token、密钥或 keychain 内容。
- 不要尝试在 CLI 中触发同步；同步由桌面 App 负责。
- 修改前先读取确认目标 ID，避免误改同名任务。
