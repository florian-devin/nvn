package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// nvn mcp: a Model Context Protocol server on standard input and output
// (specs/cli/nvn-command.md#mcp-server-nvn-mcp, REQ-CLI-030). Each tool
// runs the nvn command it names in a child nvn process and returns what
// that command prints, so that the server and the command line answer
// alike; the server keeps answering while a tool runs, and a cancelled
// call kills its process. Written with the standard library: JSON-RPC
// 2.0, one message per line.

const mcpUsage = `Usage: nvn mcp

Serve nvn to an AI agent: a Model Context Protocol server reading
JSON-RPC messages on standard input and writing answers on standard
output, one per line. Tools: compare, query, parse, trace, estimate, help. Logs go to
standard error. Register it in an agent, for example:

  {"mcpServers": {"nvn": {"command": "nvn", "args": ["mcp"]}}}
`

// mcpVersions are the protocol versions served, newest first: the
// 2026-07-28 revision (no handshake, server/discover) and the revisions
// with the initialize handshake.
var mcpVersions = []string{"2026-07-28", "2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// mcpInstructions are given to the agent with the server identity.
const mcpInstructions = `nvn compares two netlists (SPICE, CDL, Spectre, DSPF, SPEF). Call compare once: it writes a result file and returns a short summary. Then call query on that result for rows (devices, nets, caps, subckts, settings, diagnostics), 20 at a time; never compare again to see other rows. To look at one netlist (files, cells, counts, simulator options and parameters) call parse. To debug a circuit from a net (what drives it, from which inputs), call trace, with several nets at once. For inputs over about 1 GB call estimate first. help topic=agents gives the workflow, help topic=fields the query language.`

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type mcpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpError       `json:"error,omitempty"`
}

// JSON-RPC and MCP error codes.
const (
	rpcParseError         = -32700
	rpcInvalidRequest     = -32600
	rpcMethodNotFound     = -32601
	rpcInvalidParams      = -32602
	mcpUnsupportedVersion = -32022
)

type mcpServer struct {
	env Env
	out *json.Encoder
	mu  sync.Mutex // out, dir, results, calls
	dir string     // where compare writes results by default
	// results numbers the result files of compare.
	results int
	// calls are the tool calls running, by request id, with the function
	// that cancels them.
	calls map[string]context.CancelFunc
	// heavy lets one comparison or estimate run at a time: each uses
	// every core of the job.
	heavy chan struct{}
	wg    sync.WaitGroup
	// tracer is the process of the trace tool, kept with the netlist it
	// read (REQ-CLI-042); only the holder of heavy uses it.
	tracer *traceProcess
}

// defaultTraceIdle is how long the netlist of the trace tool stays in
// memory without being used.
const defaultTraceIdle = 5 * time.Minute

// traceProcess is a running nvn trace --keep.
type traceProcess struct {
	cmd  *exec.Cmd
	kill context.CancelFunc
	in   *json.Encoder
	out  *json.Decoder
	errb bytes.Buffer
	// idle stops the process when it is no longer used.
	idle *time.Timer
}

// runMCP implements nvn mcp (REQ-CLI-030).
func runMCP(env Env, o options) int {
	if len(o.args) > 0 {
		return usageFail(env, usagef("nvn mcp takes no argument"))
	}
	enc := json.NewEncoder(env.Stdout)
	enc.SetEscapeHTML(false)
	s := &mcpServer{env: env, out: enc, calls: map[string]context.CancelFunc{}, heavy: make(chan struct{}, 1)}
	defer func() {
		s.wg.Wait()
		s.heavy <- struct{}{}
		s.release()
		if s.dir != "" {
			fmt.Fprintf(env.Stderr, "nvn mcp: results kept in %s\n", s.dir)
		}
	}()
	r := bufio.NewReaderSize(env.Stdin, 1<<16)
	for {
		line, err := r.ReadBytes('\n')
		if t := bytes.TrimSpace(line); len(t) > 0 {
			s.handle(t)
		}
		if err == io.EOF {
			// The client closed standard input: the session is over,
			// and the calls still running are cancelled.
			s.mu.Lock()
			for _, cancel := range s.calls {
				cancel()
			}
			s.mu.Unlock()
			return ExitOK
		}
		if err != nil {
			fmt.Fprintf(env.Stderr, "nvn mcp: %v\n", err)
			return ExitInternal
		}
	}
}

