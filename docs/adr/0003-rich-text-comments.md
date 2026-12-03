# ADR-003: Rich text comments as Markdown plus attachment URLs

Status: accepted (2026-12-03)

## Context

Comments need basic formatting (bold, italic, lists, links, headings), inline images, portable storage, full-text search and MCP access. `mygo/ui/richtext` provides an editable `Text` value and can export Markdown and HTML; it can parse both back.

## Decision

Store each comment body as Markdown (`body_md`) with a format version (`body_format = 1`).

- Images are referenced as `![name](mallowen://attachment/<id>)`.
- Attachment bytes live in `mygo.PathUserData/blobs/<sha256>`; only metadata is in SQLite.
- Editing loads `richtext.ParseMarkdown(body_md)` into a `richtext.Document`; saving writes `doc.Text().Markdown()`.
- Read-only display uses `richtext.Editor` with `EditorOptions{ReadOnly: true}`, or `ui/markdown.View` for plain Markdown.
- Images are downscaled to max 2048px and re-encoded before insertion; 10 MB per image limit.
- Blobs are garbage-collected only after 30 days without references.

HTML fidelity (fonts, colors, alignment) is not stored in v1; those attributes are dropped in comments. If needed later, add `body_html` without changing the canonical format.

## Consequences

- Comments are searchable, exportable and readable by MCP/AI without a custom binary decoder.
- Markdown is portable across future clients.
- Inline images depend on the attachment table and blob store being available.
