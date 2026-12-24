package agentapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// ServeMCP serves the Model Context Protocol over newline-delimited JSON on
// in/out until in ends. It is used by "mallowen-cli mcp".
func ServeMCP(ctx context.Context, svc *Service, in io.Reader, out io.Writer) error {
	dec := json.NewDecoder(in)
	enc := json.NewEncoder(out)
	for {
		var req rpcRequest
		if err := dec.Decode(&req); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			// Reply to malformed JSON when possible, then keep going.
			_ = enc.Encode(rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "parse error"}})
			continue
		}
		if !req.isRequest() {
			continue
		}
		resp := svc.handleMCP(ctx, req)
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func (r rpcRequest) isRequest() bool {
	id := strings.TrimSpace(string(r.ID))
	return id != "" && id != "null"
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func schemaObject(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func prop(typ, desc string) map[string]any {
	return map[string]any{"type": typ, "description": desc}
}

func mcpTools() []toolDef {
	return []toolDef{
		{
			Name:        "list_todos",
			Description: "List local Mallowen todos. Defaults to open todos. Use view today/upcoming/inbox/project/completed/all or filters to narrow results.",
			InputSchema: schemaObject(map[string]any{
				"view":     prop("string", "open (default), today, upcoming, inbox, project, completed or all"),
				"project":  prop("string", "project name or id"),
				"tag":      prop("string", "tag name"),
				"priority": prop("string", "none, low, medium or high"),
				"search":   prop("string", "text in title, note, tags or comments"),
				"limit":    prop("integer", "maximum number of todos"),
			}),
		},
		{
			Name:        "get_todo",
			Description: "Get one todo with its comments and direct children.",
			InputSchema: schemaObject(map[string]any{
				"id": prop("string", "todo id or unique id prefix"),
			}, "id"),
		},
		{
			Name:        "add_todo",
			Description: "Create a todo. Without a project it goes to the default project or Inbox.",
			InputSchema: schemaObject(map[string]any{
				"title":    prop("string", "todo title"),
				"project":  prop("string", "project name or id"),
				"parent":   prop("string", "parent todo id or unique prefix"),
				"due":      prop("string", "due date: YYYY-MM-DD, YYYY-MM-DD HH:MM, RFC3339, today or tomorrow"),
				"priority": prop("string", "none, low, medium or high"),
				"tags":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "tag names"},
			}, "title"),
		},
		{
			Name:        "update_todo",
			Description: "Change a todo's title, due date, priority, project, parent or tags. Only given fields change.",
			InputSchema: schemaObject(map[string]any{
				"id":        prop("string", "todo id or unique id prefix"),
				"title":     prop("string", "new title"),
				"due":       prop("string", "new due date"),
				"clear_due": prop("boolean", "remove the due date"),
				"priority":  prop("string", "none, low, medium or high"),
				"project":   prop("string", "move to project name or id"),
				"parent":    prop("string", "move under a parent todo; empty string moves to root"),
				"tags":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "replace all tags"},
			}, "id"),
		},
		{
			Name:        "complete_todo",
			Description: "Mark a todo (and its open descendants) done.",
			InputSchema: schemaObject(map[string]any{
				"id": prop("string", "todo id or unique id prefix"),
			}, "id"),
		},
		{
			Name:        "reopen_todo",
			Description: "Reopen a completed todo (and descendants completed with it).",
			InputSchema: schemaObject(map[string]any{
				"id": prop("string", "todo id or unique id prefix"),
			}, "id"),
		},
		{
			Name:        "list_projects",
			Description: "List local Mallowen projects.",
			InputSchema: schemaObject(map[string]any{}),
		},
		{
			Name:        "add_comment",
			Description: "Add a Markdown comment to a todo.",
			InputSchema: schemaObject(map[string]any{
				"todo_id": prop("string", "todo id or unique id prefix"),
				"body":    prop("string", "comment body in Markdown"),
			}, "todo_id", "body"),
		},
		{
			Name:        "search_todos",
			Description: "Search todos by title, note, tags or comments.",
			InputSchema: schemaObject(map[string]any{
				"query": prop("string", "search text"),
			}, "query"),
		},
	}
}

