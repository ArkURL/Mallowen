<div align="center">

<img src="resources/icon.png" width="128" height="128" alt="Mallowen 应用图标">

# Mallowen

**本地优先的原生 macOS Todo 应用**

用 Go 编写，由 [mygo](https://github.com/egoist/mygo) 渲染原生界面，
[onevra](https://github.com/oneo-me/onevra) 提供桌面组件。

简体中文 | [English](README.en.md)

[![Go](https://img.shields.io/badge/Go-1.27.3%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/dl/)
[![Platform](https://img.shields.io/badge/platform-macOS-black?logo=apple&logoColor=white)](#)
[![License: MITNC-1.0](https://img.shields.io/badge/License-MITNC--1.0-red.svg)](https://github.com/the-shop/mitnc/blob/main/LICENSE)
[![Built with mygo](https://img.shields.io/badge/built%20with-mygo-6C47FF)](https://github.com/egoist/mygo)
[![UI](https://img.shields.io/badge/UI-onevra-111111)](https://github.com/oneo-me/onevra)
[![Status](https://img.shields.io/badge/status-beta-blue)](#)

</div>

> **状态：Beta。** macOS 客户端与自托管同步服务（含端到端加密）已可用，Android 在路线图中。

## 为什么是 Mallowen

大多数 Todo 应用把数据放在别人的服务器上，或者用 WebView 套一层桌面外壳。
Mallowen 反过来：

- **Local-first**：所有数据先写入本地 SQLite，离线完整可用。
- **原生界面**：由 mygo 在 GPU 上绘制，没有 HTML、JavaScript 或 WebView。
- **操作日志**：每次写入都会记录一个字段级 op，支持多设备增量同步与冲突保留。
- **自己的数据**：没有遥测，没有账号，默认不联网；同步连接你自建的服务器。

## 功能

- 多项目侧边栏，快速切换
- 任意层级嵌套 todo，虚拟化树形列表
- Todo 详情：标题、完成状态、截止日期与时间
- 富文本评论：粗体、斜体、列表、链接、标题；评论可就地编辑、删除（带撤销）或复制；复制时文字和图片一起进剪贴板，图片还会以独立图片条目写入，方便只接受图片的应用；富文本里的图片会缩到 800px 预览、图片之间单独成段，粘贴到备忘录更快也更整齐
- 评论图片：直接粘贴剪贴板图片，自动缩放并内容寻址存储；图片单独成段显示，不会退化成 `[图片]` 文字，评论里复制回来的图片也会直接显示
- 评论快捷键：Enter 换行，⌘Enter 发送
- 图片回收：启动时和删除评论后清理没有被任何评论引用的图片文件
- 独立窗口（设置、日志、管理）按 Esc 关闭；正在重命名或录制快捷键时，Esc 先取消当前编辑
- 提醒：macOS 本地通知，应用关闭后仍由系统触发
- 中文 / English 界面，默认中文
- 独立设置窗口：语言、主题、强调色、密度、通知、行为、快捷键、数据
- Today / Inbox 智能视图；即将到来使用 7 天日期条 + 按天日程
- 全局搜索：同时匹配任务标题、备注和评论
- 搜索弹窗：⌘K 弹出命令面板，在所有未完成任务中搜索标题、标签和项目，回车直达；嵌套任务会自动展开父级并滚动到可见位置
- 整行点击任务进入详情；右键菜单可完成、加子任务、设提醒、移动到项目或删除
- 收件箱只放未归类任务；通过“移动到项目”连同子任务一起归档
- 侧边栏项目可直接拖拽排序，拖到边缘自动滚动
- 管理窗口：项目与标签的新建、重命名、删除和排序；删除项目时任务移到收件箱
- 已完成视图默认隐藏，可在设置 → 行为中开启；支持时间范围和项目筛选
- 快捷键可在设置里点击重新绑定，菜单中的提示会同步更新
- 标签支持从已有标签中勾选，不必每次手输
- 任务行左滑露出删除动作；没有子任务的行不再显示展开箭头
- 项目视图的任务行与顶部快速添加栏同宽，展开箭头在行内绘制；只有带子任务的行才占箭头位置，叶子任务贴左
- 内联输入（项目 / 标签 / 子任务）自动聚焦，Enter 保存、Esc 取消
- 完成与撤销带系统音效和列表淡出 / 滑回动效，可在设置中关闭；完成提示音可选用多种系统预设并试听
- 完成任务后可撤销（snackbar）；⌘[ / ⌘] 在打开过的任务间前进后退
- 日志窗口：记录创建、完成、修改、删除、评论和提醒，可按今日或项目筛选
- 标签：每个任务最多 4 个标签，在详情中添加或移除；项目/收件箱可按标签分组为分栏看板
- 列表增删平滑移动，进度条带过渡动画
- 快捷键：⌘N 快速添加、⌘K 搜索、⌘, 设置、⌘B 侧边栏、⌘L 日志、⌘Enter 完成、⌘R 提醒、⌘⌫ 删除、⌘[ / ⌘] 前进后退
- 导出 JSON（含图片）/ Markdown，支持导入 JSON，以及包含数据库和图片的完整备份与恢复
- 默认项目、显示密度、日期与时间格式等设置
- 深色/浅色模式，5 套精心调配的配色主题
- SQLite 持久化 + 操作日志（op log）
- 自托管同步：可选连接自建 relay，支持增量 op 同步、快照加速、离线冲突保留与手动重建快照
- 端到端加密：op、附件与快照在客户端加密，支持设备配对密钥下发与密钥轮换
- 设备配对：8 位配对码 / 二维码，6 位安全校验码，设备列表可重命名与撤销
- 可选择的完成提示音预设与简洁的应用图标

### 平台状态

| 平台 | 状态 |
| --- | --- |
| macOS | Beta，可用 |
| Android | 计划中 |
| Windows / Linux | 未验证 |

## 快速开始

### 环境要求

- macOS 13+
- Go 1.27.3+（首次运行会自动下载对应工具链）
- 提醒功能需要允许 macOS 通知

### 运行

```sh
git clone https://github.com/arkurl/Mallowen.git
cd Mallowen
go tool mygo dev
```

首次运行会下载依赖、构建 Swift 原生模块并启动开发版应用。

### 测试

```sh
go test ./...
(cd protocol && go test ./...)
go vet ./...
go tool mygo native check internal/reminders/localnotify
```

## 项目结构

| 路径 | 作用 |
| --- | --- |
| `cmd/mallowen` | macOS 应用入口与界面 |
| `internal/domain` | Project、Todo、Comment、Reminder、ID、排序 |
| `protocol` | 客户端与服务端共享的同步 wire 协议模块（独立 go.mod） |
| `internal/op` | 混合逻辑时钟（HLC）与操作值 |
| `internal/i18n` | 中英文消息、日期格式与语言切换 |
| `internal/store/sqlite` | Schema、迁移、CRUD、append-only op log |
| `internal/app` | 用例层，UI 的唯一写入入口 |
| `internal/attachments` | 图片压缩与内容寻址 blob 存储 |
| `internal/reminders` | 提醒同步、应用内 fallback、原生接口 |
| `internal/reminders/localnotify` | Swift / UserNotifications 原生模块 |
| `docs/adr` | 架构决策记录 |

## 数据与隐私

- 数据库：`~/Library/Application Support/Mallowen Dev/mallowen.db`（开发版）
- 图片：同目录下的 `blobs/`
- 默认不发起网络请求，也没有遥测
- 启用同步后只连接你配置的自托管 relay，op、附件和快照支持端到端加密，密钥保存在系统钥匙串

## 设计预览

- [主界面与设置面板 HTML 预览](design/index.html)
- [设计说明与实现映射](design/README.md)

## 路线图

- [x] macOS 项目与嵌套 todo
- [x] 富文本评论与图片
- [x] 本地提醒与系统通知
- [x] 搜索、快速添加、撤销
- [x] 自托管同步服务（含端到端加密与设备配对）
- [x] CLI、Skill 与 MCP 接入（见 [docs/agent-cli.md](docs/agent-cli.md)）
- [ ] Android 客户端

## 同步文档

- [同步设置与服务器部署指南（中英双语）](docs/sync-guide.md)
- [Cloudflare relay 设计文档](docs/cloudflare-relay.md)
- [同步服务器运维与参数](docs/sync-server.md)
- [v1 同步协议契约](docs/sync-server-v1.md)

## 架构决策

- [ADR-001：原生 UI + 平台适配层](docs/adr/0001-native-ui-with-platform-kit.md)
- [ADR-002：本地优先的 op-log 同步](docs/adr/0002-local-first-sync.md)
- [ADR-003：评论使用 Markdown + 附件 URL](docs/adr/0003-rich-text-comments.md)
- [ADR-004：无账号的设备配对与同步](docs/adr/0004-device-pairing-sync.md)

## 参与贡献

欢迎 Issue 和 Pull Request。提交前请确保：

```sh
gofmt -w .
go test ./...
go vet ./...
```

## 许可证

[MITNC-1.0](LICENSE)

## 致谢

- [mygo](https://github.com/egoist/mygo) — Go 原生 GPU UI 与桌面/移动应用框架
- [onevra](https://github.com/oneo-me/onevra) — 基于 mygo 的桌面组件库
- [Lucide](https://lucide.dev) — onevra 使用的图标集
