# 交接文档（给接手的 agent）

> 更新于 2026-12-25。
>
> 2026-12-25 移植 Cloudflare relay 提醒功能：新增迁移 `cloudflare-relay/migrations/0002_reminders.sql`（`email_config`/`wxpusher_config`/`email_reminder`/`email_delivery` 含渠道唯一键），`src/reminders.ts`（共享配置/计划/投递/Resend 配置/SPT 校验）、`src/email.ts`（`/v1/email/*` + Resend HTTP 发送 + 验证码/限流）、`src/wxpusher.ts`（`/v1/wxpusher/*` + SPT simple-push）、`src/reminder_worker.ts`（到期投递、5 次退避、永久错误立即失败、每轮最多 10 条）；`index.ts` 路由与 cron 分支（`* * * * *` 投递、`17 * * * *` 维护/备份+投递），`scheduled.ts` 清理 90 天前投递并把提醒表加入备份导出，`metrics.ts` 增加邮件/WxPusher 指标，`errors.ts` 支持 `details`（`stale_schedule.latest_seq`）。测试 `tests/reminders.test.ts`（76 个 Vitest 用例全绿），`local-integration.sh` 通过。同时修复 Go relay 在未配置邮件发送器、仅启用 WxPusher 时 worker 不启动/计划返回 503 的问题（`RunEmailWorker`/`ProcessEmailQueue`/`emailReminders` 改为任一渠道可用即可）。
>
> 2026-12-25 收尾：补充 `cloudflare-relay/README.md` 部署与初始化指南（更新 `docs/cloudflare-relay.md` 状态）；清理未使用的 i18n key `settings.agent_cli_group`、`settings.agent_cli_installed`。
>
> 2026-12-25 新增 WxPusher 提醒渠道：协议 `protocol/wxpusher.go`（`WxPusherConfig`/`WxPusherConfigUpdate`/`WxPusherTestResult`，SPT 只写不回显），`EmailDelivery` 增加 `channel`；relay 迁移 v4（`wxpusher_config` + `email_delivery` 重建为按渠道唯一），`internal/relay/wxpusher.go`（SPT simple-push + 预留 appToken 标准模式，`SendError` 分类）、`wxpusher_api.go`（`GET/PUT /v1/wxpusher/config`、`POST /v1/wxpusher/test`），提醒计划按启用渠道分别生成投递记录并独立重试，指标新增 WxPusher 成功/失败；`/admin` 增加 WxPusher 状态卡片与投递渠道列；`cmd/mallowen-sync` 新增 `-wxpusher`（默认 true）、`-wxpusher-base-url`；客户端 `internal/syncer/wxpusher.go`、`internal/app/email.go`（同步时同时读取邮件与 WxPusher 配置，任一渠道启用即提交计划，内容模式取两者并集）和设置 → 通知 → WxPusher 页面（`cmd/mallowen/wxpusher_settings.go`，SPT 密码输入、启用开关、内容模式、测试推送）。测试 `internal/relay/wxpusher_test.go`、`cmd/mallowen/wxpusher_settings_test.go`、`protocol/wxpusher_test.go`；文档 `docs/sync-server.md`、`docs/email-reminders-v1.md`、`docker-compose.yml` 已更新。
>
> 2026-12-25 服务端邮件发送器扩展：新增 `internal/relay/resend.go`（Resend HTTP API `POST /emails`，`SendError` 区分可重试/永久错误，提醒投递用 delivery ID 作为 `Idempotency-Key`；永久错误在 `ProcessEmailQueue` 中立即失败不重试）；`cmd/mallowen-sync` 新增 `-email-provider`（`auto`/`smtp`/`resend`）、`-email-resend-key`（`MALLOWEN_RESEND_API_KEY`，回退 `RESEND_API_KEY`）、`-email-resend-base-url`；`auto` 在设置了 key 且 SMTP host 为空或为 `smtp.resend.com` 时选用 Resend。测试 `internal/relay/resend_test.go`、`cmd/mallowen-sync/main_test.go`；文档 `docs/sync-server.md`、`docs/email-reminders-v1.md`、`docker-compose.yml` 已更新。另新增 `scripts/release-cli.sh`（构建 `mallowen-cli-<os>-<arch>`、生成 `mallowen-cli-SHA256SUMS`、`--upload <tag|latest>` 上传到 GitHub Release）。
>
> 2026-12-24 新增轻量运维面板 `/admin`：`internal/relay/admin.go` + 内嵌 `internal/relay/admin.html`（无前端构建、无外部资源），通过 `-admin-token`/`MALLOWEN_ADMIN_TOKEN` 启用（空则 404 关闭）；POST `/admin/login` 换取 HttpOnly/SameSite=Strict 会话 cookie（内存 12h），登录按 IP 限流，所有写操作需 `X-Admin-CSRF`，严格 CSP；展示服务状态/指标、同步与存储统计、备份状态、邮件提醒状态、最近邮件投递记录、设备列表，支持立即备份、发送测试邮件、撤销设备。`Server.SetBackupConfig`/`RunBackupLoop`/`BackupNow`/`TriggerBackup`（`internal/relay/backup_server.go`）记录最近备份状态，`cmd/mallowen-sync` 改用服务端备份循环。不展示任务正文、附件内容、设备 token、SMTP 密码或管理员 token。测试 `internal/relay/admin_test.go`。
>
> 2026-12-24 新增邮件提醒（按 `docs/email-reminders-v1.md` 实现）：Go relay 追加迁移 v3（`email_config`/`email_reminder`/`email_delivery`），`internal/relay/email_store.go` 保存配置/验证/全量计划替换/投递队列，`internal/relay/email.go` 提供 `/v1/email/config`、`/verify`、`/verify/confirm`、`/reminders`、`/deliveries`、`/test` 与后台 worker（15s 轮询、每批 50、失败指数退避最多 5 次、启动重置 sending），`internal/relay/smtp.go` 仅用标准库实现 STARTTLS/TLS/无 TLS SMTP 发送（`MALLOWEN_EMAIL_SMTP_*`/`MALLOWEN_EMAIL_FROM` 或对应 `-email-*` 参数）。默认 `generic` 不存任务内容，`full` 需显式开启；邮箱验证码 10 分钟有效、哈希存储、发送限流；`PUT /v1/email/reminders` 带 `base_seq` 防旧数据覆盖，全量替换并取消未出现的待发送任务。客户端 `internal/syncer/email.go`、`internal/app/email.go`（构建未来提醒、同步后推送计划）、`cmd/mallowen/email_settings.go`（通知设置页邮件配置、验证码、内容模式、测试邮件、待发送数量），`finishSync` 成功后自动 `syncEmailReminders`。测试 `internal/relay/email_test.go`、`internal/relay/smtp_test.go`、`internal/app/email_test.go`、`cmd/mallowen/email_settings_test.go`。
>
> 2026-12-24 修复/优化：1) 评论输入框内 Cmd+Backspace 不再触发删除 todo——`bindShortcuts` 在 `c.FocusTakesText()` 时不注册 `delete` 窗口快捷键，让富文本编辑器按默认行为删除行内文本；2) 分组看板保持大纲父子关系——`tagGroups` 按树前序排列组内 todo，`boardVisibleIDs` 遵循 `outline.Open` 折叠状态，`rowBody` 在 `boardMode` 下同样走 `outlineRow`（显示箭头、按组内相对深度缩进，`todoDepthIn`）；看板列宽固定 250，缩进用 `boardIndentStep=14` 并封顶 `boardMaxIndentDepth=5`，避免深层子任务被挤出列外无法显示/点击；3) 评论区（新评论与编辑评论）按 Esc 取消/退出后调用 `focusSelectedTodoRow`，把焦点移回当前选中的 todo 行（行外层 `.Focusable().TabStop(false).FocusRing(false)`，行点击事件移到内部 content 上以免抢占键盘 Space/Enter）。测试 `cmd/mallowen/comment_input_test.go`、`cmd/mallowen/board_tree_test.go`。最近已提交 `71ac132`（同步设置 UX、中英双语 `docs/sync-guide.md`、应用内图标、设置窗口 1040 与配色卡片一行、提醒 `todoByID` 修复、错误本地化）。
>
> 当前未提交进度：Cloudflare relay 已完成并通过全部验证——设计文档 `docs/cloudflare-relay.md`、`cloudflare-relay/` 实现与 `tests/`（10 个测试文件、66 个 Vitest 用例，`@cloudflare/vitest-plugin`）、`internal/app/cloudflare_integration_test.go`（环境变量门控的 Go 集成测试）和 `cloudflare-relay/scripts/local-integration.sh`（`wrangler dev` 一键联调，覆盖配对/E2EE/附件/快照/410 恢复/密钥轮换/撤销/并发幂等）。`npm run typecheck`、`npm test` 与本地联调均通过；`wrangler` 已升级到 `^4.175.0`，`compatibility_date` 为 `2026-12-01`（workerd `1.20261210.1`）。**剩余**：补部署 README、提交未提交的文档与实现。`README.md`、`README.en.md`、`docs/sync-guide.md` 已加入 Cloudflare relay 文档链接（未提交）。
>
> 2026-12-21 已修复用户反馈的三个 UI 问题（未提交，见 `cmd/mallowen/ui_fixes_test.go`）：1) 评论区去掉「还没有评论」等多余文案，空态改用空箱子（Inbox）图标，移除 `status.todo_added`/`status.comment_added`/`status.image_added` 状态与详情面板底部状态行；2) 快速添加栏补 `Cmd+Enter` 提交（不再完成选中 todo），标题输入改为可换行的 `TextAreaBase` 且 Enter/Cmd+Enter 保存不完成 todo；3) 详情标题非编辑态最多两行加省略号（悬停显示完整标题，点击进入编辑态换行显示），列表行标题最多两行加省略号。
>
> 2026-12-21 新增功能（未提交）：1) 项目归档——`App.ArchiveProject`/`UnarchiveProject`/`ArchivedProjects`、`Store.SetProjectArchived`（记录 `archived_at` op 可同步），归档后从左侧面板/管理列表隐藏且任务从 Today/Upcoming/Completed/搜索中隐藏，但可显式打开查看；入口：侧栏项目右键「归档项目」、管理窗口项目行归档按钮，已归档列表只在管理窗口「已归档」标签（显示已归档数量，可打开/恢复；侧栏不显示归档入口）；归档有音效（`completeSoundPath`）和行淡出动效（`archiveDuration`，`archivingProject`/`archivingAt`），恢复播放 `soundUndo`。2) 搜索弹窗（⌘K）底部右侧增加「本项目 / 全局」分段切换（默认全局，Tab 切换）；全局搜索排除已归档项目任务，本项目范围搜索当前 `SelectedProject` 的任务。测试见 `internal/app/archive_test.go`、`cmd/mallowen/archive_test.go`。
>
> 2026-12-21 调整：Today 视图新建任务的默认截止时间改为当前时间 +1 小时（`defaultTodayDue`，若跨过当天则封顶到 23:59:59），避免刚创建就逾期；Upcoming 仍默认明天 08:00；详情页「添加日期」默认同样用 +1 小时。
>
> 2026-12-21 新增：评论置顶（`Comment.PinnedAt`、store 迁移 v3 给 `comment` 加 `pinned_at`、`Store.SetCommentPinned`/`App.SetCommentPinned`，`pinned_at` 作为 comment op 同步/快照/备份；`ListComments` 置顶优先按 pinned_at 倒序，再按 created_at；UI 评论卡片新增置顶/取消置顶按钮与右键菜单、置顶标识/高亮边框，置顶后滚动到顶部；测试 `internal/app/comment_pin_test.go`、`internal/store/sqlite/comment_pin_test.go`、`cmd/mallowen/comment_pin_test.go`）。
>
> 2026-12-22 新增：置顶评论拖拽排序与动效——置顶评论卡片头部新增拖拽手柄（`comment_drag.go`，`commentDrag` + `ui.Drag`/`DragOver`/`Drop` + `dropLine`），拖拽调整置顶评论顺序，`Store.ReorderPinnedComments`/`App.ReorderPinnedComments` 通过重写 `pinned_at`（大者在前）保持同步与快照兼容；置顶/取消置顶与拖拽排序后卡片按新旧位置滑动（`commentSlide`，`commentMoveDuration` 220ms）并给刚置顶的卡片强调色闪动（`animateCommentOrder`/`commentSlideAt`）；测试覆盖 `TestReorderPinnedCommentsAndSync`、`TestReorderPinnedComments`、`TestPinnedCommentDragReorder`、`TestCommentSlideProgress`。
>
> 2026-12-22 优化完成音效延迟：`playSound` 改为优先播放预解码到内存的 mygo `audio.Sound`（`sound.go` 新增 AIFF PCM 解码 `decodeAIFF` 与路径缓存，启动时 `preloadAppSounds` 后台预加载全部预设音效和撤销音效，设置里打开声音时也会预加载），不再每次完成都启动 `afplay` 子进程；解码失败才回退 `afplay`/Shell.Beep。测试 `TestDecodeAIFF`（含真实系统音效解码）。
>
> 2026-12-22 新增：空格键切换当前选中/聚焦 todo 的展开与折叠（`bindShortcuts` 注册 `c.OnWindowShortcut(0, ui.KeySpace, u.toggleSelectedExpanded)`，仅项目/收件箱大纲视图生效，复用 `toggleOutlineOpen`，文本输入框聚焦时空格仍正常输入）。测试 `TestSpaceTogglesSelectedTodoExpanded`、`TestSpaceInTextInputDoesNotToggleOutline`。
>
> 2026-12-22 新增：Enter 完成当前选中/聚焦 todo（`completeSelectedTodo`，已完成的 todo 不处理）；单键 Space/Enter 快捷键仅在 `!c.FocusTakesText()` 时注册，避免抢占输入框/富文本编辑器/搜索框的 Space 与 Enter。测试 `TestEnterCompletesSelectedTodo`。
>
> 2026-12-22 新增：从 todo 标题识别日期时间并填充截止日期——`cmd/mallowen/title_date.go`（`parseTitleDue` 支持中文/英文常见表达：`12月28日`、`12月28日 下午3点`、`明天上午9点`、`下周一`、`12/28`、`Dec 28 3pm`、`tomorrow 9:30` 等；只给日期默认当天 23:59:59，只给时间默认今天、已过则明天）。快捷添加、子任务和标题编辑（仅当标题中的日期变化或原先无日期时）会写入 due；设置新增 `ParseTitleDates`（`parse_title_dates`，默认开启）和「行为 → 任务 → 从标题识别日期」开关。测试 `TestParseTitleDue`、`TestQuickAddParsesTitleDate`、`TestQuickAddTitleDateRespectsSetting`、`TestTitleEditParsesDate`、`TestSettingsShowsParseTitleDates`。
>
> 2026-12-22 修复：右键 todo 菜单点「删除任务」或 Cmd+Backspace 无反应——原因是先设置 `confirmDelete=true` 再切换选中 todo，下一帧 `syncDrafts` 因 `draftFor` 不匹配把 `confirmDelete` 重置为 false。新增 `requestDeleteTodo(id)` 统一处理（先选中 todo 并 `syncDrafts`，再显示确认卡片；关闭确认时直接删除），行右键菜单、详情更多菜单、删除快捷键和滑动删除都改用它。测试 `TestRowMenuDeleteShowsConfirmation`、`TestDeleteShortcutShowsConfirmation`。
>
> 2026-12-22 调整：删除确认从详情页内联卡片改为窗口居中的模态确认对话框（`deleteConfirmDialog` 使用 mygo `ui.AlertDialogWith`，取消按钮默认聚焦，删除为 destructive 按钮；在 `content` 中以 `defer` 绘制，Esc/取消关闭，确认后删除当前选中 todo）。
>
> 2026-12-22 新增：删除 todo 的动效与擦除音效——`startDeleteTodo` 播放 `eraseCue`（`sound.go` 用 mygo `audio.NewSound` 合成约 420ms 的柔和纸张褶皱/擦拭噪声，低通从 2.2kHz 扫到 500Hz 并叠加随机碎屑颗粒，参考 macOS 清空废纸篓音效，遵循声音开关）并让行在 `deleteDuration` 200ms 内淡出、右滑、微缩（`deletingID`/`deletingAt`/`deleteProgress`），动画结束后再 `commitDelete` 真正删除；无窗口测试直接删除。确认弹窗、无确认删除、快捷键和滑动删除都走此流程。测试 `TestEraseCue`。
>
> 2026-12-22 修复/优化：Cmd+N 改为弹出居中快速添加弹窗（`quickAddDialog`，类似 ⌘K 搜索弹窗，仅一行输入框，placeholder 显示目标项目，Enter 调 `addTodoTitle` 在当前项目新增 todo 并关闭，Esc/点击遮罩关闭；`quickAdd` 状态与 `quickAddProject`），不再聚焦顶部快捷添加输入框；`addRootTodo` 与弹窗共用 `addTodoTitle`（含视图默认 due 和标题日期解析）。测试 `TestCmdNOpensQuickAddDialogAndAddsToProject`、`TestCmdNQuickAddDialogEscapeCloses`、`TestCmdNQuickAddDialogParsesTitleDate`。
>
> 2026-12-22 新增：方向键聚焦/切换 todo——`visibleTodoIDs` 按当前视图返回可见顺序（Today/Search 平铺、Upcoming 按天、Completed 按筛选、项目/收件箱按大纲展开状态或标签看板、看板按分组），`moveTodoFocus` 在无选中时 Down 聚焦第一个、Up 聚焦最后一个，之后上下移动并夹在首尾；`focusTodo` 选中并滚动到该行；单键快捷键同样受 `!c.FocusTakesText()` 保护，输入框内方向键不切换 todo。测试 `TestArrowKeysFocusTodos`、`TestArrowKeysSkipFoldedOutlineChildren`、`TestArrowKeysInTextInputDoNotMoveTodoFocus`。
>
> 2026-12-22 修复：右侧栏展开/折叠时切换图标跳到侧栏左缘再滑回右侧——onevra `shells/sidebar` 在收起时立即把 `toggleInRight` 置为 false，按钮切到主 header（其右边界随侧栏收缩）导致跳动。已把该包 fork 到 `internal/ui/sidebar`（含本地 `l10n` 子包，`cmd/mallowen/main_desktop.go` 改用本地包），收起/展开动画期间让 `toggleInRight` 保持为 true 并给 `right-header` 至少保留 `rightInset+toggleSize` 宽度，使按钮始终锚定窗口右缘；新增回归测试 `internal/ui/sidebar/shell_right_toggle_test.go`。