// validID reports whether id is a string or a number.
func validID(id json.RawMessage) bool {
	var v any
	if json.Unmarshal(id, &v) != nil {
		return false
	}
	switch v.(type) {
	case string, float64:
		return true
	}
	return false
}

func (s *mcpServer) send(r mcpResponse) {
	r.JSONRPC = "2.0"
	if r.ID == nil {
		r.ID = json.RawMessage("null")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.out.Encode(r); err != nil {
		fmt.Fprintf(s.env.Stderr, "nvn mcp: %v\n", err)
	}
}

func (s *mcpServer) fail(id json.RawMessage, code int, msg string, data any) {
	s.send(mcpResponse{ID: id, Error: &mcpError{Code: code, Message: msg, Data: data}})
}

// handle answers one message; a notification (no id) gets no answer.
func (s *mcpServer) handle(msg []byte) {
	var raw any
	if err := json.Unmarshal(msg, &raw); err != nil {
		s.fail(nil, rpcParseError, "parse error: "+err.Error(), nil)
		return
	}
	if _, ok := raw.([]any); ok {
		s.fail(nil, rpcInvalidRequest, "batches are not supported", nil)
		return
	}
	if _, ok := raw.(map[string]any); !ok {
		s.fail(nil, rpcInvalidRequest, "a request is a JSON object", nil)
		return
	}
	var req mcpRequest
	if err := json.Unmarshal(msg, &req); err != nil {
		s.fail(nil, rpcInvalidRequest, "invalid request: "+err.Error(), nil)
		return
	}
	if req.ID != nil && !validID(req.ID) {
		s.fail(nil, rpcInvalidRequest, "the id of a request is a string or a number", nil)
		return
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		s.fail(req.ID, rpcInvalidRequest, "not a JSON-RPC 2.0 request", nil)
		return
	}
	if req.ID == nil {
		if req.Method == "notifications/cancelled" {
			var p struct {
				RequestID json.RawMessage `json:"requestId"`
			}
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			if cancel, ok := s.calls[string(p.RequestID)]; ok {
				cancel()
			}
			s.mu.Unlock()
		}
		return // notifications/initialized…
	}
	var params struct {
		Meta            map[string]json.RawMessage `json:"_meta"`
		ProtocolVersion string                     `json:"protocolVersion"`
		Name            string                     `json:"name"`
		Arguments       json.RawMessage            `json:"arguments"`
	}
	if len(req.Params) > 0 {
		if err := json.Unmarshal(req.Params, &params); err != nil {
			s.fail(req.ID, rpcInvalidParams, "invalid params: "+err.Error(), nil)
			return
		}
	}
	if v, ok := params.Meta["io.modelcontextprotocol/protocolVersion"]; ok {
		var version string
		_ = json.Unmarshal(v, &version)
		if !slices.Contains(mcpVersions, version) {
			s.fail(req.ID, mcpUnsupportedVersion, "unsupported protocol version",
				map[string]any{"supported": mcpVersions, "requested": version})
			return
		}
	}
	serverInfo := map[string]string{"name": "nvn", "version": s.env.Version}
	caps := map[string]any{"tools": map[string]any{}}
	switch req.Method {
	case "initialize":
		v := params.ProtocolVersion
		if !slices.Contains(mcpVersions[1:], v) {
			v = mcpVersions[1]
		}
		s.send(mcpResponse{ID: req.ID, Result: map[string]any{
			"protocolVersion": v, "capabilities": caps, "serverInfo": serverInfo, "instructions": mcpInstructions}})
	case "server/discover":
		s.send(mcpResponse{ID: req.ID, Result: map[string]any{
			"resultType": "complete", "supportedVersions": mcpVersions, "capabilities": caps,
			"_meta":        map[string]any{"io.modelcontextprotocol/serverInfo": serverInfo},
			"instructions": mcpInstructions, "ttlMs": 3600000, "cacheScope": "public"}})
	case "ping":
		s.send(mcpResponse{ID: req.ID, Result: map[string]any{}})
	case "tools/list":
		s.send(mcpResponse{ID: req.ID, Result: map[string]any{
			"resultType": "complete", "tools": mcpTools, "ttlMs": 3600000, "cacheScope": "public"}})
	case "tools/call":
		ctx, cancel := context.WithCancel(context.Background())
		s.mu.Lock()
		if _, busy := s.calls[string(req.ID)]; busy {
			s.mu.Unlock()
			cancel()
			s.fail(req.ID, rpcInvalidRequest, "a request with this id is running", nil)
			return
		}
		s.calls[string(req.ID)] = cancel
		s.mu.Unlock()
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer func() {
				s.mu.Lock()
				delete(s.calls, string(req.ID))
				s.mu.Unlock()
				cancel()
			}()
			s.call(ctx, req.ID, params.Name, params.Arguments)
		}()
	default:
		s.fail(req.ID, rpcMethodNotFound, "method not found: "+req.Method, nil)
	}
}

