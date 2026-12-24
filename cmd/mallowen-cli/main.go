// Command mallowen-cli reads and writes the local Mallowen database for
// scripts and local agents. It shares the store and op log with the desktop
// app, so changes sync through the app as usual.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/arkurl/Mallowen/internal/agentapi"
	"github.com/arkurl/Mallowen/internal/platform"
	"github.com/arkurl/Mallowen/skills"
)

func main() {
	ctx := context.Background()
	g, rest, err := parseGlobals(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	if g.help || len(rest) == 0 {
		printUsage(os.Stdout)
		return
	}
	if err := run(ctx, g, rest); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(os.Stdout)
			return
		}
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

type globals struct {
	dataDir string
	dev     bool
	json    bool
	help    bool
}

// valueFlags take a following argument, so the global-flag scan must not
// treat a value as a global flag.
var valueFlags = map[string]bool{
	"--project": true, "--parent": true, "--due": true, "--priority": true,
	"--tags": true, "--view": true, "--tag": true, "--search": true,
	"--limit": true, "--title": true, "--body": true, "--body-file": true,
	"--dir": true, "--target": true,
}

func parseGlobals(args []string) (globals, []string, error) {
	var g globals
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--data-dir":
			if i+1 >= len(args) {
				return g, nil, errors.New("--data-dir needs a path")
			}
			g.dataDir = args[i+1]
			i++
			continue
		case strings.HasPrefix(a, "--data-dir="):
			g.dataDir = strings.TrimPrefix(a, "--data-dir=")
			continue
		case a == "--dev":
			g.dev = true
			continue
		case a == "--json":
			g.json = true
			continue
		case a == "-h" || a == "--help":
			g.help = true
			continue
		}
		if valueFlags[a] {
			rest = append(rest, a)
			if i+1 < len(args) {
				i++
				rest = append(rest, args[i])
			}
			continue
		}
		rest = append(rest, a)
	}
	return g, rest, nil
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `mallowen-cli — local Mallowen todo CLI and MCP server

Usage:
  mallowen-cli [--data-dir DIR] [--dev] [--json] <command> [args]

Commands:
  doctor                         Show data directory and database counts
  projects list                  List projects
  projects add <name>            Create a project
  todos list [flags]             List todos (default: open)
      --view open|today|upcoming|inbox|project|completed|all
      --project NAME_OR_ID --tag TAG --priority none|low|medium|high
      --search TEXT --limit N
  todos get <id>                 Show a todo with comments and children
  todos add <title> [flags]      Add a todo
      --project --parent --due --priority --tags a,b
  todos update <id> [flags]      Update a todo
      --title --due --clear-due --priority --project --parent --tags a,b
  todos done <id>                Complete a todo and its open descendants
  todos undone <id>              Reopen a completed todo
  todos delete <id> --yes        Soft-delete a todo
  comments list <todo-id>        List comments
  comments add <todo-id> --body TEXT | --body-file FILE|-
  comments edit <comment-id> --body TEXT | --body-file FILE|-
  comments delete <comment-id> --yes
  search <query>                 Search todos
  mcp                            Run the stdio MCP server
  mcp-config                     Print an MCP client configuration snippet
  skill print                    Print the bundled agent skill
  skill targets                  List known agent tools and their skill dirs
  skill install [--target ID|all] [--dir DIR]
                                 Install the skill into selected agent tools

Global flags:
  --data-dir DIR   Use DIR instead of the default data directory
  --dev            Use the Mallowen Dev data directory
  --json           Print machine-readable JSON
`)
}