>
> 2026-12-23 接入 mygo 原生更新插件：`mygo.json` 增加 `updates`（`publicKey` + `github: ArkURL/Mallowen`，密钥用 `go tool mygo keygen` 生成，私钥在 `~/Library/Application Support/mygo/update-keys/mygo-update.key`，未进仓库）；`cmd/mallowen/update.go` 封装 `installUpdater`（`mygo.Use(native.New(updater.Options{}))`）、`checkForUpdates`、`automaticChecks`/`setAutomaticChecks`、`availableUpdateVersion`、`onUpdaterChange` 和 `appVersion`；`main_desktop.go` 在注册 `WhenReady` 之后、`App.Run` 之前调用 `installUpdater()`，并监听更新状态刷新设置窗口；设置 → 关于页「检查更新」按钮调用 `updater.CheckForUpdates()`，新增「自动检查更新」开关和「发现新版本」提示，版本标签改用 `mygo.App.Version()`；测试 `cmd/mallowen/update_test.go`。发布时设置 `MYGO_UPDATER_PRIVATE_KEY` 并执行 `go tool mygo build -platform darwin/arm64 -upload`（当前仍为 ad hoc 签名，公开分发需后续配置 Developer ID 和公证）。
>
> 2026-12-23 更新流程调整：自动检查不再由插件后台弹窗/自动下载——`installUpdater` 用 `native.New(updater.Options{DisableAutomaticChecks: true})` 并在启动时 `updater.SetAutomaticChecks(false)`；应用自己按设置 `Settings.AutoCheckUpdates`（默认开启，`settings.auto_check_updates`）每 7 天用 `mygo.Updater.Check` 只查 manifest（上次检查时间存 `Settings.LastUpdateCheck`，启动时未到期则只等待剩余时间），发现新版本只记录 `uiApp.updateVersion`，通过本地 sidebar 新增的 `LeftLeading` 选项把下载图标放在左侧栏折叠按钮右侧（`app.update_available` 提示，折叠/动画时也保持显示），不下载不安装；点击图标或设置页「检查」按钮才调用 `updater.CheckForUpdates()` 打开 mygo 原生更新窗口，由用户确认「Install Update」后再下载/安装/重启。插件 `OnChange` 同步 `AvailableVersion` 到图标。测试 `cmd/mallowen/update_test.go` 覆盖图标出现/点击、只检查不下载、自动检查开关与插件状态同步。
>
> 2026-12-23 修复：收起左侧栏时背景从主题色突变成淡蓝色——本地 fork 的 `internal/ui/sidebar` 在收起时对侧栏内容列调用 `Disabled(!s.leftOpen)`，mygo 默认会把 disabled 子树降到 50% 透明度，透明窗口的 vibrancy 材质透出来；给左右侧栏内容列加 `.DimDisabled(false)`（仍禁用交互、不再变淡），并新增 `internal/ui/sidebar/shell_sidebar_color_test.go` 回归测试。
>
> 2026-12-23 设置 → 关于页「反馈问题」按钮接入 `feedbackIssueURL`（`https://github.com/ArkURL/Mallowen/issues/new`），点击用 `c.OpenURL` 打开 GitHub 新建 Issue 页；按钮文案改为「提交 Issue / File an issue」，并补充描述文案，测试 `TestSettingsAboutFeedbackOpensIssue`。
>
> 2026-12-23 修复/功能：
> - 完成父 todo 时 `App.SetDone` 递归级联完成所有未完成后代（同一 `completed_at`），取消完成时只恢复与父级同批完成的子项；避免父项隐藏后子项被 `Roots()` 当成顶层并按 due/rank 重排。测试 `TestCompletingParentCompletesDescendants`、`TestRestoringParentKeepsEarlierDoneChild`。
> - 评论图片预览：`cmd/mallowen/comment_markdown.go` 的 `commentMarkdownView` 按顶层块拆分，纯图片段落由 `commentImageRow` 渲染成可点击图片，点击打开 `imagePreviewDialog`（`ui.Overlay` + `Modal`，遮罩/关闭按钮/Esc 关闭）；打开时遮罩淡入、图片从 0.92 放大并上浮淡入（spring 320ms Bounce 0.18，轻微回弹），关闭时反向缩放淡出（180ms EaseInOut）动画结束后才卸载，`previewImage` 随选中项切换清空。测试 `TestCommentImagePreviewOpensAndCloses`（覆盖关闭退出动画）。（未用 `markdown.Options.Block`：设置后会导致下一条编辑评论的编辑器 AutoFocus 失效。）
> - 修复预览关闭后评论区无法滚动：关闭动画 `Settled` 时清空 `previewImage` 后补一次 `c.Invalidate()`，否则透明遮罩仍留在上一帧的 hit 树里吞掉滚轮/点击；测试改为 `Advance` 后不再手动 `Frame`。
> - 主内容区底部增加 16 DIP padding（`content` 列 `Padding(top, 24, 16, 24)`），避免任务较多时最后一条 todo 贴住窗口底边。
> - 评论 Markdown 渲染：richtext 编辑器会把输入的 Markdown 标点转义保存（`**bold**` → `\*\*bold\*\*`），`commentMarkdown`/`unescapeMarkdown` 在 `submitComment` 和 `saveCommentEdit` 保存前还原（跳过 code span/code block），评论输入框提示补充「支持 Markdown」。测试 `TestCommentTypedMarkdownRenders`。
> 2026-12-23 滚动条遮挡优化：主内容区各 todo 滚动容器（已完成列表、Upcoming 滚动区、平铺 List、项目/收件箱 Outline、看板列内 Scroll）增加右侧 12 DIP padding，为 mygo 覆盖式滚动条（约 9 DIP）留出独立槽位，避免滚动条压在 todo 行背景/卡片上；与详情评论区的 `Padding(0, 12, 0, 0)` 保持一致。
> 2026-12-23 新增 todo 优先级：`App.SetPriority`（0 无 / 1 低 / 2 中 / 3 高，校验范围并写 `priority` op）；`App.AddTodo` 套用 `Settings.DefaultPriority`（默认 0），设置 → 行为页新增「默认优先级」下拉；`cmd/mallowen/priority.go` 提供 `priorityChip`（列表行 meta 徽章，高=危险色/中=警告色/低=次要色）、详情面板 `prioritySelect` 下拉、行右键与详情「更多」的 `prioritySubmenu`；冲突提示中 priority 显示本地化名称。测试 `internal/app/priority_test.go`、`cmd/mallowen/priority_test.go`，并更新菜单测试期望。
>
> 2026-12-24 本地 Agent / CLI / Skill 接入：新增 `cmd/mallowen-cli`（子命令 `doctor`、`projects`、`todos`、`comments`、`search`、`mcp`、`mcp-config`、`skill`；支持 `--data-dir`/`--dev`/`--json`）与 `internal/agentapi`（复用 `sqlite.Store` + `app.App`，读写同一份 DB 与 op log；`ServeMCP` 提供 stdio JSON-RPC 2.0 MCP server，工具 `list_todos`/`get_todo`/`add_todo`/`update_todo`/`complete_todo`/`reopen_todo`/`list_projects`/`add_comment`/`search_todos`）；`skills/mallowen/SKILL.md` 通过 `skills` 包嵌入，`mallowen-cli skill install` 安装到 agent skills 目录。桌面端 `Store.DataVersion`（`PRAGMA data_version`）+ `uiApp.watchExternalChanges` 检测 CLI 等外部进程写入后自动 `Reload` 并 `scheduleSync`。文档 `docs/agent-cli.md`，测试 `internal/agentapi/*_test.go`、`cmd/mallowen-cli/main_test.go`、`internal/store/sqlite/dataversion_test.go`、`cmd/mallowen/external_change_test.go`。
>
> 2026-12-24 设置 → Agent 页面：`cmd/mallowen/agent_settings.go` 新增 `settingsAgent`（侧栏 `agent`，`Bot` 图标），展示 CLI 状态与「安装命令行工具」按钮、Skill 安装命令、发送给 Agent 的提示词、MCP 配置命令、常用命令与文档链接，命令块带复制按钮（`c.WriteClipboard` + `status.copied` toast）。CLI 不打包进 App：安装按钮在正式版下载 `https://github.com/ArkURL/Mallowen/releases/latest/download/mallowen-cli-<os>-<arch>` 到 `~/.local/bin/mallowen-cli`（`MALLOWEN_CLI_URL`/`MALLOWEN_CLI_SOURCE` 可覆盖），Dev 构建优先从当前仓库 `go build ./cmd/mallowen-cli`。测试 `cmd/mallowen/agent_settings_test.go`。页面使用自定义卡片 + 图标徽章 + 复制按钮；标题/说明与 Agent 提示词用 `markdown.View`（紧凑主题）渲染，命令块使用 Menlo 等宽字体。
## 1. 项目一句话