// mcpTool describes a tool for tools/list.
type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations,omitempty"`
}

func schemaOf(required []string, props map[string]any) map[string]any {
	return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
func integer(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc}
}

var extraArgs = map[string]any{"type": "array", "items": map[string]any{"type": "string"},
	"description": `More command-line options, e.g. ["-p", "Schematic vs schematic", "--set", "tolerance=1%", "--top-a", "INV"] ('help topic=compare' lists them).`}

// mcpTools are the tools of nvn mcp, in a fixed order.
var mcpTools = []mcpTool{
	{Name: "compare", Description: "Compare netlist A with netlist B (a file or a folder each). Writes a result file with the differing rows and returns a short summary and its path; read rows with query. Exit status: 0 same, 1 differences (simulator options and parameters included).",
		InputSchema: schemaOf([]string{"a", "b"}, map[string]any{
			"a":      str("Path of side A (often the schematic)."),
			"b":      str("Path of side B (often the extracted layout)."),
			"result": str("Where to write the result (JSON); default: a new file in a temporary folder."),
			"detail": map[string]any{"type": "string", "enum": []string{"differences", "all"}, "description": "Rows kept in the result: differences (default) or all, identical ones included (large)."},
			"args":   extraArgs,
		}),
		Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "openWorldHint": false}},
	{Name: "query", Description: "Read rows of a result written by compare, 20 at a time: devices (default), nets, caps, subckts, settings (simulator options and global parameters), library or diagnostics, filtered by a query ('help topic=fields'). Without a status clause only differences are listed.",
		InputSchema: schemaOf([]string{"result"}, map[string]any{
			"result": str("Path of the result file returned by compare."),
			"view":   map[string]any{"type": "string", "enum": queryViews},
			"query":  str(`Query of the view, e.g. "type:nmos delta>5%"; for diagnostics, a text in the code or message.`),
			"sort":   str("Sort key, :desc for descending, e.g. delta:desc."),
			"limit":  integer("Rows per page, 1 to 1000 (default 20)."),
			"offset": integer("Rows to skip."),
			"id":     str("Print this row in full (device id, or index of the row)."),
		}),
		Annotations: map[string]any{"readOnlyHint": true, "openWorldHint": false}},
	{Name: "parse", Description: "Describe one netlist without comparing: a short report (entry files, top cell candidates, counts, diagnostics), or with settings its simulator options and global parameters (effective value, file:line, overridden definitions).",
		InputSchema: schemaOf([]string{"a"}, map[string]any{
			"a":        str("Path of the netlist (a file or a folder)."),
			"settings": map[string]any{"type": "string", "enum": []string{"options", "params", "all"}, "description": "List the settings instead of the report: options, params or all (20 per list unless args give --max-settings)."},
			"args":     extraArgs,
		}),
		Annotations: map[string]any{"readOnlyHint": true, "openWorldHint": false}},
	{Name: "trace", Description: "Find what drives nets of one netlist, from its transistors: the gate (custom gates included) with its equation and inputs, pass gates with their controls and other net, or other devices; depth walks back through the inputs. It gives the structure, not the value of a net.",
		InputSchema: schemaOf([]string{"a", "nodes"}, map[string]any{
			"a":     str("Path of the netlist (a file or a folder)."),
			"nodes": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1, "description": "Nets to explain, by hierarchical name (XI3.out). Ask for several at once when you can; the netlist stays in memory a few minutes for the next calls."},
			"depth": integer("Stages to walk back (default 1)."),
			"args":  extraArgs,
		}),
		Annotations: map[string]any{"readOnlyHint": true, "openWorldHint": false}},
	{Name: "estimate", Description: "Estimate the cores, memory and reading time of a comparison of A and B (or of reading A) from the file sizes, without parsing, with an LSF job line.",
		InputSchema: schemaOf([]string{"a"}, map[string]any{
			"a":    str("Path of side A."),
			"b":    str("Path of side B (optional)."),
			"args": extraArgs,
		}),
		Annotations: map[string]any{"readOnlyHint": true, "openWorldHint": false}},
	{Name: "help", Description: "Short help: agents (workflow), fields [VIEW] (query language), codes [CODE or prefix] (error codes and fixes), compare (every option), results, jobs.",
		InputSchema: schemaOf([]string{"topic"}, map[string]any{
			"topic": map[string]any{"type": "string", "enum": []string{"agents", "fields", "codes", "compare", "query", "parse", "trace", "estimate", "results", "jobs", "resources"}},
			"arg":   str("A view for fields, a code or prefix for codes."),
		}),
		Annotations: map[string]any{"readOnlyHint": true, "openWorldHint": false}},
}

