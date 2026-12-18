package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// mcpSession sends JSON-RPC messages to nvn mcp and returns its answers
// by id.
func mcpSession(t *testing.T, msgs ...any) map[string]map[string]any {
	t.Helper()
	var in strings.Builder
	for _, m := range msgs {
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		in.Write(b)
		in.WriteByte('\n')
	}
	e, out, errb := env([]string{"mcp"}, nil)
	e.Stdin = strings.NewReader(in.String())
	if code := Main(e); code != ExitOK {
		t.Fatalf("nvn mcp: exit %d: %s", code, errb)
	}
	answers := map[string]map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var r map[string]any
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("not one JSON message per line: %v\n%s", err, line)
		}
		if r["jsonrpc"] != "2.0" {
			t.Errorf("no jsonrpc 2.0: %s", line)
		}
		id, _ := json.Marshal(r["id"])
		answers[string(id)] = r
	}
	return answers
}

func rpc(id any, method string, params any) map[string]any {
	m := map[string]any{"jsonrpc": "2.0", "method": method}
	if id != nil {
		m["id"] = id
	}
	if params != nil {
		m["params"] = params
	}
	return m
}

func toolCall(id int, name string, args map[string]any) map[string]any {
	return rpc(id, "tools/call", map[string]any{"name": name, "arguments": args})
}

// toolText returns the text and isError of a tool result.
func toolText(t *testing.T, r map[string]any) (string, bool) {
	t.Helper()
	res, ok := r["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result: %v", r)
	}
	content := res["content"].([]any)
	return content[0].(map[string]any)["text"].(string), res["isError"] == true
}

// The handshake of both protocol generations, the tool list, and a
// compare then query session.
// Covers: REQ-CLI-030
func TestMCPServer(t *testing.T) {
	dir := filepath.Join(compareCases, "conn-difference")
	result := filepath.Join(t.TempDir(), "r.json")
	meta := map[string]any{"_meta": map[string]any{"io.modelcontextprotocol/protocolVersion": "2026-07-28"}}
	a := mcpSession(t,
		rpc(1, "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"}}),
		rpc(nil, "notifications/initialized", nil),
		rpc(2, "server/discover", meta),
		rpc(3, "tools/list", meta),
		toolCall(4, "compare", map[string]any{"a": filepath.Join(dir, "a"), "b": filepath.Join(dir, "b"), "result": result, "args": []string{"-j", "1"}}),
		toolCall(5, "query", map[string]any{"result": result}),
		toolCall(6, "query", map[string]any{"result": result, "view": "devices", "query": "typ:nmos"}),
		toolCall(7, "help", map[string]any{"topic": "codes", "arg": "IN-E-RESULT"}),
		toolCall(8, "nope", nil),
		rpc(9, "tools/list", map[string]any{"_meta": map[string]any{"io.modelcontextprotocol/protocolVersion": "1999-01-01"}}),
		rpc(10, "resources/list", nil),
		rpc(11, "ping", nil),
		toolCall(12, "compare", map[string]any{"a": "x", "b": "y", "args": []string{"--json", "z"}}),
	)
	if len(a) != 12 {
		t.Errorf("%d answers, want 12 (a notification gets none)", len(a))
	}
	init := a["1"]["result"].(map[string]any)
	if init["protocolVersion"] != "2025-06-18" || init["serverInfo"].(map[string]any)["name"] != "nvn" || init["instructions"] == "" {
		t.Errorf("initialize: %v", init)
	}
	disc := a["2"]["result"].(map[string]any)
	if disc["resultType"] != "complete" || disc["supportedVersions"].([]any)[0] != "2026-07-28" || disc["ttlMs"] == nil {
		t.Errorf("server/discover: %v", disc)
	}
	var names []string
	for _, tool := range a["3"]["result"].(map[string]any)["tools"].([]any) {
		names = append(names, tool.(map[string]any)["name"].(string))
	}
	if strings.Join(names, ",") != "compare,query,estimate,help" {
		t.Errorf("tools: %v", names)
	}
	text, isErr := toolText(t, a["4"])
	if isErr || !strings.Contains(text, "Topology differs") || !strings.Contains(text, "result: "+result+" (differences found;") ||
		a["4"]["result"].(map[string]any)["structuredContent"].(map[string]any)["exit_code"] != float64(1) {
		t.Errorf("compare: %v\n%s", isErr, text)
	}
	if text, isErr := toolText(t, a["5"]); isErr || !strings.HasPrefix(text, "devices: 2 rows match; 1 to 2:\n") {
		t.Errorf("query: %v\n%s", isErr, text)
	}
	if text, isErr := toolText(t, a["6"]); !isErr || !strings.Contains(text, "Did you mean `type`?") || strings.Contains(text, "Run 'nvn help' for usage") {
		t.Errorf("query error: %v\n%s", isErr, text)
	}
	if text, _ := toolText(t, a["7"]); !strings.Contains(text, "IN-E-RESULT") {
		t.Errorf("help codes:\n%s", text)
	}
	for id, code := range map[string]float64{"8": rpcInvalidParams, "9": mcpUnsupportedVersion, "10": rpcMethodNotFound} {
		if e, ok := a[id]["error"].(map[string]any); !ok || e["code"] != code {
			t.Errorf("request %s: %v, want error %v", id, a[id], code)
		}
	}
	if _, ok := a["11"]["result"]; !ok {
		t.Errorf("ping: %v", a["11"])
	}
	if text, isErr := toolText(t, a["12"]); !isErr || !strings.Contains(text, "result and detail arguments") {
		t.Errorf("--json in args: %v %s", isErr, text)
	}
}

// Malformed input gets JSON-RPC errors and the server goes on.
// Covers: REQ-CLI-030
func TestMCPMalformed(t *testing.T) {
	e, out, _ := env([]string{"mcp"}, nil)
	e.Stdin = strings.NewReader("{not json\n[1]\n{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"ping\"}\n")
	if code := Main(e); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], `"code":-32700`) || !strings.Contains(lines[1], `"code":-32600`) || !strings.Contains(lines[2], `"id":1,"result":{}`) {
		t.Errorf("answers:\n%s", out)
	}
}