Mallowen 是一个本地优先的 macOS Todo 应用：Go 编写，界面用 mygo 原生绘制，UI 组件来自 onevra，数据存在本地 SQLite。写入通过字段级 op 记录，客户端之间通过自托管 relay 同步。

- 桌面端入口：`cmd/mallowen`（`mygo.json` 的 `main`）
- 同步服务端：`cmd/mallowen-sync` + `internal/relay`
- 客户端同步库：`internal/syncer` + `internal/app`
- 共享协议模块：`protocol/`（`github.com/arkurl/mallowen-protocol`，根 `go.mod` 用本地 `replace` 指向 `./protocol`，仅依赖标准库）
- 同步协议契约：`docs/sync-server-v1.md`（改动协议时同步更新它）
- 运维文档：`docs/sync-server.md`
- 同步设置与服务器部署指南（中英双语）：`docs/sync-guide.md`
- Cloudflare relay 设计文档：`docs/cloudflare-relay.md`
- Cloudflare relay 实现（Workers + D1 + R2，TypeScript）：`cloudflare-relay/`

## 2. 快速上手

环境是 macOS + Go 1.27.3。本机经常需要显式给模块缓存：

```sh
export GOMODCACHE="$HOME/go/pkg/mod"
```

（运行命令时确保 `HOME` 指向真实用户目录，避免依赖被重复下载到 agent/session 目录。）

