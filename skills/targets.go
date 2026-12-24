package skills

import "path/filepath"

// Target is an agent tool whose skills directory can hold the Mallowen skill.
type Target struct {
	ID     string
	Name   string
	RelDir string
}

// Targets lists the local agent tools Mallowen knows how to install into.
func Targets() []Target {
	return []Target{
		{ID: "codebuddy", Name: "CodeBuddy", RelDir: ".codebuddy/skills"},
		{ID: "claude", Name: "Claude Code", RelDir: ".claude/skills"},
		{ID: "codex", Name: "Codex", RelDir: ".codex/skills"},
		{ID: "cursor", Name: "Cursor", RelDir: ".cursor/skills"},
		{ID: "agents", Name: "Agents", RelDir: ".agents/skills"},
	}
}

// TargetByID finds a target by its id, case-insensitively.
func TargetByID(id string) (Target, bool) {
	for _, t := range Targets() {
		if t.ID == id {
			return t, true
		}
	}
	return Target{}, false
}

// Dir returns the skills directory for this target under home.
func (t Target) Dir(home string) string {
	return filepath.Join(home, filepath.FromSlash(t.RelDir))
}