// mcpArgs are the arguments of every tool.
type mcpArgs struct {
	A        string   `json:"a"`
	B        string   `json:"b"`
	Result   string   `json:"result"`
	Detail   string   `json:"detail"`
	Args     []string `json:"args"`
	View     string   `json:"view"`
	Query    string   `json:"query"`
	Sort     string   `json:"sort"`
	Limit    *int     `json:"limit"`
	Offset   *int     `json:"offset"`
	ID       string   `json:"id"`
	Topic    string   `json:"topic"`
	Settings string   `json:"settings"`
	Nodes    []string `json:"nodes"`
	Depth    *int     `json:"depth"`
	Arg      string   `json:"arg"`
}

// call runs a tool. Errors the agent can fix (a usage or input error of
// the command) are tool results with isError; an unknown tool or invalid
// arguments are protocol errors.
func (s *mcpServer) call(ctx context.Context, id json.RawMessage, name string, raw json.RawMessage) {
	var tool *mcpTool
	for i := range mcpTools {
		if mcpTools[i].Name == name {
			tool = &mcpTools[i]
		}
	}
	if tool == nil {
		s.fail(id, rpcInvalidParams, "unknown tool: "+name, nil)
		return
	}
	// Only the arguments of the tool's schema are taken.
	var keys map[string]json.RawMessage
	if len(raw) > 0 && json.Unmarshal(raw, &keys) != nil {
		s.fail(id, rpcInvalidParams, "the arguments are a JSON object", nil)
		return
	}
	props := tool.InputSchema["properties"].(map[string]any)
	for k := range keys {
		if _, ok := props[k]; !ok {
			s.fail(id, rpcInvalidParams, fmt.Sprintf("%s takes no argument %q", name, k), nil)
			return
		}
	}
	var a mcpArgs
	if len(raw) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&a); err != nil {
			s.fail(id, rpcInvalidParams, "invalid arguments: "+err.Error(), nil)
			return
		}
	}
	var argv []string
	for _, x := range a.Args {
		if x == "--json" || strings.HasPrefix(x, "--json=") || x == "--json-detail" || strings.HasPrefix(x, "--json-detail=") {
			msg := "nvn: give the result path and detail as the result and detail arguments, not in args"
			if name == "parse" {
				msg = "nvn: the parse tool returns text: --json and --json-detail are not available (use the settings argument for the settings)"
			}
			if name == "trace" {
				msg = "nvn: the trace tool returns text: --json is not available"
			}
			s.toolResult(id, msg, true, nil)
			return
		}
		if name == "parse" && (x == "--tree" || x == "--sections" || x == "--settings" || strings.HasPrefix(x, "--settings=")) {
			s.toolResult(id, "nvn: give the settings as the settings argument; --tree and --sections are not available in the parse tool", true, nil)
			return
		}
	}
	var resultPath string
	switch name {
	case "compare":
		if a.A == "" || a.B == "" {
			s.fail(id, rpcInvalidParams, "compare needs a and b", nil)
			return
		}
		resultPath = a.Result
		if resultPath == "" {
			p, err := s.newResultPath()
			if err != nil {
				s.toolResult(id, "nvn: "+err.Error(), true, nil)
				return
			}
			resultPath = p
		}
		detail := a.Detail
		if detail == "" {
			detail = "differences"
		}
		// Five differences and diagnostics by default: the rows are read
		// with query; args may ask for more.
		argv = append([]string{"compare", "--json", resultPath, "--json-detail", detail,
			"--max-differences", "5", "--max-diagnostics", "5"}, a.Args...)
		argv = append(argv, "--", a.A, a.B)
	case "query":
		if a.Result == "" {
			s.fail(id, rpcInvalidParams, "query needs result", nil)
			return
		}
		argv = []string{"query"}
		if a.Sort != "" {
			argv = append(argv, "--sort", a.Sort)
		}
		if a.Limit != nil {
			argv = append(argv, "--limit", strconv.Itoa(*a.Limit))
		}
		if a.Offset != nil {
			argv = append(argv, "--offset", strconv.Itoa(*a.Offset))
		}
		if a.ID != "" {
			argv = append(argv, "--id", a.ID)
		}
		argv = append(argv, "--", a.Result)
		if a.View != "" || a.Query != "" {
			view := a.View
			if view == "" {
				view = "devices"
			}
			argv = append(argv, view)
			if a.Query != "" {
				argv = append(argv, a.Query)
			}
		}
	case "parse":
		if a.A == "" {
			s.fail(id, rpcInvalidParams, "parse needs a", nil)
			return
		}
		// Short text by default, as compare: the brief report with five
		// diagnostics, or 20 settings per list (REQ-CLI-032).
		if a.Settings != "" {
			argv = []string{"parse", "--settings", a.Settings, "--max-settings", "20"}
		} else {
			argv = []string{"parse", "--brief", "--max-diagnostics", "5"}
		}
		argv = append(append(argv, a.Args...), "--", a.A)
	case "trace":
		if a.A == "" || len(a.Nodes) == 0 {
			s.fail(id, rpcInvalidParams, "trace needs a and nodes", nil)
			return
		}
		argv = []string{"trace"}
		if a.Depth != nil {
			argv = append(argv, "--depth", strconv.Itoa(*a.Depth))
		}
		for _, n := range a.Nodes {
			argv = append(argv, "--node", n)
		}
		argv = append(append(argv, a.Args...), "--", a.A)
	case "estimate":
		if a.A == "" {
			s.fail(id, rpcInvalidParams, "estimate needs a", nil)
			return
		}
		argv = append(append([]string{"estimate"}, a.Args...), "--", a.A)
		if a.B != "" {
			argv = append(argv, a.B)
		}
	case "help":
		switch a.Topic {
		case "results", "jobs":
			argv = []string{"help", "agents", a.Topic}
		case "":
			s.fail(id, rpcInvalidParams, "help needs topic", nil)
			return
		default:
			argv = []string{"help", a.Topic}
			if a.Arg != "" {
				argv = append(argv, a.Arg)
			}
		}
	}
	if name == "compare" || name == "estimate" || name == "parse" || name == "trace" {
		select {
		case s.heavy <- struct{}{}:
			defer func() { <-s.heavy }()
		case <-ctx.Done():
			return // cancelled while waiting: no answer
		}
	}
	run := s.run
	switch name {
	case "compare", "parse":
		s.release() // the memory is for this command
	case "trace":
		run = s.trace
	}
	code, out, errb, err := run(ctx, argv)
	if ctx.Err() != nil {
		return // cancelled: no answer (MCP cancellation)
	}
	if err != nil {
		s.toolResult(id, "nvn: "+err.Error(), true, nil)
		return
	}
	text := out
	if code >= ExitUsage || code == ExitInternal {
		var keep []string
		for _, l := range strings.SplitAfter(errb, "\n") {
			if !strings.HasPrefix(l, "Run 'nvn help") {
				keep = append(keep, l)
			}
		}
		text = strings.Join(keep, "") + out
	}
	var structured map[string]any
	if name == "trace" && code <= ExitDifferences {
		// The doubts about the supplies change how the answer reads.
		var keep []string
		for _, l := range strings.SplitAfter(errb, "\n") {
			if strings.Contains(l, "[TRC-") {
				keep = append(keep, l)
			}
		}
		text = strings.Join(keep, "") + out
	}
	if (name == "parse" || name == "trace") && code <= ExitDifferences {
		structured = map[string]any{"exit_code": code}
	}
	if name == "compare" {
		meaning := map[int]string{ExitOK: "no difference", ExitDifferences: "differences found"}[code]
		if code <= ExitDifferences {
			text += fmt.Sprintf("result: %s (%s; read rows with the query tool)\n", resultPath, meaning)
			structured = map[string]any{"exit_code": code, "result": resultPath}
		}
	}
	s.toolResult(id, text, code > ExitDifferences, structured)
}