常用命令：

```sh
go test ./... -count=1                      # 根模块全部测试（当前全绿）
(cd protocol && go test ./... -count=1)     # 共享协议模块测试（嵌套 module 不包含在 ./... 中）
go vet ./...
go build ./...                              # 全部包编译
go tool mygo dev                            # 启动开发版 App 并监听文件变化（预览界面用）
MALLOWEN_PREVIEW=1 go test ./cmd/mallowen -run TestPreview -count=1   # 渲染界面预览到 /tmp/mallowen-*.png
go tool mygo build -platform darwin/arm64 -skip-dmg   # 构建 App，产物在 dist/darwin-arm64/Mallowen.app
go build -o /tmp/mallowen-sync ./cmd/mallowen-sync    # 构建 relay
(cd cloudflare-relay && npm run typecheck)            # Cloudflare relay 类型检查
(cd cloudflare-relay && npm test)                     # Cloudflare relay Vitest（66 个用例）
cloudflare-relay/scripts/local-integration.sh         # wrangler dev + Go 客户端集成测试
```

推送（本机需要 gh 凭据）：

```sh
GIT_TERMINAL_PROMPT=0 \
  git -c credential.helper='!gh auth git-credential' push origin main
```

## 3. 代码地图

| 位置 | 作用 |
| --- | --- |
| cmd/mallowen/main_desktop.go | 主窗口、侧边栏、outline 行、日历视图 `upcomingBody`、拖拽（todo_drag.go）、状态字段 `uiApp` |
| internal/app/view.go | 视图定义 `ViewMode`（`Flat()` 控制是否平铺）、`visible` 过滤、`endOfDay`/`startOfDay`/`defaultDue`（默认到期 08:00） |
| cmd/mallowen/sync_settings.go | 同步设置页（状态卡、新手引导、手动表单、自动同步调度、重试、token 清理、侧边栏 `syncFooter`） |
| cmd/mallowen/pairing_settings.go | 配对界面与轮询（发起方 / 加入方、配对码有效期） |
| cmd/mallowen/device_settings.go | 已配对设备列表、刷新、撤销、平台名展示 `platformLabel` |
| cmd/mallowen/settings_view.go | 设置导航与通用布局（settingsHeader/Group/Row），打开同步页时调用 `prepareSyncSection`；默认窗口 1040×700，配色卡片等宽不换行 |
| cmd/mallowen/app_icon.go / resources/embed.go | 内嵌 `resources/icon.png` 并提供应用内图标（关于页/加载页/设置品牌区曾用，左上角品牌区已按要求移除） |
| cmd/mallowen/localized_errors.go | `errorText` 把常见应用层/同步错误映射到中英文文案 |
| cmd/mallowen/main_desktop.go | 主窗口、侧边栏、outline 行、日历视图 `upcomingBody`、拖拽（todo_drag.go）、状态字段 `uiApp` |
| internal/app/app.go | App 数据模型与 CRUD、`Reload`、`MergeInboxes`、`ReparentTodo`、`MoveTodoBeside` 等 |
| internal/app/sync.go | 客户端同步主循环 `SyncOnce` / `SyncExchange`、附件同步 `syncBlobs` |
| internal/app/snapshot.go | 同步快照的编解码、bootstrap、410 恢复、按需上传 |
| internal/app/import.go / backup.go / export.go | JSON 导入导出、App 内 zip 备份/恢复（与 relay 备份无关） |
| internal/store/sqlite/ | SQLite 存储（schema、CRUD、`ApplyRemoteOps`、op 日志） |
| protocol/ | 共享 wire 协议模块（`github.com/arkurl/mallowen-protocol`）：wire 类型与常量，仅依赖标准库；客户端与服务端共同依赖，便于后续独立 repo |
| internal/syncer/ | HTTP 客户端、SAS、domain↔wire 转换；带 Keyring 时在客户端边界加密/解密 op、blob、快照（wire 类型来自 `protocol`） |
| internal/e2ee/ | XChaCha20-Poly1305 数据加密、X25519 密钥信封、密钥环 `Keyring`（含轮换与旧密钥保留）、附件 keyed hash |
| cmd/mallowen/sync_keys.go | 钥匙串里的设备 X25519 密钥对（`device-key`）与工作区密钥环（`sync-key`）、`newSyncClient`、`refreshWorkspaceKey`、`rotateWorkspaceKey` |
| internal/relay/server.go | relay HTTP 路由与处理器（ops / blobs / snapshot / pairings / devices） |
| internal/relay/store.go | relay 存储（device / op / blob / blob_ref / snapshot / pairing） |
| internal/relay/pairing.go | 配对状态机、设备列表与撤销 |
| internal/relay/backup.go | 服务端备份归档、恢复、周期备份 `BackupLoop` |
| internal/relay/ratelimit.go | 内存 token bucket 限流 |
| internal/i18n/ | 中英文文案；新增文案两种语言都要加 |
| cmd/mallowen-sync/main.go | relay CLI 标志（`-backup`、`-restore`、`-backup-dir`、`-blob-quota` 等） |
| cloudflare-relay/ | Cloudflare relay 实现（已完成，待补部署 README/提交）：`src/index.ts` 路由、`src/ops.ts`、`snapshot.ts`、`blobs.ts`、`pairings.ts`、`devices.ts`、`key.ts`、`auth.ts`、`ratelimit.ts`、`scheduled.ts`、`metrics.ts`、`util.ts`、`protocol.ts`、`errors.ts`；`migrations/0001_init.sql`；`scripts/add-device.mjs`、`scripts/local-integration.sh`；`tests/`（Vitest）；`wrangler.toml` |
| docs/cloudflare-relay.md | Cloudflare relay 架构/API/D1 schema/R2 布局/部署与测试设计文档 |
| deploy/、Dockerfile、docker-compose.yml | 部署物 |
| docs/adr/ | 架构决策（0002 local-first sync，0004 pairing） |
| reference/ | 只读参考目录，被 gitignore 和 .dockerignore 排除，不要修改，也不要复制其中代码 |

