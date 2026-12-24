// Package skills embeds agent skill documents shipped with Mallowen.
package skills

import _ "embed"

// Mallowen is the Mallowen task-management skill for local agents.
//
//go:embed mallowen/SKILL.md
var Mallowen string