func (s *Service) handleMCP(ctx context.Context, req rpcRequest) rpcResponse {
	resp := rpcResponse{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		version := "2024-11-05"
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 && json.Unmarshal(req.Params, &p) == nil && p.ProtocolVersion != "" {
			version = p.ProtocolVersion
		}
		resp.Result = map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "mallowen-cli", "version": "0.1.0"},
		}
	case "ping":
		resp.Result = map[string]any{}
	case "tools/list":
		resp.Result = map[string]any{"tools": mcpTools()}
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.Name == "" {
			resp.Error = &rpcError{Code: -32602, Message: "invalid params: tools/call needs name"}
			return resp
		}
		result, err := s.callMCPTool(ctx, p.Name, p.Arguments)
		if err != nil {
			resp.Result = map[string]any{
				"content": []map[string]any{{"type": "text", "text": err.Error()}},
				"isError": true,
			}
			return resp
		}
		data, _ := json.Marshal(result)
		resp.Result = map[string]any{
			"content": []map[string]any{{"type": "text", "text": string(data)}},
		}
	default:
		resp.Error = &rpcError{Code: -32601, Message: "method not found: " + req.Method}
	}
	return resp
}

func (s *Service) callMCPTool(ctx context.Context, name string, raw json.RawMessage) (any, error) {
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	switch name {
	case "list_todos":
		var in ListOptions
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		return s.ListTodos(ctx, in)
	case "get_todo":
		var in struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		return s.GetTodo(ctx, in.ID)
	case "add_todo":
		var in struct {
			Title    string   `json:"title"`
			Project  string   `json:"project"`
			Parent   string   `json:"parent"`
			Due      string   `json:"due"`
			Priority string   `json:"priority"`
			Tags     []string `json:"tags"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		arg := AddTodoInput{Title: in.Title, Project: in.Project, Parent: in.Parent, Priority: in.Priority, Tags: in.Tags}
		if strings.TrimSpace(in.Due) != "" {
			due, err := ParseDue(in.Due, time.Now())
			if err != nil {
				return nil, err
			}
			arg.Due = &due
		}
		return s.AddTodo(ctx, arg)
	case "update_todo":
		var in struct {
			ID       string    `json:"id"`
			Title    *string   `json:"title"`
			Due      *string   `json:"due"`
			ClearDue bool      `json:"clear_due"`
			Priority *string   `json:"priority"`
			Project  *string   `json:"project"`
			Parent   *string   `json:"parent"`
			Tags     *[]string `json:"tags"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		arg := UpdateTodoInput{
			ID: in.ID, Title: in.Title, ClearDue: in.ClearDue,
			Priority: in.Priority, Project: in.Project, Parent: in.Parent, Tags: in.Tags,
		}
		if in.Due != nil && strings.TrimSpace(*in.Due) != "" {
			due, err := ParseDue(*in.Due, time.Now())
			if err != nil {
				return nil, err
			}
			arg.Due = &due
		}
		return s.UpdateTodo(ctx, arg)
	case "complete_todo":
		var in struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		return s.SetDone(ctx, in.ID, true)
	case "reopen_todo":
		var in struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		return s.SetDone(ctx, in.ID, false)
	case "list_projects":
		return s.ListProjects(ctx)
	case "add_comment":
		var in struct {
			TodoID string `json:"todo_id"`
			Body   string `json:"body"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		return s.AddComment(ctx, in.TodoID, in.Body)
	case "search_todos":
		var in struct {
			Query string `json:"query"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return nil, err
		}
		return s.SearchTodos(ctx, in.Query)
	default:
		return nil, fmt.Errorf("unknown tool %q", name)
	}
}