## 4. 同步系统现状（最重要）

### 界面：日历（即将到来）视图与默认到期时间

- 视图模式在 `internal/app/view.go` 的 `ViewMode`；`Flat()` 返回 true 的视图（Today / Upcoming / Completed / Search）按平铺列表渲染，不显示大纲缩进和展开箭头，并显示项目标签。日历视图已纳入 `Flat()`，父子任务左对齐。
- `upcomingBody`（`cmd/mallowen/main_desktop.go`）顶部是 7 天日期条（明天起 7 天），每张日期卡有选中态、任务数量胶囊；下方每天一张圆角卡片，卡片内任务行铺满宽度、直角背景，由卡片圆角裁剪。
- 数据范围：`App.visible` 中 `ViewUpcoming` 只包含 `due > 今天结束 && due < 今天结束 + 7 天`；**今天到期和逾期任务不在日历视图**，归 Today 视图（`ViewToday` 包含 `due <= 今天结束`）。`upcomingDays()` 同样从明天开始生成 7 天。
- 日历视图内全天任务不显示日期 chip，有具体时间的任务只显示时间 chip；行内不再按层级缩进。
- 默认到期时间：未设置具体时间时默认取当天 **08:00**（`internal/app/view.go` 与 `cmd/mallowen/main_desktop.go` 的 `defaultDue`）。Today 快速添加取今天 08:00；Upcoming 快速添加未选中日期时取明天 08:00；选中日期时 `QuickDue = dayDue(day)`。旧数据里的 23:59:59 仍被 `allDayDue` 识别为全天，避免显示成 23:59；在详情里改日期时 `dueOnDate` 会把全天值归一到新日期 08:00，已有明确时间则保留。相关测试：`cmd/mallowen/upcoming_test.go`、`internal/app/app_test.go`（`TestQuickAddDefaultDueIsEightAM`）、`cmd/mallowen/date_test.go`（`TestDueOnDateDefaultsToEightAM`）。
- 任务提醒：详情页不再用日期+时间两个输入，而是固定提前量下拉（准时 / 提前 5 分钟 / 10 分钟 / 30 分钟 / 1 小时 / 1 天，`reminderLeadOptions`），下拉下方显示实际提醒时间（`app.reminder_at`）；设置页的默认提前量复用同一组选项。有到期时间时 `fire_at = due - lead`，改日期/时间会联动重算；没有到期时间时固定为当前时间一小时后；算出的时间已过也回退到当前时间一小时后（`reminderFireAt`）。行内提醒 chip 始终显示具体时间（`reminderLabel`），不按全天隐藏。`todoByID` 会在 `AllTodos` 中查找任务，避免任务移出当前视图后重算提醒时误判为无日期。相关测试：`cmd/mallowen/date_test.go`、`cmd/mallowen/reminder_test.go`。

### 界面：同步设置与配对

- 同步设置页顶部标题下方有文档链接（`settings.sync_guide_link` → `syncGuideURL`，打开 `docs/sync-guide.md` 的 GitHub 地址）。
- 未配置同步时显示三步「开始同步」引导（部署服务器 → 第一台设备手动连接 → 其他设备用配对码加入）；点击「手动连接」或「用配对码加入」后隐藏引导，聚焦对应表单。
- 同步状态卡：状态/说明/待推送/错误/通知在上，操作按钮独立一行；主操作（立即同步、用配对码加入、保存并连接、确认配对）用 `ui.PrimaryButton`。未配置时的校验错误也会在状态卡中显示。
- 配对面板显示 8 位配对码、二维码、有效期（`settings.pairing_expires`）、等待/确认状态；6 位安全校验码需两台设备核对后由发起方确认。
- 已配对设备列表显示友好平台名（`platformLabel`：darwin/macos→macOS 等）；撤销其他设备会轮换工作区密钥。
- 未配置同步时侧边栏底部 `syncFooter` 隐藏；配置后显示状态与待推送数，点击打开同步设置。
- 设置窗口默认 `1040×700`（最小 760）；配色主题 5 张卡片等宽 `Grow(1)`、不 Wrap，在 1040/980/760 宽度下保持一行（`TestPaletteCardsStayOnOneRow`）。
- 同步使用与服务器部署的完整中英双语指引在 `docs/sync-guide.md`。

### 客户端流程

`App.SyncExchange(ctx, client)`（`internal/app/sync.go:42`）是核心，不碰 UI 可见状态，可放后台线程：