func run(ctx context.Context, g globals, args []string) error {
	cmd := args[0]
	rest := args[1:]
	switch cmd {
	case "help":
		printUsage(os.Stdout)
		return nil
	case "doctor":
		return runDoctor(ctx, g)
	case "projects":
		return runProjects(ctx, g, rest)
	case "todos":
		return runTodos(ctx, g, rest)
	case "comments":
		return runComments(ctx, g, rest)
	case "search":
		return runSearch(ctx, g, rest)
	case "mcp":
		return runMCP(ctx, g)
	case "mcp-config":
		return runMCPConfig(g)
	case "skill":
		return runSkill(g, rest)
	default:
		return fmt.Errorf("unknown command %q (try --help)", cmd)
	}
}

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// parseInterspersed parses flags that appear before or after positional
// arguments, which the standard flag package does not allow.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			name := strings.TrimLeft(a, "-")
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				flags = append(flags, a)
				continue
			}
			f := fs.Lookup(name)
			flags = append(flags, a)
			if f != nil {
				if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); !ok || !bf.IsBoolFlag() {
					if i+1 < len(args) {
						i++
						flags = append(flags, args[i])
					}
				}
			}
			continue
		}
		pos = append(pos, a)
	}
	if err := fs.Parse(flags); err != nil {
		return nil, err
	}
	return pos, nil
}

func openService(ctx context.Context, g globals) (*agentapi.Service, error) {
	dir, err := agentapi.ResolveDataDir(g.dataDir, g.dev)
	if err != nil {
		return nil, err
	}
	return agentapi.Open(ctx, dir)
}

func printJSON(v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(b))
	return nil
}

func runDoctor(ctx context.Context, g globals) error {
	dir, err := agentapi.ResolveDataDir(g.dataDir, g.dev)
	if err != nil {
		return err
	}
	info, err := agentapi.Inspect(ctx, dir)
	if err != nil {
		return err
	}
	if g.json {
		return printJSON(info)
	}
	fmt.Printf("Data directory:  %s\n", info.DataDir)
	fmt.Printf("Database:        %s (exists: %v)\n", info.DBPath, info.DBExists)
	if !info.DBExists {
		return nil
	}
	fmt.Printf("Schema version:  %d\n", info.SchemaVersion)
	fmt.Printf("Projects:        %d\n", info.Projects)
	fmt.Printf("Todos:           %d (%d open, %d completed)\n", info.Todos, info.OpenTodos, info.CompletedTodos)
	fmt.Printf("Comments:        %d\n", info.Comments)
	fmt.Printf("Pending ops:     %d\n", info.PendingOps)
	fmt.Printf("Sync configured: %v\n", info.SyncConfigured)
	return nil
}