func (s *mcpServer) toolResult(id json.RawMessage, text string, isError bool, structured map[string]any) {
	res := map[string]any{"resultType": "complete", "content": []map[string]string{{"type": "text", "text": text}}, "isError": isError}
	if structured != nil {
		res["structuredContent"] = structured
	}
	s.send(mcpResponse{ID: id, Result: res})
}

// command prepares a child nvn process.
func (s *mcpServer) command(ctx context.Context, argv []string) (*exec.Cmd, error) {
	exe, err := s.env.Executable()
	if err != nil {
		return nil, fmt.Errorf("cannot find the nvn executable: %v", err)
	}
	cmd := exec.CommandContext(ctx, exe, argv...)
	cmd.Dir = s.env.Cwd
	cmd.WaitDelay = 5 * time.Second
	for _, kv := range s.env.Environ() {
		if !strings.HasPrefix(kv, "NVN_ERROR_FORMAT=") && !strings.HasPrefix(kv, "NVN_NONINTERACTIVE=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "NVN_NONINTERACTIVE=1")
	killWithParent(cmd)
	return cmd, nil
}

// exitCode reads how a child process ended: an exit code, or an error when
// it was killed or could not run.
func exitCode(command string, err error) (int, error) {
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return ExitOK, err
	}
	if ee.ExitCode() >= 0 {
		return ee.ExitCode(), nil
	}
	// Killed by a signal: most often the kernel, out of memory.
	why := "killed"
	if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		why = fmt.Sprintf("killed by signal %d (%s)", int(ws.Signal()), ws.Signal())
	}
	return 0, fmt.Errorf("nvn %s was %s, probably out of memory: size the job with the estimate tool", command, why)
}