1. `bootstrapSnapshot`：若 cursor == 0 且本地只有自动创建的 Inbox、没有任何 todo，尝试 GET 快照，成功后 `ReplaceAll` 并把 cursor 设为快照 seq（不重新记录 creation op）。
2. push 待发送 op（每批 200，`PendingOps` → `PushOps` → `MarkOpPushed`）。
3. pull 循环（since=cursor，limit=500）：
   - 收到 `410 snapshot_required`：先确认本地待发送的 op 已推上去，再 `adoptSnapshot`（下载、替换行、cursor=seq），然后从新 cursor 继续拉；每轮同步最多 3 次恢复。
   - 正常批次用 `ApplyRemoteOps` 做字段级 LWW，推进 cursor。
4. `syncBlobs`：本地有 blob 的附件先 `HEAD /v1/blobs/{sha}`，服务端已有就跳过上传，否则 `PUT`；本地缺失的 `GET` 后写入 blob store；最后 `POST /v1/blobs/retain` 上报本设备仍持有的哈希集合。启用 E2EE 时 `syncer.Client.Keyring` 负责透明转换：op 的 `value` 变成 `{"e2ee":"<base64url 密文>"}`；blob 路径是 `HMAC-SHA256(key, "mallowen-blob-v1:"+明文sha)`，请求带 `X-Mallowen-Encrypted: 1`（relay 跳过明文哈希校验），下载按 keyring 从新到旧尝试；快照上传前加密、下载后解密。带 keyring 的客户端 fail-closed：拒绝明文 op、明文快照和明文 blob；下载 blob 解密后会校验明文 SHA-256 与请求哈希一致（明文模式同样校验），`attachments.PutBlob` 写入本地前也校验内容哈希。
5. `uploadSnapshot`：没有快照或落后 `snapshotInterval`（默认 2000 条 op）时，把当前行 gzip 成 JSON 上传，seq 取本地 cursor。上传失败不影响同步结果。

`SyncOnce` 在 `SyncExchange` 之后按 `Pulled > 0 || Adopted` 重新 `Reload` 并 `MergeInboxes`。UI 侧 `finishSync` 做同样的重载。

### 快照与压缩

- 快照是**客户端生成、服务端不解析**的 gzip JSON（`snapshotPayload` 版本 1），包含 projects/todos/comments/reminders/attachments 行，不含附件字节。
- 服务端只做校验：`seq` 必须 >0 且 ≤ 当前最大 op seq（否则 409 `snapshot_ahead`）；不得比已存快照旧（409 `snapshot_stale`）；大小上限 64 MiB；每个 workspace 只留一份文件。
- 上传成功后服务端删除 `seq <= 快照 seq` 的 op。之后 `pull since < 快照 seq` 返回 `410 snapshot_required`。
- 客户端本地有数据但 cursor 落后时：先把本地 op 推上去（seq 会 > 快照 seq），再采用快照并从快照 seq 拉尾部，这样本地改动会被自己的 op 回放回来。相关测试：`internal/app/snapshot_test.go`（`TestSyncRecoversFromCompactedLog` 等）。

### 附件治理

- 单附件上限 `-max-blob`（默认 25 MiB）；工作区配额 `-blob-quota`（默认 5 GiB，0 不限），超限返回 413 `quota_exceeded`；已存在 blob 重复上传不受配额限制。
- 引用集合：`POST /v1/blobs/retain` 替换某设备的上报集合；撤销设备会清掉它的集合。
- GC：`maybePruneBlobs` 在 retain 时触发，最多每小时一次，删除「没有任何设备引用且创建超过 7 天」的 blob 及文件。
- `HEAD /v1/blobs/{sha}` 让客户端跳过重复字节上传（目前每次同步每个附件一次 HEAD，可后续缓存）。

### 配对与设备

- 发起方 `POST /v1/pairings` 得 8 位码（5 分钟过期，只存哈希）；加入方 `POST /v1/pairings/{code}/claim` 得 claim token；双方用 `syncer.SAS`（HKDF-SHA256，6 位数字，公钥排序）核对；发起方 confirm 后，加入方带 `Authorization: Pairing <claim_token>` 调 complete 换设备 token。服务端校验非空 `public_key` 必须是 base64url 32 字节 X25519 公钥；claim 校验配对码格式（非法返回 404）并限制 device_name ≤ 80 / platform ≤ 40 字符；claim 有公钥时 confirm 必须带非空且 ≤ 16 KiB 的 `key_envelope`；同一发起设备创建新配对会取消其旧活跃会话；创建配对时顺手清理 24 小时前过期的配对记录；访问日志把 `/v1/pairings/{code}/claim` 和 `/v1/pairings/{id}` 脱敏。
- 配对界面在 `pairing_settings.go`：发起方轮询状态，加入方填「服务器地址 + 配对码」，确认后自动写钥匙串并开始同步。发起方首次看到 `claimed` 时冻结 claimer 名称/公钥与 SAS（`pairFrozen`）；后续轮询若 claimer 公钥变化则中止配对并报错（`settings.pairing_key_changed`），confirm 始终用冻结的公钥封装 keyring，避免轮询 TOCTOU。
- token 只在系统钥匙串（`mygo.Secrets`），测试用 `memorySecrets`（`cmd/mallowen/sync_test_helpers_test.go`）。设备 X25519 私钥（`device-key`）和工作区密钥环（`sync-key`）也在钥匙串；配对时发起方把 keyring 用 claimer 公钥封装进 `key_envelope`，加入方 complete 时拿到并用私钥打开；缺少信封的配对响应会被拒绝（`settings.pairing_key_missing`）。手动填 token 不配 keyring 则保持明文。
- 密钥轮换：撤销其他设备后，撤销方调用 `rotateWorkspaceKey` 生成新密钥（旧密钥保留在 ring 里以解密旧数据），通过 `PUT /v1/key` 为所有活跃且带公钥的设备提交新信封；其他设备下次同步前 `refreshWorkspaceKey` 用 `GET /v1/key` 采纳新版本。设备会用 `Keyring.VerifyRotation` 校验信封版本与 workspace 版本一致、新 keyring 仍包含本地旧 current key 且 current key 已变化，伪造/替换的 keyring 会被拒绝；本地没有 keyring 的设备不会采纳信封。撤销当前设备不轮换。
- 401/403：清除内存和钥匙串里的 token，停止重试，侧边栏显示「同步已失效 · 请重新配对」。

### 限流与其它默认值

- 配对 claim：按来源 IP 0.5 token/s、burst 10，并按配对码 0.05 token/s、burst 5；配对 complete 轮询单独按 IP 2 token/s、burst 30（避免正常 1 秒轮询被限流）。
- 已认证请求：按设备，100 token/s，burst 200。超限 429 + `Retry-After: 1`。**限流是内存态**，重启归零，不支持多实例共享。
- 客户端自动同步时机：启动、保存同步设置、本地写入后 800ms 防抖（`watchLocalChanges` 每 250ms 轮询 `App.Changes()`）、窗口重新聚焦、网络恢复；失败退避 2s/5s/15s/60s。
- `startSync` / `scheduleSync` / `watchLocalChanges` 都在 `cmd/mallowen/sync_settings.go`；`pairingGo` / `updateUI` 统一了「有窗口走 goroutine + UI 线程，无窗口（测试）同步执行」两种模式。
- 同步设置页顺序：状态卡 `syncHero` →（按需）手动表单 `syncManualGroup` → 配对区 `pairingGroup` → 设备列表 `deviceGroup`。未连接时只显示状态卡；已连接或正在配对才显示配对区。状态文案统一由 `syncStatus()` 生成，侧边栏和设置页共用。

### relay 数据表（`internal/relay/store.go` 的 `schema`）

workspace（含 `key_version`，默认 1）、device（含 `public_key`、`key_envelope`）、op（自增 seq，唯一 workspace+op_id）、blob、blob_ref(device_id, sha256)、snapshot（每 workspace 一行）、pairing。schema 通过 `PRAGMA user_version` 做版本化迁移（`internal/relay/store.go` 的 `migrations`，当前版本 2：v2 增加设备公钥/信封和 workspace key_version）；新增迁移只能追加，不能改已发布的版本；打开比当前构建更新的库会报错拒绝。

### 备份

