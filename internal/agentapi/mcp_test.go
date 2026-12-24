package agentapi

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestMCPServerTools(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"add_todo","arguments":{"title":"From MCP","priority":"high","tags":["agent"]}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"list_todos","arguments":{"view":"open"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"no_such_tool","arguments":{}}}`,
	}, "\n") + "\n"
	var out bytes.Buffer
	if err := ServeMCP(ctx, svc, strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	var responses []map[string]any
	dec := json.NewDecoder(&out)
	for dec.More() {
		var r map[string]any
		if err := dec.Decode(&r); err != nil {
			t.Fatal(err)
		}
		responses = append(responses, r)
	}
	if len(responses) != 5 {
		t.Fatalf("responses = %d: %v", len(responses), responses)
	}
	if responses[0]["result"].(map[string]any)["serverInfo"].(map[string]any)["name"] != "mallowen-cli" {
		t.Fatalf("initialize = %v", responses[0])
	}
	tools := responses[1]["result"].(map[string]any)["tools"].([]any)
	if len(tools) < 8 {
		t.Fatalf("tools/list = %v", responses[1])
	}
	if responses[4]["result"].(map[string]any)["isError"] != true {
		t.Fatalf("unknown tool should be an error: %v", responses[4])
	}
	listResp := responses[3]["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(listResp, "From MCP") {
		t.Fatalf("list_todos response missing todo: %s", listResp)
	}
}