func runProjects(ctx context.Context, g globals, args []string) error {
	sub := "list"
	if len(args) > 0 {
		sub = args[0]
		args = args[1:]
	}
	switch sub {
	case "list":
		svc, err := openService(ctx, g)
		if err != nil {
			return err
		}
		defer svc.Close()
		ps, err := svc.ListProjects(ctx)
		if err != nil {
			return err
		}
		if g.json {
			return printJSON(ps)
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tNAME\tARCHIVED")
		for _, p := range ps {
			fmt.Fprintf(tw, "%s\t%s\t%v\n", p.ID, p.Name, p.Archived)
		}
		return tw.Flush()
	case "add":
		if len(args) == 0 {
			return errors.New("projects add needs a name")
		}
		name := strings.Join(args, " ")
		svc, err := openService(ctx, g)
		if err != nil {
			return err
		}
		defer svc.Close()
		p, err := svc.AddProject(ctx, name)
		if err != nil {
			return err
		}
		if g.json {
			return printJSON(p)
		}
		fmt.Printf("created %s  %s\n", p.ID, p.Name)
		return nil
	default:
		return fmt.Errorf("unknown projects subcommand %q", sub)
	}
}

func parseTags(value string) []string {
	var out []string
	for _, part := range strings.Split(value, ",") {
		if tag := strings.TrimSpace(part); tag != "" {
			out = append(out, tag)
		}
	}
	return out
}

func parseDueFlag(value string) (time.Time, error) {
	return agentapi.ParseDue(value, time.Now())
}

func runTodos(ctx context.Context, g globals, args []string) error {
	if len(args) == 0 {
		return errors.New("todos needs a subcommand: list, get, add, update, done, undone, delete")
	}
	sub, args := args[0], args[1:]
	switch sub {
	case "list":
		fs := newFlagSet("todos list")
		view := fs.String("view", "open", "view")
		project := fs.String("project", "", "project")
		tag := fs.String("tag", "", "tag")
		priority := fs.String("priority", "", "priority")
		search := fs.String("search", "", "search")
		limit := fs.Int("limit", 0, "limit")
		if _, err := parseInterspersed(fs, args); err != nil {
			return err
		}
		svc, err := openService(ctx, g)
		if err != nil {
			return err
		}
		defer svc.Close()
		todos, err := svc.ListTodos(ctx, agentapi.ListOptions{
			View: *view, Project: *project, Tag: *tag, Priority: *priority, Search: *search, Limit: *limit,
		})
		if err != nil {
			return err
		}
		if g.json {
			return printJSON(todos)
		}
		printTodos(os.Stdout, todos)
		return nil
	case "get":
		if len(args) != 1 {
			return errors.New("todos get needs one id")
		}
		svc, err := openService(ctx, g)
		if err != nil {
			return err
		}
		defer svc.Close()
		detail, err := svc.GetTodo(ctx, args[0])
		if err != nil {
			return err
		}
		if g.json {
			return printJSON(detail)
		}
		printTodoDetail(os.Stdout, detail)
		return nil
	case "add":
		fs := newFlagSet("todos add")
		project := fs.String("project", "", "project")
		parent := fs.String("parent", "", "parent")
		due := fs.String("due", "", "due")
		priority := fs.String("priority", "", "priority")
		tags := fs.String("tags", "", "tags")
		pos, err := parseInterspersed(fs, args)
		if err != nil {
			return err
		}
		title := strings.TrimSpace(strings.Join(pos, " "))
		if title == "" {
			return errors.New("todos add needs a title")
		}
		in := agentapi.AddTodoInput{Title: title, Project: *project, Parent: *parent, Priority: *priority, Tags: parseTags(*tags)}
		if strings.TrimSpace(*due) != "" {
			at, err := parseDueFlag(*due)
			if err != nil {
				return err
			}
			in.Due = &at
		}
		svc, err := openService(ctx, g)
		if err != nil {
			return err
		}
		defer svc.Close()
		t, err := svc.AddTodo(ctx, in)
		if err != nil {
			return err
		}
		if g.json {
			return printJSON(t)
		}
		printTodo(os.Stdout, t)
		return nil
	case "update":
		fs := newFlagSet("todos update")
		title := fs.String("title", "", "title")
		due := fs.String("due", "", "due")
		clearDue := fs.Bool("clear-due", false, "clear due")
		priority := fs.String("priority", "", "priority")
		project := fs.String("project", "", "project")
		parent := fs.String("parent", "", "parent")
		tags := fs.String("tags", "", "tags")
		pos, err := parseInterspersed(fs, args)
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return errors.New("todos update needs one id")
		}
		set := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
		in := agentapi.UpdateTodoInput{ID: pos[0], ClearDue: *clearDue}
		if set["title"] {
			in.Title = title
		}
		if set["due"] {
			at, err := parseDueFlag(*due)
			if err != nil {
				return err
			}
			in.Due = &at
		}
		if set["priority"] {
			in.Priority = priority
		}
		if set["project"] {
			in.Project = project
		}
		if set["parent"] {
			in.Parent = parent
		}
		if set["tags"] {
			ts := parseTags(*tags)
			in.Tags = &ts
		}
		if in.Title == nil && in.Due == nil && !in.ClearDue && in.Priority == nil && in.Project == nil && in.Parent == nil && in.Tags == nil {
			return errors.New("todos update needs at least one field flag")
		}
		svc, err := openService(ctx, g)
		if err != nil {
			return err
		}
		defer svc.Close()
		t, err := svc.UpdateTodo(ctx, in)
		if err != nil {
			return err
		}
		if g.json {
			return printJSON(t)
		}
		printTodo(os.Stdout, t)
		return nil
	case "done", "undone":
		if len(args) != 1 {
			return fmt.Errorf("todos %s needs one id", sub)
		}
		svc, err := openService(ctx, g)
		if err != nil {
			return err
		}
		defer svc.Close()
		t, err := svc.SetDone(ctx, args[0], sub == "done")
		if err != nil {
			return err
		}
		if g.json {
			return printJSON(t)
		}
		printTodo(os.Stdout, t)
		return nil
	case "delete":
		fs := newFlagSet("todos delete")
		yes := fs.Bool("yes", false, "confirm delete")
		pos, err := parseInterspersed(fs, args)
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return errors.New("todos delete needs one id")
		}
		if !*yes {
			return errors.New("refusing to delete without --yes")
		}
		svc, err := openService(ctx, g)
		if err != nil {
			return err
		}
		defer svc.Close()
		if err := svc.DeleteTodo(ctx, pos[0]); err != nil {
			return err
		}
		if g.json {
			return printJSON(map[string]any{"deleted": true})
		}
		fmt.Println("deleted")
		return nil
	default:
		return fmt.Errorf("unknown todos subcommand %q", sub)
	}
}

