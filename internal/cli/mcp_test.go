package cli

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mcpEnv runs the tools of nvn mcp in this test binary (see TestMain).
func mcpEnv(e Env) Env {
	e.Executable = os.Executable
	e.Environ = func() []string { return append(os.Environ(), "NVN_CLI_TEST_MAIN=1") }
	return e
}

// mcpSession sends JSON-RPC messages to nvn mcp, waits for want
// answers, closes standard input and returns the answers by id.
func mcpSession(t *testing.T, want int, msgs ...any) map[string]map[string]any {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	e, _, errb := env([]string{"mcp"}, nil)
	e = mcpEnv(e)
	e.Stdin, e.Stdout = inR, outW
	done := make(chan int, 1)
	go func() { done <- Main(e); outW.Close() }()
	go func() {
		for _, m := range msgs {
			b, _ := json.Marshal(m)
			inW.Write(append(b, '\n'))
		}
	}()
	answers := map[string]map[string]any{}
	sc := bufio.NewScanner(outR)
	sc.Buffer(nil, 1<<20)
	for len(answers) < want && sc.Scan() {
		var r map[string]any
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("not one JSON message per line: %v\n%s", err, sc.Text())
		}
		if r["jsonrpc"] != "2.0" {
			t.Errorf("no jsonrpc 2.0: %s", sc.Text())
		}
		id, _ := json.Marshal(r["id"])
		answers[string(id)] = r
	}
	inW.Close()
	go io.Copy(io.Discard, outR)
	if code := <-done; code != ExitOK {
		t.Fatalf("nvn mcp: exit %d: %s", code, errb)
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
	a := mcpSession(t, 11,
		rpc(1, "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"}}),
		rpc(nil, "notifications/initialized", nil),
		rpc(2, "server/discover", meta),
		rpc(3, "tools/list", meta),
		toolCall(4, "compare", map[string]any{"a": filepath.Join(dir, "a"), "b": filepath.Join(dir, "b"), "result": result, "args": []string{"-j", "1"}}),
		toolCall(7, "help", map[string]any{"topic": "codes", "arg": "IN-E-RESULT"}),
		toolCall(8, "nope", nil),
		rpc(9, "tools/list", map[string]any{"_meta": map[string]any{"io.modelcontextprotocol/protocolVersion": "1999-01-01"}}),
		rpc(10, "resources/list", nil),
		rpc(11, "ping", nil),
		toolCall(12, "compare", map[string]any{"a": "x", "b": "y", "args": []string{"--json", "z"}}),
		toolCall(13, "query", map[string]any{"result": result, "args": []string{"-j", "1"}}),
	)
	// Tool calls run concurrently: the queries go in a second session,
	// once the result is written.
	for id, r := range mcpSession(t, 2,
		toolCall(5, "query", map[string]any{"result": result}),
		toolCall(6, "query", map[string]any{"result": result, "view": "devices", "query": "typ:nmos"})) {
		a[id] = r
	}
	if len(a) != 13 {
		t.Errorf("%d answers, want 13 (a notification gets none)", len(a))
	}
	if e, ok := a["13"]["error"].(map[string]any); !ok || e["code"] != float64(rpcInvalidParams) || !strings.Contains(e["message"].(string), `no argument "args"`) {
		t.Errorf("args on query: %v", a["13"])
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
	if strings.Join(names, ",") != "compare,query,parse,trace,estimate,help" {
		t.Errorf("tools: %v", names)
	}
	text, isErr := toolText(t, a["4"])
	if isErr || !strings.Contains(text, "Topology differs") || strings.Count(text, "\n") > 30 || !strings.Contains(text, "result: "+result+" (differences found;") ||
		a["4"]["result"].(map[string]any)["structuredContent"].(map[string]any)["exit_code"] != float64(1) {
		t.Errorf("compare: %v\n%s", isErr, text)
	}
	if text, isErr := toolText(t, a["5"]); isErr || !strings.HasPrefix(text, "devices: 2 rows match; 1 to 2:\n") {
		t.Errorf("query: %v\n%s", isErr, text)
	}
	if text, isErr := toolText(t, a["6"]); !isErr || !strings.Contains(text, "Did you mean `type`?") || strings.Contains(text, "Run 'nvn help") {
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
	e.Stdin = strings.NewReader(strings.Join([]string{"{not json", "[1]", "null", "{}", "3", `{"jsonrpc":"2.0","id":{"a":1},"method":"ping"}`,
		`{"jsonrpc":"2.0","id":1,"method":"ping"}`}, "\n") + "\n")
	if code := Main(e); code != ExitOK {
		t.Fatalf("exit %d", code)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	want := []string{`"code":-32700`, `"code":-32600`, `"code":-32600`, `"code":-32600`, `"code":-32600`, `"code":-32600`, `"id":1,"result":{}`}
	if len(lines) != len(want) {
		t.Fatalf("answers:\n%s", out)
	}
	for i, w := range want {
		if !strings.Contains(lines[i], w) {
			t.Errorf("answer %d: %s, want %s", i, lines[i], w)
		}
	}
}

// A command killed by a signal is a tool error that says so.
// Covers: REQ-CLI-030
func TestMCPKilledCommand(t *testing.T) {
	t.Setenv("NVN_CLI_TEST_SIGKILL", "1")
	a := mcpSession(t, 1, toolCall(1, "estimate", map[string]any{"a": "x.sp"}))
	if text, isErr := toolText(t, a["1"]); !isErr || !strings.Contains(text, "nvn estimate was killed by signal 9") || !strings.Contains(text, "out of memory") {
		t.Errorf("killed: %v %s", isErr, text)
	}
}

// The server answers while a comparison runs, and a cancelled call gets
// no answer: its process is killed, also when standard input closes.
// Covers: REQ-CLI-030
func TestMCPConcurrentAndCancelled(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.sp"), filepath.Join(dir, "b.sp")
	writeMOSNetlist(t, a, 60000)
	writeMOSNetlist(t, b, 60000)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	e, _, errb := env([]string{"mcp"}, nil)
	e = mcpEnv(e)
	e.Stdin, e.Stdout = inR, outW
	done := make(chan int)
	go func() { done <- Main(e); outW.Close() }()
	lines := bufio.NewScanner(outR)
	send := func(m any) {
		bs, _ := json.Marshal(m)
		inW.Write(append(bs, '\n'))
	}
	next := func() map[string]any {
		if !lines.Scan() {
			t.Fatalf("no answer: %s", errb)
		}
		var r map[string]any
		json.Unmarshal(lines.Bytes(), &r)
		return r
	}
	// A comparison, then a ping: the ping is answered first.
	send(toolCall(1, "compare", map[string]any{"a": a, "b": b, "result": filepath.Join(dir, "r.json")}))
	send(rpc(2, "ping", nil))
	if r := next(); r["id"] != float64(2) {
		t.Errorf("first answer %v, want the ping", r)
	}
	if r := next(); r["id"] != float64(1) {
		t.Errorf("second answer %v, want the comparison", r)
	}
	// A cancelled comparison gets no answer.
	start := time.Now()
	send(toolCall(3, "compare", map[string]any{"a": a, "b": b, "result": filepath.Join(dir, "r2.json")}))
	send(rpc(nil, "notifications/cancelled", map[string]any{"requestId": 3, "reason": "test"}))
	send(rpc(4, "ping", nil))
	if r := next(); r["id"] != float64(4) {
		t.Errorf("answer %v, want the ping", r)
	}
	// Closing standard input ends the session: the call still running
	// is cancelled, without an answer.
	send(toolCall(5, "compare", map[string]any{"a": a, "b": b, "result": filepath.Join(dir, "r3.json")}))
	time.Sleep(100 * time.Millisecond)
	inW.Close()
	if code := <-done; code != ExitOK {
		t.Errorf("exit %d", code)
	}
	for lines.Scan() {
		t.Errorf("answer after cancellation: %s", lines.Text())
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("the cancelled comparison was not stopped (%v)", d)
	}
}

// The trace tool answers as the command line, several nets at once.
// Covers: REQ-CLI-041
func TestMCPTrace(t *testing.T) {
	f := filepath.Join("..", "..", "testdata", "trace", "avdd.sp")
	a := mcpSession(t, 4,
		toolCall(1, "trace", map[string]any{"a": f, "nodes": []string{"w", "z"}, "depth": 2, "args": []string{"-j", "1"}}),
		toolCall(2, "trace", map[string]any{"a": f, "nodes": []string{"w", "nope"}}),
		toolCall(3, "trace", map[string]any{"a": f}),
		toolCall(4, "trace", map[string]any{"a": f, "nodes": []string{"w"}, "args": []string{"--json", "x"}}),
	)
	text, isErr := toolText(t, a["1"])
	if isErr || !strings.Contains(text, "w = !(c & vdd_ok)    NAND2") || !strings.Contains(text, "y = !a    INV") || !strings.Contains(text, "TRC-W-SUPPLY-NAME") {
		t.Errorf("trace: %v\n%s", isErr, text)
	}
	if text, isErr := toolText(t, a["2"]); !isErr || !strings.Contains(text, "TRC-E-NODE") || !strings.Contains(text, "NAND2") {
		t.Errorf("unknown net: %v\n%s", isErr, text)
	}
	if e, ok := a["3"]["error"].(map[string]any); !ok || e["code"] != float64(rpcInvalidParams) {
		t.Errorf("no nodes: %v", a["3"])
	}
	if text, isErr := toolText(t, a["4"]); !isErr || !strings.Contains(text, "--json") {
		t.Errorf("--json: %v %s", isErr, text)
	}
}

// The parse tool returns the brief report by default and the settings
// on request, as short text, and refuses the options it sets itself.
// Covers: REQ-CLI-032
func TestMCPParse(t *testing.T) {
	top := filepath.Join("..", "..", "testdata", "parse", "hspice", "options-all", "top.sp")
	a := mcpSession(t, 3,
		toolCall(1, "parse", map[string]any{"a": top, "args": []string{"-j", "1"}}),
		toolCall(2, "parse", map[string]any{"a": top, "settings": "options", "args": []string{"-j", "1", "--max-settings", "3"}}),
		toolCall(3, "parse", map[string]any{"a": top, "args": []string{"--tree"}}),
	)
	text, isErr := toolText(t, a["1"])
	if isErr || !strings.Contains(text, "Options: 9, global parameters: 1, library parameters: 0") || !strings.Contains(text, "Settings: nvn parse --settings") ||
		strings.Count(text, "\n") > 20 || a["1"]["result"].(map[string]any)["structuredContent"].(map[string]any)["exit_code"] != float64(0) {
		t.Errorf("parse: %v\n%s", isErr, text)
	}
	text, isErr = toolText(t, a["2"])
	if isErr || !strings.HasPrefix(text, "Options (9)\n") || !strings.Contains(text, "… 6 more (--max-settings 0 lists them all)") || strings.Contains(text, "Parameters") {
		t.Errorf("parse settings: %v\n%s", isErr, text)
	}
	if text, isErr := toolText(t, a["3"]); !isErr || !strings.Contains(text, "settings argument") {
		t.Errorf("--tree in args: %v %s", isErr, text)
	}
}