- `-backup <zip>` 一次性归档；`-restore <zip> [-force]` 停服恢复；`-backup-dir` + `-backup-every`(24h) + `-backup-keep`(7) 自动备份。
- 归档：`manifest.json`（version 1、workspace、created_at）、`mallowen-sync.db`、`blobs/`（含 `blobs/snapshots`）。
- `Store.BackupTo` 先 `PRAGMA wal_checkpoint(TRUNCATE)` 再复制文件；归档前用只读连接跑 `PRAGMA quick_check`。SQLite 插件拒绝了 `VACUUM INTO`（SQLITE_AUTH），不要再试。
- 恢复前校验 manifest 版本和数据库里有 workspace；未加 `-force` 且目标 db 或 blobs 非空时拒绝；恢复会清 `-wal`/`-shm` 后原子替换 db，并替换整个 blob 目录。

### Cloudflare relay（已完成，待提交）

- 目标：在 Cloudflare Workers + D1 + R2 上实现与 Go relay 兼容的 v1 同步服务端，客户端协议不变。
- 设计文档 `docs/cloudflare-relay.md` 已完成，6 个决策点已确认（单 workspace、D1 + R2、Cron 清理/备份、D1 固定窗口限流、`X-Mallowen-Encrypted` 透传、离线 `scripts/add-device.mjs` 初始化）。
- 已创建 `cloudflare-relay/` 实现：`wrangler.toml`（D1 `DB`、R2 `BLOBS`、cron `17 * * * *`、`MAX_BLOB`/`BLOB_QUOTA`/`MAX_SNAPSHOT`/`BACKUP_PREFIX`）、D1 迁移 `migrations/0001_init.sql`（workspace/device/op/blob/blob_ref/snapshot/pairing/rate_limit，哈希以 hex TEXT 存储）、TypeScript 源文件覆盖 auth、ops push/pull（分块插入、幂等、410 snapshot_required）、snapshot GET/HEAD/PUT、blobs retain/put/get/head、pairings 状态机、devices、key 轮换、D1 固定窗口限流、scheduled 清理与可选备份、基础 metrics、请求 ID/脱敏日志。
- 依赖已安装（wrangler ^4.175.0、typescript、@cloudflare/workers-types、vitest ^4.1.12、@cloudflare/vitest-plugin ^1.12.1；已从废弃的 vitest-pool-workers 迁移，workerd 1.20261210.1 支持 compatibility_date 2026-12-01）。
- 测试：`npm run typecheck` 通过；`npm test` 66 个用例通过；`scripts/local-integration.sh` 用临时 `--persist-to` 状态启动 `wrangler dev` 并跑 `TestCloudflareRelayIntegration`（配对 SAS/key envelope、E2EE op/附件/快照往返、410 快照恢复、密钥轮换、设备撤销、并发推送幂等）全部通过。
- **未完成**：Cloudflare relay 部署 README、提交。

## 5. 测试与调试方法

- 测试全部是 `go test`，最常用：`go test ./internal/relay ./internal/app ./cmd/mallowen -count=1`。
- App 层不依赖 UI：`newTestApp(t)`（`internal/app/export_test.go`）、`newTestAppWithAttachments`（`internal/app/data_backup_test.go`）；跨设备同步测试见 `internal/app/sync_e2e_test.go`、`snapshot_test.go`、`inbox_sync_test.go`、`sync_blob_retain_test.go`。
- relay 测试 helper：`newTestRelay(t, maxBlob)`（`internal/relay/server_test.go`）、`newBlobRelay`、`newLimitedRelay`、`newSyncRelay`（`cmd/mallowen/sync_settings_test.go`）。
- **UI 截图预览工作流**（改界面时常用）：
  1. 直接运行 `MALLOWEN_PREVIEW=1 go test ./cmd/mallowen -run TestPreview -count=1`，会渲染主界面、设置页、日历视图（浅色/深色/选中日期）到 `/tmp/mallowen-*.png`；
  2. 用 ViewImage 看 PNG（注意 ViewImage 只接受 image_path）；
  3. 也可以临时写 `tmp_*_test.go`（带 `//go:build darwin || windows || linux`），用 `previewUI(t)` 拿无头 `uiApp`，`ui.NewTester(u.previewView, 1340, 840)`，`styleTester(tt)`，`tt.Frame()`，`savePreview(t, tt, "/tmp/xxx.png")`；测试跑完记得删掉临时文件。
  `previewUI` 里 `u.win == nil`，所以 `pairingGo`/`updateUI` 同步执行、网络请求要小心（不要把真实网络调用放进渲染路径，`settingsSync` 里的设备自动加载用 `u.win != nil` 做了保护）。
- 捕获用户操作的测试写法参考 `cmd/mallowen/sync_settings_test.go`、`todo_drag_test.go`（`tt.Move/Press/Release`、`tt.Find`、`tt.HasText`）。
- 同步设置页测试：`TestSyncSettingsView` 会检查未连接/手动/已连接/失效四种状态下的文案。
- 服务端真实跑通：`go build -o /tmp/relay/mallowen-sync ./cmd/mallowen-sync`，把 `libSqlitecore.so/dylib` 放同目录，或设 `MYGO_NATIVE_SQLITECORE`。本机已有 `.mygo/dev/darwin-arm64/Mallowen Dev.app/Contents/Resources/libSqlitecore.dylib` 可直接复制。

## 6. 约定与坑

1. **原生 SQLite 库**：`mygo/plugins/sqlite` 是 Zig 编译的共享库，不是 cgo。二进制运行时需要 `libSqlitecore.so/dylib` 在可执行文件旁或 `MYGO_NATIVE_SQLITECORE` 指向它；Dockerfile 会下载（URL 和 sha256 来自模块里的 `mygo-plugin.json`，升级 mygo 时需同步更新）；systemd 单元已指向 `/usr/local/lib/mallowen-sync/libSqlitecore.so`。
2. **渲染期不要做副作用**（网络/写库），除非有无头守卫（如 `u.win != nil`）。
3. 文案：`internal/i18n/i18n.go` 和 `internal/i18n/settings.go` 都有中文和英文两份映射，加 key 两边都要加；别和已有 key 重名。
4. 提交信息用 Conventional Commits（`feat:` / `fix:`），正文用 `-` 列点；已有历史可参考。
5. 不要把 `dist/`、`.mygo/`、`reference/`、仓库根下自带的 `mallowen` 二进制提交或打进 Docker（都已在 .gitignore/.dockerignore）。
6. 工作区里的 `reference/`（约 237MB）只是只读参考，不是产品代码。
7. 同步页状态与文案只从 `syncStatus()` 取，不要另写一套 switch；配对区在未连接且没有配对动作时不渲染。
8. `snapshotInterval` 是包级变量（默认 2000），测试通过临时调小它来触发快照上传，测试结束记得恢复。
9. relay 的限流、blob GC 的「上次 GC 时间」都在内存里；单实例自托管假设。
10. 服务端不解析快照内容，任何新的快照字段都要兼容旧版本（`snapshotVersion`）和损坏时的回退（`bootstrapSnapshot` 会静默回退到 0 回放）。

## 7. 待办（P1 → P3）

### P1：同步 v1 上线前

- [x] **Docker 镜像真实构建验证**：已验证 `docker build -t mallowen-sync:local .`、`docker compose config` 和容器内启动（`/healthz` 返回 `ok`，首次启动打印 token 并生成初始备份）。
- [x] **可观测性**：已完成请求 ID（`X-Request-Id` 回显或生成）、JSON 结构化访问/错误/备份日志，以及 `/metrics` 暴露的基础计数器（请求数、5xx、并发、ops 推拉、blob 上传下载、uptime）。
- [x] **数据库迁移版本**：relay 与本地 store 都已改为 `PRAGMA user_version` 版本化迁移（`migrations` 切片 + 拒绝新版本库），后续 schema 变更追加新版本即可。
- [x] **配对体验**：已完成配对二维码（`mallowen://pair?...`，`github.com/skip2/go-qrcode` 渲染为位图）、设备重命名（`PATCH /v1/devices/{id}` + 设备列表内联编辑）、设备列表标出「当前设备」（`GET /v1/devices` 返回 `current`）。
- [x] **同步细节**：侧边栏和同步页显示待推送 op 数（`App.PendingCount` + 本地变更/同步后刷新）；同步页提供「重建快照」（`App.RebuildSnapshot`，relay 允许同 seq 重传）；已确认存在的附件哈希缓存在 `App` 内存中，后续同步跳过 HEAD（rebase 时清空）。