// run runs an nvn command in a child process, as a script would: no
// interface, plain text errors. Cancelling ctx kills it.
func (s *mcpServer) run(ctx context.Context, argv []string) (int, string, string, error) {
	cmd, err := s.command(ctx, argv)
	if err != nil {
		return 0, "", "", err
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	code, err := exitCode(argv[0], cmd.Run())
	if err != nil {
		return 0, "", "", err
	}
	return code, out.String(), errb.String(), nil
}

// trace runs an nvn trace command line in the process kept, or in a new one.
func (s *mcpServer) trace(ctx context.Context, argv []string) (int, string, string, error) {
	kept := s.tracer != nil
	code, out, errb, err := s.ask(ctx, argv)
	if kept && s.tracer == nil && ctx.Err() == nil {
		// The process kept died, perhaps while idle: that says nothing
		// about this call.
		code, out, errb, err = s.ask(ctx, argv)
	}
	return code, out, errb, err
}

// ask sends a command line to the trace process, started if needed, and
// waits for its answer. The process is released when it dies or ctx is
// cancelled.
func (s *mcpServer) ask(ctx context.Context, argv []string) (int, string, string, error) {
	t := s.tracer
	if t == nil {
		var err error
		if t, err = s.startTracer(); err != nil {
			return 0, "", "", err
		}
		s.tracer = t
	} else {
		t.idle.Stop()
	}
	stop := context.AfterFunc(ctx, t.kill)
	var a keepAnswer
	err := t.in.Encode(keepRequest{Args: argv})
	if err == nil {
		err = t.out.Decode(&a)
	}
	if !stop() { // cancelled
		s.release()
		return 0, "", "", ctx.Err()
	}
	if err != nil {
		// No answer: the process ended, or is of no use any more.
		var bad *json.SyntaxError
		if errors.As(err, &bad) {
			t.kill() // it still runs
		}
		s.tracer = nil
		code, werr := exitCode("trace", t.cmd.Wait())
		t.kill()
		if werr == nil && code == ExitOK {
			werr = fmt.Errorf("nvn trace stopped without an answer: %v", err)
		}
		return code, "", t.errb.String(), werr
	}
	idle := s.env.traceIdle
	if idle == 0 {
		idle = defaultTraceIdle
	}
	var timer *time.Timer
	timer = time.AfterFunc(idle, func() {
		s.heavy <- struct{}{}
		defer func() { <-s.heavy }()
		if s.tracer == t && t.idle == timer { // not used since
			s.release()
		}
	})
	t.idle = timer
	return a.Code, a.Stdout, a.Stderr, nil
}

func (s *mcpServer) startTracer() (*traceProcess, error) {
	ctx, kill := context.WithCancel(context.Background())
	t := &traceProcess{kill: kill}
	cmd, err := s.command(ctx, []string{"trace", "--keep"})
	if err != nil {
		kill()
		return nil, err
	}
	in, err1 := cmd.StdinPipe()
	out, err2 := cmd.StdoutPipe()
	cmd.Stderr = &t.errb
	if err := errors.Join(err1, err2); err != nil {
		kill()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		kill()
		return nil, err
	}
	t.cmd, t.in, t.out = cmd, json.NewEncoder(in), json.NewDecoder(out)
	return t, nil
}

// release stops the trace process and frees its netlist.
func (s *mcpServer) release() {
	t := s.tracer
	if t == nil {
		return
	}
	s.tracer = nil
	if t.idle != nil {
		t.idle.Stop()
	}
	t.kill()
	_ = t.cmd.Wait()
}

// newResultPath returns a new result file in a private temporary folder,
// made on the first comparison and kept when the server stops.
func (s *mcpServer) newResultPath() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" {
		d, err := os.MkdirTemp("", "nvn-mcp-")
		if err != nil {
			return "", fmt.Errorf("cannot make a folder for results: %v", err)
		}
		s.dir = d
	}
	s.results++
	return filepath.Join(s.dir, fmt.Sprintf("result-%d.json", s.results)), nil
}