func readBody(body, bodyFile string) (string, error) {
	if body != "" && bodyFile != "" {
		return "", errors.New("use either --body or --body-file, not both")
	}
	if bodyFile == "" {
		if body == "" {
			return "", errors.New("--body or --body-file is required")
		}
		return body, nil
	}
	if bodyFile == "-" {
		data, err := io.ReadAll(os.Stdin)
		return string(data), err
	}
	data, err := os.ReadFile(bodyFile)
	return string(data), err
}

func runComments(ctx context.Context, g globals, args []string) error {
	if len(args) == 0 {
		return errors.New("comments needs a subcommand: list, add, edit, delete")
	}
	sub, args := args[0], args[1:]
	switch sub {
	case "list":
		if len(args) != 1 {
			return errors.New("comments list needs one todo id")
		}
		svc, err := openService(ctx, g)
		if err != nil {
			return err
		}
		defer svc.Close()
		cs, err := svc.ListComments(ctx, args[0])
		if err != nil {
			return err
		}
		if g.json {
			return printJSON(cs)
		}
		printComments(os.Stdout, cs)
		return nil
	case "add":
		fs := newFlagSet("comments add")
		body := fs.String("body", "", "body")
		bodyFile := fs.String("body-file", "", "body file")
		pos, err := parseInterspersed(fs, args)
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return errors.New("comments add needs one todo id")
		}
		text, err := readBody(*body, *bodyFile)
		if err != nil {
			return err
		}
		svc, err := openService(ctx, g)
		if err != nil {
			return err
		}
		defer svc.Close()
		c, err := svc.AddComment(ctx, pos[0], text)
		if err != nil {
			return err
		}
		if g.json {
			return printJSON(c)
		}
		fmt.Printf("%s  %s\n", c.ID, strings.TrimSpace(c.Body))
		return nil
	case "edit":
		fs := newFlagSet("comments edit")
		body := fs.String("body", "", "body")
		bodyFile := fs.String("body-file", "", "body file")
		pos, err := parseInterspersed(fs, args)
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return errors.New("comments edit needs one comment id")
		}
		text, err := readBody(*body, *bodyFile)
		if err != nil {
			return err
		}
		svc, err := openService(ctx, g)
		if err != nil {
			return err
		}
		defer svc.Close()
		c, err := svc.EditComment(ctx, pos[0], text)
		if err != nil {
			return err
		}
		if g.json {
			return printJSON(c)
		}
		fmt.Printf("%s  %s\n", c.ID, strings.TrimSpace(c.Body))
		return nil
	case "delete":
		fs := newFlagSet("comments delete")
		yes := fs.Bool("yes", false, "confirm delete")
		pos, err := parseInterspersed(fs, args)
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return errors.New("comments delete needs one comment id")
		}
		if !*yes {
			return errors.New("refusing to delete without --yes")
		}
		svc, err := openService(ctx, g)
		if err != nil {
			return err
		}
		defer svc.Close()
		if err := svc.DeleteComment(ctx, pos[0]); err != nil {
			return err
		}
		if g.json {
			return printJSON(map[string]any{"deleted": true})
		}
		fmt.Println("deleted")
		return nil
	default:
		return fmt.Errorf("unknown comments subcommand %q", sub)
	}
}

