// Package sidebar is a local fork of onevra v0.2026.19's shells/sidebar
// package (MIT, see LICENSE), carrying a fix that keeps the right sidebar
// toggle anchored at the window edge while the sidebar animates.
//
// Package sidebar provides a native window with a replaceable page container
// and a default sidebar-and-content layout built on MyGo. NewShell creates
// the window and applies Onevra's theme before building content. Callers own
// application lifetime, business state, localized text and actions.
// Content builders and Shell methods run synchronously on the UI thread.
package sidebar
