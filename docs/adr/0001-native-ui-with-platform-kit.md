# ADR-001: Native UI with a platform kit

Status: accepted (2026-12-03)

## Context

Mallowen targets macOS and Android first. mygo provides native GPU UI on both, plus a webview option. onevra is a component library built on mygo/ui, but it is documented as desktop-only: its sidebar shell hardcodes desktop title-bar, traffic-light, vibrancy, resize and maximize behavior, and its API is experimental.

## Decision

Use native UI on every platform. Shared views depend only on `mygo/ui` and an internal `kit.Kit` interface.

- `internal/ui/kit` — platform-neutral interface and design tokens.
- `internal/ui/kitdesktop` — only place that imports onevra; build tag `darwin || windows || linux`.
- `internal/ui/kitmobile` — mygo native controls, tabs and stacks; build tag `ios || android`.
- `internal/ui/views` — the product UI, written once.

The main todo tree uses `ui.Outline` (virtualized), not onevra's tree. The comment editor uses `ui/richtext`. onevra supplies desktop chrome, command palette, themed controls, dialogs, toasts and icons.

## Consequences

- Android builds cannot be broken by an onevra import.
- onevra can be replaced by a thin adapter without touching views.
- Some chrome is implemented twice (desktop/mobile), but the product UI is shared.
- If onevra becomes unusable, the fallback is raw mygo/ui, not a web rewrite.
