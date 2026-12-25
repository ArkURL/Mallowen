# 本地 CLI、Skill 与 Agent（MCP）接入

`mallowen-cli` 是一个本地命令行工具，直接读写 Mallowen 的 SQLite 数据与 op log，适合脚本和本地 AI Agent 使用。所有写操作都会正常记录同步 op；桌面 App 运行时会通过 SQLite `PRAGMA data_version` 发现外部写入，自动刷新视图并触发同步。

## 构建与安装

CLI 与 GUI 应用分开分发，不打包在 App bundle 内。

```sh
go build -o ~/.local/bin/mallowen-cli ./cmd/mallowen-cli
```

也可以直接使用 Mallowen 设置 → Agent 页面里的「安装命令行工具」按钮：正式版会从 GitHub Release 下载独立的 CLI 资源文件到 `~/.local/bin/mallowen-cli`，开发版会从当前仓库构建。

发布时用脚本构建并上传对应架构的二进制（GitHub Release asset 名称：`mallowen-cli-darwin-arm64` / `mallowen-cli-darwin-amd64`）：

```sh
scripts/release-cli.sh                  # 构建到 dist/ 并生成 SHA256SUMS
scripts/release-cli.sh --upload v0.4.0  # 构建并上传到指定 Release
scripts/release-cli.sh --upload latest  # 上传到 latest Release
```

设置 → Agent 页面还提供 Skill 安装命令、发送给 Agent 的安装提示词、MCP 配置命令与常用 CLI 命令，均可一键复制。

## 数据目录

优先级：

1. `--data-dir <dir>`
2. 环境变量 `MALLOWEN_DATA_DIR`
3. 默认正式版目录：`~/Library/Application Support/Mallowen`
4. `--dev` 使用开发版目录：`~/Library/Application Support/Mallowen Dev`

`mallowen-cli doctor` 会显示实际使用的目录、数据库路径、各表数量、待同步 op 数以及是否配置了同步。

## 常用命令

```sh
mallowen-cli doctor
mallowen-cli --json projects list
mallowen-cli --json projects add "工作"

# 默认列出未完成任务
mallowen-cli --json todos list
mallowen-cli --json todos list --view today
mallowen-cli --json todos list --view upcoming
mallowen-cli --json todos list --view inbox
mallowen-cli --json todos list --view project --project "工作"
mallowen-cli --json todos list --view completed
mallowen-cli --json todos list --priority high --tag 工作 --search 周报 --limit 20

mallowen-cli --json todos get <id>
mallowen-cli --json todos add "写周报" --project "工作" --due tomorrow --priority high --tags "工作,周报"
mallowen-cli --json todos add "子任务" --parent <parent-id>
mallowen-cli --json todos update <id> --title "新标题" --priority medium
mallowen-cli --json todos update <id> --clear-due
mallowen-cli --json todos done <id>
mallowen-cli --json todos undone <id>
mallowen-cli --json todos delete <id> --yes

mallowen-cli --json search "关键词"
mallowen-cli --json comments list <todo-id>
mallowen-cli --json comments add <todo-id> --body "Markdown 评论"
mallowen-cli --json comments add <todo-id> --body-file - < comment.md
mallowen-cli --json comments edit <comment-id> --body "更新后的评论"
mallowen-cli --json comments delete <comment-id> --yes
```

约定：

- `--view`：`open`（默认）、`today`、`upcoming`、`inbox`、`project`、`completed`、`all`
- `--priority`：`none`、`low`、`medium`、`high`
- `--due`：`YYYY-MM-DD`（按本地时间 08:00）、`YYYY-MM-DD HH:MM`、RFC3339、`today`、`tomorrow`、`yesterday`
- 任务/项目/评论 ID 支持唯一前缀；前缀不唯一会报错
- 完成父任务会级联完成未完成子任务；取消完成会恢复同批完成的子任务
- 删除任务和评论必须显式带 `--yes`
- 默认不联网；同步由桌面 App 负责，CLI 写入的 op 会留在本地等待 App 同步

## MCP（本地 Agent 接入）

`mallowen-cli mcp` 在 stdio 上提供 MCP（JSON-RPC 2.0，newline-delimited JSON）：

```sh
mallowen-cli mcp
```

支持的工具：

- `list_todos`
- `get_todo`
- `add_todo`
- `update_todo`
- `complete_todo`
- `reopen_todo`
- `list_projects`
- `add_comment`
- `search_todos`

`mallowen-cli mcp-config` 会输出通用 MCP 客户端配置片段（`mcpServers.mallowen`），包含当前可执行文件路径和 `--dev`/`--data-dir` 参数：

```json
{
  "mcpServers": {
    "mallowen": {
      "command": "/path/to/mallowen-cli",
      "args": ["mcp"]
    }
  }
}
```

把对应配置合并到 CodeBuddy、Claude Desktop/Code 等支持 MCP 的客户端即可。

## Skill

仓库内 Skill 位于 `skills/mallowen/SKILL.md`，并已嵌入 CLI：

```sh
mallowen-cli skill print
mallowen-cli skill targets                    # 查看已知 Agent 工具及目录检测结果
mallowen-cli skill install                    # 安装到所有已检测到的 Agent 工具
mallowen-cli skill install --target claude    # 只安装到指定工具（可逗号分隔多个）
mallowen-cli skill install --target all       # 安装到全部已知工具
mallowen-cli skill install --dir ~/.codebuddy/skills
```

已知目标：`codebuddy`、`claude`、`codex`、`cursor`、`agents`。设置 → Agent 页面的 Skill 卡片也提供「安装到」下拉选择，选择后会更新可复制命令。

安装后会在目标目录创建 `mallowen/SKILL.md`，指导本地 Agent 优先使用 MCP 工具或 `mallowen-cli --json`，并约束删除等危险操作先征得用户确认。

## 测试

```sh
go test ./internal/agentapi ./cmd/mallowen-cli ./internal/store/sqlite
```