func runSearch(ctx context.Context, g globals, args []string) error {
	query := strings.TrimSpace(strings.Join(args, " "))
	if query == "" {
		return errors.New("search needs a query")
	}
	svc, err := openService(ctx, g)
	if err != nil {
		return err
	}
	defer svc.Close()
	todos, err := svc.SearchTodos(ctx, query)
	if err != nil {
		return err
	}
	if g.json {
		return printJSON(todos)
	}
	printTodos(os.Stdout, todos)
	return nil
}

func runMCP(ctx context.Context, g globals) error {
	svc, err := openService(ctx, g)
	if err != nil {
		return err
	}
	defer svc.Close()
	return agentapi.ServeMCP(ctx, svc, os.Stdin, os.Stdout)
}

func runMCPConfig(g globals) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	args := []string{}
	if g.dataDir != "" {
		args = append(args, "--data-dir", g.dataDir)
	} else if g.dev {
		args = append(args, "--dev")
	}
	args = append(args, "mcp")
	cfg := map[string]any{
		"mcpServers": map[string]any{
			"mallowen": map[string]any{
				"command": exe,
				"args":    args,
			},
		},
	}
	return printJSON(cfg)
}

var skillHome = platform.RealHome

func runSkill(g globals, args []string) error {
	sub := "print"
	if len(args) > 0 {
		sub = args[0]
		args = args[1:]
	}
	switch sub {
	case "print":
		fmt.Print(skills.Mallowen)
		return nil
	case "targets":
		home := skillHome()
		type row struct {
			ID     string `json:"id"`
			Name   string `json:"name"`
			Dir    string `json:"dir"`
			Exists bool   `json:"exists"`
		}
		rows := make([]row, 0, len(skills.Targets()))
		for _, t := range skills.Targets() {
			dir := t.Dir(home)
			st, err := os.Stat(dir)
			rows = append(rows, row{ID: t.ID, Name: t.Name, Dir: dir, Exists: err == nil && st.IsDir()})
		}
		if g.json {
			return printJSON(rows)
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tAGENT\tDIR\tDETECTED")
		for _, r := range rows {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%v\n", r.ID, r.Name, r.Dir, r.Exists)
		}
		return tw.Flush()
	case "install":
		fs := newFlagSet("skill install")
		dir := fs.String("dir", "", "target skills directory")
		target := fs.String("target", "", "agent target id, comma separated, or all")
		all := fs.Bool("all", false, "install into all known agent tools")
		if _, err := parseInterspersed(fs, args); err != nil {
			return err
		}
		home := skillHome()
		var bases []string
		if base := strings.TrimSpace(*dir); base != "" {
			bases = append(bases, base)
		} else {
			if home == "" {
				return errors.New("cannot find home directory; pass --dir")
			}
			var chosen []skills.Target
			if *all || strings.EqualFold(strings.TrimSpace(*target), "all") {
				chosen = skills.Targets()
			} else if raw := strings.TrimSpace(*target); raw != "" {
				seen := map[string]bool{}
				for _, id := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' }) {
					t, ok := skills.TargetByID(strings.ToLower(strings.TrimSpace(id)))
					if !ok {
						ids := make([]string, 0, len(skills.Targets()))
						for _, t := range skills.Targets() {
							ids = append(ids, t.ID)
						}
						return fmt.Errorf("unknown skill target %q (want %s or all)", id, strings.Join(ids, ", "))
					}
					if !seen[t.ID] {
						seen[t.ID] = true
						chosen = append(chosen, t)
					}
				}
			} else {
				for _, t := range skills.Targets() {
					if st, err := os.Stat(t.Dir(home)); err == nil && st.IsDir() {
						chosen = append(chosen, t)
					}
				}
				if len(chosen) == 0 {
					chosen = []skills.Target{{ID: "codebuddy", Name: "CodeBuddy", RelDir: ".codebuddy/skills"}}
				}
			}
			for _, t := range chosen {
				bases = append(bases, t.Dir(home))
			}
		}
		paths := make([]string, 0, len(bases))
		for _, base := range bases {
			dest := filepath.Join(base, "mallowen")
			if err := os.MkdirAll(dest, 0o755); err != nil {
				return err
			}
			path := filepath.Join(dest, "SKILL.md")
			if err := os.WriteFile(path, []byte(skills.Mallowen), 0o644); err != nil {
				return err
			}
			paths = append(paths, path)
		}
		if g.json {
			return printJSON(paths)
		}
		for _, path := range paths {
			fmt.Println(path)
		}
		return nil
	default:
		return fmt.Errorf("unknown skill subcommand %q", sub)
	}
}

