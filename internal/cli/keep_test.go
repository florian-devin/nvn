package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const keepInv = `.subckt inv a y vdd vss
mp y a vdd vdd pch w=1u l=1u
mn y a vss vss nch w=1u l=1u
.ends
`

// writeOld writes a file last modified an hour ago, plus age.
func writeOld(t *testing.T, path, text string, age time.Duration) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	old(t, path, age)
}

func old(t *testing.T, path string, age time.Duration) {
	t.Helper()
	at := time.Now().Add(-time.Hour + age)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// A netlist kept answers as a new nvn trace, and is read again when an
// option or anything that was looked up changes.
// Covers: REQ-CLI-042
func TestKeptNetlist(t *testing.T) {
	dir := t.TempDir()
	top := filepath.Join(dir, "net", "top.sp")
	inc := filepath.Join(dir, "inc")
	writeOld(t, filepath.Join(inc, "inv.sp"), keepInv, 0)
	writeOld(t, top, "* t\n.include \"inv.sp\"\nx1 in n1 vdd vss inv\nx2 n1 out vdd vss inv\n", 0)
	folder := filepath.Join(dir, "folder")
	writeOld(t, filepath.Join(folder, "a.sp"), "* t\n"+keepInv+"x1 in out vdd vss inv\n", 0)
	old(t, folder, 0)

	// An hour later, so that the files written here are not recent.
	kept := &keptNetlist{now: func() time.Time { return time.Now().Add(time.Hour) }}
	ask := func(name string, reads bool, want string, args ...string) {
		t.Helper()
		run := func(k *keptNetlist) (int, string, string) {
			e, out, errb := env(append([]string{"trace"}, args...), nil)
			e.NoApply, e.kept = true, k
			return Main(e), out.String(), errb.String()
		}
		kept.read = false
		c1, o1, e1 := run(kept)
		c2, o2, e2 := run(nil)
		if c1 != c2 || o1 != o2 || e1 != e2 {
			t.Errorf("%s: kept: %d\n%s%s\nnew: %d\n%s%s", name, c1, o1, e1, c2, o2, e2)
		}
		if kept.read != reads {
			t.Errorf("%s: read %v, want %v", name, kept.read, reads)
		}
		if !strings.Contains(o1+e1, want) {
			t.Errorf("%s: no %q in\n%s%s", name, want, o1, e1)
		}
	}
	base := []string{top, "-I", inc, "-j", "2"}
	with := func(more ...string) []string { return append(append([]string{}, base...), more...) }
	ask("first", true, "out = !n1", with("--node", "out")...)
	ask("same", false, "out = !n1", with("--node", "out")...)
	ask("other question", false, "n1 = !in", with("--node", "out", "--node", "nope", "--depth", "2", "--devices")...)
	ask("supplies", false, "", with("--node", "out", "--supply", "vdd", "--not-supply", "vss")...)
	ask("json", false, `"nvn.trace/1"`, with("--node", "out", "--json", "-")...)
	ask("strict", false, "", with("--node", "out", "--strict")...)
	ask("reading option", true, "out = !n1", with("--node", "out", "-D", "k=1")...)
	ask("type rule", true, "", with("--node", "out", "--set", "netlist.nmos_cells=foo*")...)
	ask("same type rule", false, "", with("--node", "out", "--set", "netlist.nmos_cells=foo*")...)
	ask("back", true, "out = !n1", with("--node", "out")...)

	writeOld(t, top, "* t\n.include \"inv.sp\"\nx1 in n2 vdd vss inv\nx2 n2 out vdd vss inv\n", 0)
	ask("changed, same size", true, "out = !n2", with("--node", "out")...)
	// An include found earlier on the search path.
	other := strings.Replace(keepInv, "mn y a vss", "mn y a vxx", 1)
	writeOld(t, filepath.Join(dir, "net", "inv.sp"), other, 0)
	ask("include hidden by another file", true, "out", with("--node", "out")...)
	if err := os.Remove(filepath.Join(dir, "net", "inv.sp")); err != nil {
		t.Fatal(err)
	}
	ask("include removed", true, "out = !n2", with("--node", "out")...)
	ask("unchanged", false, "out = !n2", with("--node", "out")...)

	// A file just written may change again without a new date.
	if err := os.WriteFile(top, []byte("* t\n.include \"inv.sp\"\nx2 n3 out vdd vss inv\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	later := kept.now
	kept.now = nil
	ask("just written", true, "out = !n3", with("--node", "out")...)
	ask("still recent when read", true, "out = !n3", with("--node", "out")...)
	old(t, top, 0)
	ask("recent, with an old date", true, "out = !n3", with("--node", "out")...)
	ask("still recent, with an old date", true, "out = !n3", with("--node", "out")...)
	kept.now = later
	ask("no longer recent", true, "out = !n3", with("--node", "out")...)
	ask("kept again", false, "out = !n3", with("--node", "out")...)

	ask("folder", true, "out = !in", folder, "--node", "out")
	ask("same folder", false, "out = !in", folder, "--node", "out")
	writeOld(t, filepath.Join(folder, "b.sp"), "* t\nx2 out z vdd vss inv\n", 0)
	ask("file added to the folder", true, "z = !out", folder, "--node", "z")

	ask("error", true, "ELAB-E-NO-TOP", folder, "--node", "out", "--top", "nope")
	ask("error again", true, "ELAB-E-NO-TOP", folder, "--node", "out", "--top", "nope")
}

func keepServer(t *testing.T, idle time.Duration) *mcpServer {
	e, _, _ := env(nil, nil)
	e.defaults()
	e = mcpEnv(e)
	e.traceIdle = idle
	s := &mcpServer{env: e, heavy: make(chan struct{}, 1)}
	t.Cleanup(func() { s.heavy <- struct{}{}; s.release(); <-s.heavy })
	return s
}

// nvn mcp keeps one trace process between calls, and stops it when it is
// not used, when a call is cancelled and before another large command; a
// process that died is replaced.
// Covers: REQ-CLI-042
func TestMCPTraceProcess(t *testing.T) {
	top := filepath.Join(t.TempDir(), "top.sp")
	writeOld(t, top, "* t\n"+keepInv+"x1 in out vdd vss inv\n", 0)
	argv := []string{"trace", "--node", "out", "-j", "1", "--", top}
	s := keepServer(t, 0)
	ask := func() *traceProcess {
		t.Helper()
		s.heavy <- struct{}{}
		defer func() { <-s.heavy }()
		code, out, errb, err := s.trace(context.Background(), argv)
		if err != nil || code != ExitOK || !strings.Contains(out, "out = !in") {
			t.Fatalf("%d %v\n%s%s", code, err, out, errb)
		}
		return s.tracer
	}
	first := ask()
	if ask() != first {
		t.Error("the process was not kept")
	}
	_ = first.cmd.Process.Kill()
	second := ask()
	if second == first {
		t.Error("a dead process was used")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, _, err := s.trace(ctx, argv); err == nil || s.tracer != nil {
		t.Errorf("cancelled: %v, process kept %v", err, s.tracer != nil)
	}

	ask()
	out := &bytes.Buffer{}
	s.out, s.calls = json.NewEncoder(out), nil
	s.call(context.Background(), []byte("1"), "estimate", []byte(`{"a":"`+top+`"}`))
	if s.tracer == nil {
		t.Error("estimate released the netlist")
	}
	s.call(context.Background(), []byte("2"), "parse", []byte(`{"a":"`+top+`"}`))
	if s.tracer != nil {
		t.Error("parse left the netlist in memory")
	}
	if !strings.Contains(out.String(), `"exit_code":0`) {
		t.Errorf("parse: %s", out)
	}

	s = keepServer(t, 50*time.Millisecond)
	ask()
	for i := 0; ; i++ {
		s.heavy <- struct{}{}
		gone := s.tracer == nil
		<-s.heavy
		if gone {
			break
		}
		if i > 500 {
			t.Fatal("the idle process was not stopped")
		}
		time.Sleep(10 * time.Millisecond)
	}
	ask()
}

// A trace killed while reading is reported as any other command.
// Covers: REQ-CLI-042
func TestMCPTraceKilled(t *testing.T) {
	t.Setenv("NVN_CLI_TEST_SIGKILL", "1")
	s := keepServer(t, 0)
	_, _, _, err := s.trace(context.Background(), []string{"trace", "--node", "out", "x.sp"})
	if err == nil || !strings.Contains(err.Error(), "nvn trace was killed by signal 9") || s.tracer != nil {
		t.Errorf("killed: %v", err)
	}
}
