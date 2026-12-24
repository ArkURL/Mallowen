package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/arkurl/Mallowen/internal/agentapi"
)

func TestParseGlobals(t *testing.T) {
	g, rest, err := parseGlobals([]string{"--data-dir", "/tmp/x", "todos", "add", "--body", "--json", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	if g.dataDir != "/tmp/x" || !g.json {
		t.Fatalf("globals = %+v", g)
	}
	want := []string{"todos", "add", "--body", "--json"}
	if len(rest) != len(want) {
		t.Fatalf("rest = %v, want %v", rest, want)
	}
	for i := range want {
		if rest[i] != want[i] {
			t.Fatalf("rest = %v, want %v", rest, want)
		}
	}
}

func TestCLIAddListComplete(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	g := globals{dataDir: dir, json: true}
	if err := run(ctx, g, []string{"projects", "add", "CLI Project"}); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, g, []string{"todos", "add", "CLI task", "--project", "CLI Project", "--priority", "high", "--tags", "a,b", "--due", "tomorrow"}); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, g, []string{"todos", "list", "--project", "CLI Project", "--priority", "high"}); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, g, []string{"comments", "add", "CLI task", "--body", "hello"}); err == nil {
		t.Fatal("comment on a title should fail")
	}
	svc, err := openService(ctx, g)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	todos, err := svc.ListTodos(ctx, agentapi.ListOptions{View: "all"})
	if err != nil {
		t.Fatal(err)
	}
	if len(todos) != 1 || todos[0].Title != "CLI task" || todos[0].Priority != "high" {
		t.Fatalf("todos = %+v", todos)
	}
	id := todos[0].ID
	if err := run(ctx, g, []string{"todos", "done", id}); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, g, []string{"todos", "delete", id}); err == nil {
		t.Fatal("delete without --yes should fail")
	}
	if err := run(ctx, g, []string{"todos", "delete", id, "--yes"}); err != nil {
		t.Fatal(err)
	}
}

func TestSkillInstallTargets(t *testing.T) {
	home := t.TempDir()
	prev := skillHome
	skillHome = func() string { return home }
	t.Cleanup(func() { skillHome = prev })
	g := globals{json: true}
	if err := runSkill(g, []string{"install", "--target", "claude"}); err != nil {
		t.Fatal(err)
	}
	claudeSkill := filepath.Join(home, ".claude", "skills", "mallowen", "SKILL.md")
	if data, err := os.ReadFile(claudeSkill); err != nil || !strings.Contains(string(data), "name: mallowen") {
		t.Fatalf("claude skill = %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".codebuddy", "skills", "mallowen", "SKILL.md")); err == nil {
		t.Fatal("installing for claude also wrote codebuddy")
	}
	if err := runSkill(g, []string{"install", "--target", "claude,codebuddy"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".codebuddy", "skills", "mallowen", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if err := runSkill(g, []string{"install", "--target", "unknown"}); err == nil {
		t.Fatal("unknown target was accepted")
	}
}