func printTodos(w io.Writer, todos []agentapi.Todo) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tSTATUS\tPRIORITY\tDUE\tPROJECT\tTITLE\tTAGS")
	for _, t := range todos {
		due := "-"
		if t.DueAt != nil {
			due = t.DueAt.Local().Format("2006-01-02 15:04")
		}
		tags := strings.Join(t.Tags, ",")
		if tags == "" {
			tags = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", t.ID, t.Status, t.Priority, due, t.Project, t.Title, tags)
	}
	_ = tw.Flush()
}

func formatTime(t *time.Time) string {
	if t == nil {
		return "-"
	}
	return t.Local().Format("2006-01-02 15:04")
}

func printTodo(w io.Writer, t agentapi.Todo) {
	fmt.Fprintf(w, "ID:       %s\n", t.ID)
	fmt.Fprintf(w, "Title:    %s\n", t.Title)
	fmt.Fprintf(w, "Project:  %s\n", t.Project)
	fmt.Fprintf(w, "Status:   %s\n", t.Status)
	fmt.Fprintf(w, "Priority: %s\n", t.Priority)
	fmt.Fprintf(w, "Due:      %s\n", formatTime(t.DueAt))
	if len(t.Tags) > 0 {
		fmt.Fprintf(w, "Tags:     %s\n", strings.Join(t.Tags, ", "))
	}
	if t.ParentID != "" {
		fmt.Fprintf(w, "Parent:   %s\n", t.ParentID)
	}
	if t.Note != "" {
		fmt.Fprintf(w, "Note:\n%s\n", t.Note)
	}
}

func printTodoDetail(w io.Writer, d agentapi.TodoDetail) {
	printTodo(w, d.Todo)
	if len(d.Children) > 0 {
		fmt.Fprintln(w, "\nChildren:")
		printTodos(w, d.Children)
	}
	if len(d.Comments) > 0 {
		fmt.Fprintln(w, "\nComments:")
		printComments(w, d.Comments)
	}
}

func printComments(w io.Writer, cs []agentapi.Comment) {
	for _, c := range cs {
		pin := ""
		if c.Pinned {
			pin = " [pinned]"
		}
		fmt.Fprintf(w, "%s  %s%s\n", c.ID, c.CreatedAt.Local().Format("2006-01-02 15:04"), pin)
		for _, line := range strings.Split(c.Body, "\n") {
			fmt.Fprintf(w, "  %s\n", line)
		}
	}
}