### P2：同步体验完善

- [x] **冲突可见**：本地新增 `conflict` 表（schema 迁移 v2），`ApplyRemoteOps` 在远端 op 与当前字段值不同时记录保留/被覆盖两个版本（仅用户可见字段）；任务详情面板显示冲突卡片并可「知道了」忽略；`App.Conflicts` / `DismissConflict` 提供数据层。
- [x] **E2EE**：已实现 `internal/e2ee`（XChaCha20-Poly1305、X25519 信封、`Keyring` 轮换）；配对下发 keyring 信封（`PairingStatus`/`PairingCompleted` 带 `key_envelope`，设备表保存公钥/信封）；客户端在 `syncer.Client` 边界加密 op 值（`{"e2ee":"..."}`）、附件（keyed 路径 + 密文 + `X-Mallowen-Encrypted` 头）和快照；新增 `GET/PUT /v1/key`，撤销其他设备时轮换密钥并为剩余设备重封；relay 迁移 v2。相关测试：`internal/e2ee/e2ee_test.go`、`internal/app/e2ee_test.go`、`internal/relay/key_test.go`、`cmd/mallowen/sync_keys_test.go`（含伪造轮换信封被拒绝、配对 claimer 公钥冻结/变更中止的回归测试）。
- [x] **Cloudflare relay 收尾**：`npm run typecheck` 与 `npm test` 已通过（76 个 Vitest 测试覆盖 ops/snapshot/blobs/pairings/devices/key/ratelimit/scheduled/health/auth 与提醒渠道）；本地 `wrangler dev` + Go 客户端联调已通过（`cloudflare-relay/scripts/local-integration.sh` + `internal/app/cloudflare_integration_test.go`，覆盖配对/E2EE/附件/快照/410 恢复/密钥轮换/撤销/并发幂等）。部署步骤见 `cloudflare-relay/README.md`；邮件（仅 Resend）与 WxPusher 提醒已移植（`docs/cloudflare-relay.md` 第 13 节），`/admin` 面板尚未移植。
- [ ] **任务列表 #10「云同步」**：仍为 in_progress，可继续挂着或拆分。

### P3：暂缓 / 超出 v1

- [ ] **多 workspace / 多用户 / 共享空间**：超出 v1 范围。
- [ ] **Android 技术验证**（任务 #4，已推迟）。
- [ ] **Google Drive / WebDAV 加密备份**：已决定暂不做；若要做只作为备份适配器，不走主同步。

## 8. 重要函数索引

界面与视图：
- `internal/app/view.go`: `ViewMode.Flat`、`visible`、`endOfDay`、`startOfDay`、`defaultDue`
- `internal/app/app.go`: `AddTodo`（按视图设置默认到期时间 08:00）
- `cmd/mallowen/main_desktop.go`: `upcomingBody`、`upcomingDays`、`dayDue`、`dayStart`、`defaultDueToday`、`allDayDue`、`dueLabel`、`clockLabel`、`rowBody`

同步：
- `internal/app/sync.go`: `SyncOnce`、`SyncExchange`、`syncBlobs`
- `internal/app/snapshot.go`: `bootstrapSnapshot`、`adoptSnapshot`、`uploadSnapshot`、`applySnapshot`、`encodeSnapshot`/`decodeSnapshot`
- `internal/app/app.go`: `MergeInboxes`、`Changes`、`SetSyncedAt`
- `internal/syncer/client.go`: `PushOps`、`PullOps`、`Snapshot`、`SnapshotSeq`、`PutSnapshot`、`PutBlob`/`GetBlob`/`HasBlob`/`RetainBlobs`、`WorkspaceKey`/`UpdateWorkspaceKey`
- `internal/e2ee/e2ee.go`: `Keyring`、`Seal`/`OpenKeyring`、`Encrypt`/`Decrypt`、`BlobKey`
- `cmd/mallowen/sync_keys.go`: `deviceKey`、`ensureKeyring`、`newSyncClient`、`refreshWorkspaceKey`、`rotateWorkspaceKey`
- `internal/syncer/pairing.go`: `SAS`
- `cmd/mallowen/sync_settings.go`: `syncConfigured`、`loadSyncToken`、`scheduleSync`、`watchLocalChanges`、`startSync`、`finishSync`、`syncFailed`、`scheduleRetry`、`syncNow`、`saveSyncConfig`、`disconnectSync`、`detachSyncAfterDataChange`、`forgetSyncToken`、`syncStatus`、`settingsSync`、`syncGuide`、`syncHero`、`syncManualGroup`、`prepareSyncSection`、`syncFooter`
- `cmd/mallowen/pairing_settings.go`: `startPairingHost`、`startPairingJoin`、`confirmPairingHost`、`cancelPairingHost`、`pairingURI`、`pairingQR`、`refreshPairQR`、`pairingGroup`、`pairingPanel`
- `cmd/mallowen/device_settings.go`: `loadDevices`、`startRenameDevice`、`saveDeviceName`、`revokeDevice`、`deviceGroup`、`platformLabel`、`deviceMeta`
- `cmd/mallowen/settings_view.go`: `settingsNav`、`openSettings`、`settingsHeader`、`settingsGroup`、`settingsRow`、`appIconView`
- `cmd/mallowen/app_icon.go`: `appIcon`
- `cmd/mallowen/localized_errors.go`: `errorText`
- `cmd/mallowen/main_desktop.go`: `todoByID`、`reminderFireAt`、`reminderLeadFor`、`reminderLabel`、`fail`

服务端：
- `internal/relay/server.go`: `snapshot`/`getSnapshot`/`putSnapshot`、`blob`/`putBlob`/`getBlob`/`retainBlobs`、`ops` 的 `push`/`pull`（410 判断）、`pairings`、`devices`、`workspaceKey`、`authenticate`（限流入口）
- `internal/relay/store.go`: `PushOps`、`PullOps`、`DeleteOpsThrough`、`MaxOpSeq`、`LatestSnapshot`、`SaveSnapshot`、`BlobBytes`、`ReplaceBlobRefs`、`PruneBlobs`、`DeviceKey`、`RotateWorkspaceKey`、`BackupTo`
- `internal/relay/backup.go`: `BackupArchive`、`RestoreArchive`、`BackupLoop`、`pruneBackups`
- `internal/relay/pairing.go`: `CreatePairing`、`ClaimPairing`、`ConfirmPairing`、`CompletePairing`
- `cmd/mallowen-sync/main.go`: `-backup`/`-restore`/`-force`/`-backup-dir`/`-backup-every`/`-backup-keep`/`-blob-quota` 等

## 9. 最近提交

```text
71ac132 feat: improve sync setup UX and add bilingual guide
3c63356 feat: refine calendar, reminders, and localization
5b79c4c docs: add app icon and update README status
04f364d chore: ignore local agent notes in docker context
3500451 docs: remove third-party reference mentions
26f8d0f docs: remove personal home paths
a114dc6 feat: extract shared protocol module and complete sync hardening
7ba50e2 feat: add relay deployment and automatic backups
7e36608 feat: harden sync and simplify the sync settings
6129c9d feat: bootstrap new devices from sync snapshots
b229063 feat: merge inboxes across devices and manage paired devices
089c981 feat: finish self-hosted sync client and device pairing
```

更早的：拖拽重排（d2af8d3）、relay 服务端（2351f82）、同步客户端与 v1 契约（d9df81c、135b7c9）。
