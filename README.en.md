<div align="center">

<img src="resources/icon.png" width="128" height="128" alt="Mallowen app icon">

# Mallowen

**A local-first, native macOS todo app.**

Written in Go, drawn by [mygo](https://github.com/egoist/mygo), with desktop
components from [onevra](https://github.com/oneo-me/onevra).

[简体中文](README.md) | English

[![Go](https://img.shields.io/badge/Go-1.27.3%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/dl/)
[![Platform](https://img.shields.io/badge/platform-macOS-black?logo=apple&logoColor=white)](#)
[![License: MITNC-1.0](https://img.shields.io/badge/License-MITNC--1.0-red.svg)](https://github.com/the-shop/mitnc/blob/main/LICENSE)
[![Built with mygo](https://img.shields.io/badge/built%20with-mygo-6C47FF)](https://github.com/egoist/mygo)
[![UI](https://img.shields.io/badge/UI-onevra-111111)](https://github.com/oneo-me/onevra)
[![Status](https://img.shields.io/badge/status-beta-blue)](#)

</div>

> **Status: Beta.** The macOS app and self-hosted sync service (with end-to-end encryption) are usable; Android is on the roadmap.

## Why Mallowen

Most todo apps keep your data on someone else's server, or wrap a web app in a
desktop shell. Mallowen goes the other way:

- **Local-first.** Every write lands in local SQLite first; the app works offline.
- **Native UI.** mygo draws the interface on the GPU. No HTML, JavaScript, or WebView.
- **Operation log.** Each write records a field-level op, enabling incremental multi-device sync and conflict retention.
- **Your data.** No telemetry, no account, no network by default; sync connects only to a server you host.

## Features

- Sidebar with multiple projects
- Nested todos at any depth, in a virtualized outline
- Todo detail: title, completion, due date and time
- Rich-text comments: bold, italic, lists, links, headings; edit them in place, delete one with an undo, or copy one with its words and pictures to the clipboard; the pictures are also separate image entries for apps that take only a picture; rich copies embed an 800px preview on its own paragraph, so pasting into Notes stays quick and tidy
- Images in comments: paste directly from the clipboard, auto-scaled and content-addressed; pictures show as their own block rather than as bracketed alt text, including ones pasted back from a comment
- Comment keys: Enter for a new line, ⌘Enter to send
- Image cleanup: unreferenced picture files are swept at launch and after a comment is deleted
- Settings, Activity and Manage close on Escape; while renaming or recording a shortcut, Escape cancels that first
- Reminders through macOS local notifications, fired by the system even when the app is closed
- Chinese and English UI, Chinese by default
- A separate Settings window: language, theme, accent, density, notifications, behavior, shortcuts, data
- Today and Inbox smart views; Upcoming shows a seven-day strip with a per-day agenda
- Global search across todo titles, notes and comments
- Search palette: ⌘K opens a command palette over every unfinished todo, matching titles, tags and projects; Enter opens one, expanding its parents and scrolling it into view
- Click anywhere on a task row to open it; right-click to complete, add a subtask, set a reminder, move it to a project or delete
- Inbox holds uncategorized captures; “Move to project” files a task and its subtasks into a project
- Drag projects in the sidebar to reorder them; dragging near the edges scrolls the list
- A Manage window for creating, renaming, deleting and reordering projects and tags; deleting a project moves its tasks to Inbox
- The Completed view is hidden by default; enable it in Settings → Behavior. It filters by time range and project
- Rebind shortcuts in Settings; menus show the new keys
- Pick existing tags from a menu instead of typing them each time
- Swipe a row left to reveal Delete; rows without subtasks no longer show an expander
- Project rows span the same width as the quick add field, with the expander drawn inside the row; only rows with subtasks keep room for it
- Inline inputs (project, tag, subtask) focus themselves; Enter saves, Esc cancels
- Completing and restoring play a system sound and animate the row, toggleable in settings; the completion sound can be picked from several presets with a preview
- Completing a task can be undone from a snackbar; ⌘[ and ⌘] move back and forward between opened tasks
- An activity window for creates, completions, edits, deletes, comments and reminders, filtered by today or project
- Tags: up to four per task, added or removed in the detail panel; projects and Inbox can group tasks into tag columns
- Rows glide as they are added or removed, and the progress bar animates
- Shortcuts: ⌘N quick add, ⌘K search, ⌘, settings, ⌘B sidebar, ⌘L activity, ⌘Enter complete, ⌘R reminder, ⌘⌫ delete, ⌘[ / ⌘] back and forward
- JSON (with pictures) and Markdown export, JSON import, and full backup and restore of the database and pictures
- Default project, density, date and time formats
- Light and dark modes with five carefully tuned color themes
- SQLite persistence with an append-only operation log
- Self-hosted sync: optional connection to your own relay with incremental op sync, snapshot acceleration, offline conflict retention and manual snapshot rebuilds
- End-to-end encryption: ops, attachments and snapshots are encrypted on the client, with pairing key delivery and key rotation
- Device pairing: 8-character code or QR code, 6-digit security check, plus a device list with rename and revoke
- Selectable completion sound presets and a simple app icon

### Platforms

| Platform | Status |
| --- | --- |
| macOS | Beta, usable |
| Android | Planned |
| Windows / Linux | Unverified |

## Getting started

### Requirements

- macOS 13+
- Go 1.27.3+ (the module toolchain downloads it on first use)
- Notification permission for reminders

### Run

```sh
git clone https://github.com/arkurl/Mallowen.git
cd Mallowen
go tool mygo dev
```

The first run downloads dependencies, builds the Swift native module, and
launches the development app.

### Test

```sh
go test ./...
(cd protocol && go test ./...)
go vet ./...
go tool mygo native check internal/reminders/localnotify
```

## Layout

| Path | Role |
| --- | --- |
| `cmd/mallowen` | macOS app entry point and views |
| `internal/domain` | Projects, todos, comments, reminders, IDs, ranks |
| `protocol` | Shared sync wire protocol module with its own go.mod |
| `internal/op` | Hybrid logical clock and operation values |
| `internal/i18n` | Chinese/English messages, date formats, language switching |
| `internal/store/sqlite` | Schema, migrations, CRUD, append-only op log |
| `internal/app` | Use cases and the only writer to the store |
| `internal/attachments` | Image processing and content-addressed blob storage |
| `internal/reminders` | Reminder sync, in-app fallback, native interface |
| `internal/reminders/localnotify` | Swift / UserNotifications native module |
| `docs/adr` | Architecture decision records |

## Data and privacy

- Database: `~/Library/Application Support/Mallowen Dev/mallowen.db` (development build)
- Images: `blobs/` beside it
- The app makes no network requests by default and has no telemetry
- With sync enabled it connects only to the self-hosted relay you configure; ops, attachments and snapshots support end-to-end encryption, with keys stored in the OS keychain

## Design preview

- [HTML preview of the main window and settings](design/index.html)
- [Design notes and implementation mapping](design/README.md)

## Roadmap

- [x] macOS projects and nested todos
- [x] Rich-text comments and images
- [x] Local reminders and system notifications
- [x] Search, quick add, undo
- [x] Self-hosted sync service (with end-to-end encryption and device pairing)
- [x] CLI, Skill and MCP access (see [docs/agent-cli.md](docs/agent-cli.md))
- [ ] Android client

## Sync documentation

- [Sync setup and server deployment guide (Chinese and English)](docs/sync-guide.md)
- [Cloudflare relay design document](docs/cloudflare-relay.md)
- [Running the sync relay](docs/sync-server.md)
- [v1 sync protocol contract](docs/sync-server-v1.md)

## Architecture decisions

- [ADR-001: Native UI with a platform kit](docs/adr/0001-native-ui-with-platform-kit.md)
- [ADR-002: Local-first sync with an operation log](docs/adr/0002-local-first-sync.md)
- [ADR-003: Comments as Markdown plus attachment URLs](docs/adr/0003-rich-text-comments.md)
- [ADR-004: Device pairing and sync without accounts](docs/adr/0004-device-pairing-sync.md)

## Contributing

Issues and pull requests are welcome. Before submitting:

```sh
gofmt -w .
go test ./...
go vet ./...
```

## License

[MITNC-1.0](LICENSE)

## Acknowledgements

- [mygo](https://github.com/egoist/mygo) — native GPU UI and app framework for Go
- [onevra](https://github.com/oneo-me/onevra) — desktop component library built on mygo
- [Lucide](https://lucide.dev) — icons used by onevra
